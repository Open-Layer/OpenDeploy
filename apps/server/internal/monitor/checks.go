package monitor

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/outside"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The kinds of a health check.
const (
	CheckHTTP = "http"
	CheckTCP  = "tcp"
)

const (
	maxName    = 64
	maxTarget  = 2048
	maxText    = 256
	maxChecks  = 100
	maxPage    = 1 << 20
	maxJumps   = 5
	maxTimeout = 20
	// visitsAtOnce is how many visits of a server run at the same time. Each
	// server has its own, so the ones of another do not wait for them.
	visitsAtOnce = 16
	// triesAtOnce is how many visits run at the same time for the people who
	// write a health check, and triesOfOne how many of them are of one person.
	triesAtOnce = 8
	triesOfOne  = 2
)

// The reasons why a health check fails, besides the ones of the package outside.
const (
	problemStatus   = "status"
	problemText     = "text"
	problemRedirect = "redirect"
)

var errJumps = errors.New("monitor: too many redirections")

// Visit is how one visit went.
type Visit struct {
	// Problem is empty when it went well.
	Problem string
	// Status is the one of the answer, or zero.
	Status int
	Took   time.Duration
	// CertificateAt is when the certificate ends, or the zero time.
	CertificateAt time.Time
}

// visit goes to what a health check is about.
func (s *Service) visit(ctx context.Context, c store.HealthCheck) Visit {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(c.Timeout)*time.Second)
	defer cancel()
	started := time.Now()
	var out Visit
	if c.Kind == CheckTCP {
		conn, err := s.Network.Dialer(c.Private).DialContext(ctx, "tcp", c.Target)
		if err != nil {
			out.Problem = outside.ProblemOf(err)
		} else {
			_ = conn.Close()
		}
	} else {
		out = s.open(ctx, c)
	}
	out.Took = time.Since(started)
	return out
}

// hops opens the connections of a visit. An administrator lets it visit one name
// of a private network, and not the ones where that page sends it.
type hops struct {
	host          string
	first, others http.RoundTripper
}

func (h *hops) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.EqualFold(r.URL.Hostname(), h.host) {
		return h.first.RoundTrip(r)
	}
	return h.others.RoundTrip(r)
}

func (s *Service) hops(c store.HealthCheck, config *tls.Config) http.RoundTripper {
	host, _, _ := target(c.Kind, c.Target)
	return &hops{host: host, first: s.Network.Transport(c.Private, config), others: s.Network.Transport(false, config)}
}

func (s *Service) open(ctx context.Context, c store.HealthCheck) (out Visit) {
	config := &tls.Config{
		RootCAs:            s.Roots,
		InsecureSkipVerify: c.AnyCertificate, //nolint:gosec // A person chose it for this page, whose answer nobody sees.
		VerifyConnection: func(state tls.ConnectionState) error {
			// The first one is the one of the address that the person wrote.
			if out.CertificateAt.IsZero() && len(state.PeerCertificates) > 0 {
				out.CertificateAt = state.PeerCertificates[0].NotAfter.UTC()
			}
			return nil
		},
	}
	client := &http.Client{Transport: s.hops(c, config), CheckRedirect: func(r *http.Request, via []*http.Request) error {
		switch {
		case c.Status >= 300 && c.Status < 400:
			// The redirection is what the person wants to see.
			return http.ErrUseLastResponse
		case len(via) > maxJumps, r.URL.Scheme != "http" && r.URL.Scheme != "https":
			return errJumps
		}
		// What the page wrote in an address does not go to another one.
		r.Header.Del("Referer")
		return nil
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Target, nil)
	if err != nil {
		out.Problem = outside.ProblemConnection
		return out
	}
	request.Header.Set("User-Agent", s.UserAgent)
	response, err := client.Do(request)
	if err != nil {
		if out.Problem = outside.ProblemOf(err); errors.Is(err, errJumps) {
			out.Problem = problemRedirect
		}
		return out
	}
	defer func() { _ = response.Body.Close() }()
	out.Status = response.StatusCode
	if good := response.StatusCode == c.Status || c.Status == 0 && response.StatusCode >= 200 && response.StatusCode < 300; !good {
		out.Problem = problemStatus
		return out
	}
	if c.Text == "" {
		return out
	}
	page, err := io.ReadAll(io.LimitReader(response.Body, maxPage))
	if err != nil && ctx.Err() != nil {
		out.Problem = outside.ProblemTimeout
	} else if !strings.Contains(string(page), c.Text) {
		out.Problem = problemText
	}
	return out
}

// after is a health check after a visit.
func after(c store.HealthCheck, v Visit, now time.Time) store.HealthCheck {
	before := c.State
	c.CheckedAt, c.Took, c.Answered, c.Problem = now, v.Took, v.Status, v.Problem
	if !v.CertificateAt.IsZero() {
		c.CertificateAt = v.CertificateAt
	}
	if v.Problem == "" {
		c.Misses, c.State = 0, store.CheckUp
	} else if c.Misses++; c.Misses >= c.Tries {
		c.State = store.CheckDown
	}
	if c.State != before {
		c.ChangedAt = now
	}
	return c
}

// visitAll goes to the health checks whose time it is. The ones that do not fit
// in the context are for the next minute.
func (s *Service) visitAll(ctx context.Context, now time.Time) error {
	all, err := s.Store.HealthChecks(ctx, 0)
	if err != nil {
		return err
	}
	due := map[int64][]store.HealthCheck{}
	for _, c := range all {
		// The looks are one minute apart, more or less.
		if c.Enabled && now.Sub(c.CheckedAt) >= time.Duration(c.Every)*time.Minute-30*time.Second {
			due[c.Server] = append(due[c.Server], c)
		}
	}
	var visits sync.WaitGroup
	for server, checks := range due {
		visits.Go(func() { s.visitOf(ctx, server, checks, now) })
	}
	visits.Wait()
	return nil
}

// visitOf goes to the health checks of one server, from the one that waits since
// longer ago.
func (s *Service) visitOf(ctx context.Context, server int64, checks []store.HealthCheck, now time.Time) {
	slices.SortStableFunc(checks, func(a, b store.HealthCheck) int { return a.CheckedAt.Compare(b.CheckedAt) })
	var (
		visits sync.WaitGroup
		turns  = make(chan struct{}, visitsAtOnce)
	)
	defer visits.Wait()
	for i, c := range checks {
		select {
		case turns <- struct{}{}:
		case <-ctx.Done():
			if s.running(ctx) {
				s.Log.Warn("there was no time for some health checks", "server", server, "waiting", len(checks)-i)
			}
			return
		}
		visits.Go(func() {
			defer func() { <-turns }()
			if err := s.record(ctx, c, now); err != nil && s.running(ctx) {
				s.Log.Error("could not write how a health check went", "check", c.ID, "error", err)
			}
		})
	}
}

func (s *Service) record(ctx context.Context, c store.HealthCheck, now time.Time) error {
	v := s.visit(ctx, c)
	if ctx.Err() != nil {
		// There was no time for it, and the page is not to blame.
		return nil
	}
	return s.Store.AddHealthResult(context.WithoutCancel(ctx), after(c, v, now), v.Problem == "")
}

// CheckDraft is a health check that somebody writes.
type CheckDraft struct {
	Name           string
	Kind           string
	Target         string
	Every          int
	Timeout        int
	Status         int
	Text           string
	AnyCertificate bool
	Tries          int
	Enabled        bool
}

func noCheck() error { return spec.NotFound("check.not_found", "there is no such health check") }

func printable(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// target checks where a health check goes, and returns its name and its port.
func target(kind, text string) (host string, port uint16, ok bool) {
	number := ""
	switch kind {
	case CheckTCP:
		var err error
		if host, number, err = net.SplitHostPort(text); err != nil {
			return "", 0, false
		}
	case CheckHTTP:
		parsed, err := url.Parse(text)
		if err != nil || parsed.Scheme != "http" && parsed.Scheme != "https" || parsed.User != nil || parsed.Fragment != "" || !printable(text, maxTarget) {
			return "", 0, false
		}
		host, number = parsed.Hostname(), cmp.Or(parsed.Port(), map[string]string{"http": "80", "https": "443"}[parsed.Scheme])
	}
	value, err := strconv.ParseUint(number, 10, 16)
	return host, uint16(value), err == nil && value > 0 && remote.ValidHost(host)
}

// prepare checks a draft. private says whether who writes it can visit a private
// network. The health check only can when its address is of one now: with
// another one, the page of the address would choose later what the panel visits.
func (s *Service) prepare(ctx context.Context, server int64, old *store.HealthCheck, d CheckDraft, private bool) (store.HealthCheck, error) {
	c := store.HealthCheck{
		Server: server, Name: strings.TrimSpace(d.Name), Kind: d.Kind, Target: strings.TrimSpace(d.Target), Every: d.Every, Timeout: d.Timeout,
		Status: d.Status, Text: d.Text, AnyCertificate: d.AnyCertificate, Tries: d.Tries, Enabled: d.Enabled,
	}
	var wrong []spec.FieldError
	add := func(field, code, detail string) {
		wrong = append(wrong, spec.FieldError{Field: field, Code: code, Detail: detail})
	}
	if c.Name == "" || !printable(c.Name, maxName) {
		add("name", "invalid_format", fmt.Sprintf("it needs a name of at most %d characters", maxName))
	}
	if c.Kind == CheckTCP {
		c.Status, c.Text, c.AnyCertificate = 0, "", false
	} else if c.Kind != CheckHTTP {
		add("kind", "not_allowed", "there is no such health check")
	}
	host, port, ok := target(c.Kind, c.Target)
	if !ok {
		add("target", "invalid_format", "it is an address as https://shop.example.com/health, or a name and a port as db.example.com:5432")
	}
	if c.Every < 1 || c.Every > 1440 {
		add("every", "not_allowed", "it is a number of minutes")
	}
	if c.Timeout < 1 || c.Timeout > maxTimeout {
		add("timeout", "not_allowed", fmt.Sprintf("it is a number of seconds, and at most %d", maxTimeout))
	}
	if c.Tries < 1 || c.Tries > 10 {
		add("tries", "not_allowed", "it is a number from 1 to 10")
	}
	if c.Status != 0 && (c.Status < 200 || c.Status > 599) {
		add("status", "not_allowed", "it is a number from 200 to 599")
	}
	if !printable(c.Text, maxText) {
		add("text", "invalid_format", fmt.Sprintf("it is a text of one line, of at most %d characters", maxText))
	}
	if len(wrong) > 0 {
		return c, &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: wrong}
	}
	// Who cannot visit a private network can change when it is visited, and not
	// what: a text to look for would say what the page has.
	c.Private = old != nil && old.Private && old.Kind == c.Kind && old.Target == c.Target && old.Status == c.Status && old.Text == c.Text && old.AnyCertificate == c.AnyCertificate
	err := s.Network.Resolve(ctx, host, port, c.Private)
	if errors.Is(err, outside.ErrPrivate) && private {
		// It can have other addresses that nobody visits.
		c.Private, err = true, s.Network.Resolve(ctx, host, port, true)
	}
	switch {
	case errors.Is(err, outside.ErrForbidden):
		return c, spec.Invalid("target", "forbidden_address", "the panel does not visit this address")
	case errors.Is(err, outside.ErrPrivate):
		return c, spec.Forbidden("check.private_address", "the address is of a private network, which needs the permission host.access")
	}
	return c, nil
}

// Checks lists the health checks of a server, with how much they worked in the
// last day and in the last month.
func (s *Service) Checks(ctx context.Context, server int64) (checks []store.HealthCheck, day, month map[int64]store.HealthPoint, err error) {
	if checks, err = s.Store.HealthChecks(ctx, server); err != nil {
		return nil, nil, nil, err
	}
	now := s.Now()
	if day, err = s.Store.HealthTotals(ctx, server, 1, now.Add(-keepMinutes)); err != nil {
		return nil, nil, nil, err
	}
	month, err = s.Store.HealthTotals(ctx, server, 60, now.Add(-keepQuarters))
	return checks, day, month, err
}

// SaveCheck stores a health check. id is zero for a new one.
func (s *Service) SaveCheck(ctx context.Context, server, id int64, draft CheckDraft, private bool) (store.HealthCheck, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	var old *store.HealthCheck
	if id != 0 {
		found, err := s.Store.HealthCheck(ctx, server, id)
		if errors.Is(err, store.ErrNotFound) {
			return store.HealthCheck{}, noCheck()
		}
		if err != nil {
			return store.HealthCheck{}, err
		}
		old = &found
	} else if all, err := s.Store.HealthChecks(ctx, server); err != nil {
		return store.HealthCheck{}, err
	} else if len(all) >= maxChecks {
		return store.HealthCheck{}, spec.Conflict("check.too_many", fmt.Sprintf("the server has %d health checks, and no more fit", maxChecks))
	}
	c, err := s.prepare(ctx, server, old, draft, private)
	if err != nil {
		return store.HealthCheck{}, err
	}
	c.ID = id
	stored, err := s.Store.SetHealthCheck(ctx, c)
	switch {
	case errors.Is(err, store.ErrCheckName):
		return store.HealthCheck{}, spec.Conflict("check.name_taken", "another health check of the server has this name")
	case errors.Is(err, store.ErrNotFound):
		return store.HealthCheck{}, noCheck()
	}
	return stored, err
}

// DeleteCheck forgets a health check, and its alerts end.
func (s *Service) DeleteCheck(ctx context.Context, server, id int64) error {
	err := s.Store.DeleteHealthCheck(ctx, server, id)
	if errors.Is(err, store.ErrNotFound) {
		return noCheck()
	}
	return err
}

// tries are the visits that people wait for.
type tries struct {
	mu    sync.Mutex
	total int
	by    map[string]int
}

// start says whether a person can wait for one more visit.
func (t *tries) start(who string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.total >= triesAtOnce || t.by[who] >= triesOfOne {
		return false
	}
	if t.by == nil {
		t.by = map[string]int{}
	}
	t.total++
	t.by[who]++
	return true
}

func (t *tries) end(who string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.total--
	if t.by[who]--; t.by[who] == 0 {
		delete(t.by, who)
	}
}

// TryCheck visits what a draft says, and stores nothing. id is the one of the
// health check that somebody changes, or zero, and who is that person.
func (s *Service) TryCheck(ctx context.Context, server, id int64, draft CheckDraft, private bool, who string) (Visit, error) {
	if !s.tries.start(who) {
		return Visit{}, spec.TooManyRequests("check.busy", "other visits are running: wait for them", time.Duration(maxTimeout)*time.Second)
	}
	defer s.tries.end(who)
	var old *store.HealthCheck
	if id != 0 {
		found, err := s.Store.HealthCheck(ctx, server, id)
		if errors.Is(err, store.ErrNotFound) {
			return Visit{}, noCheck()
		}
		if err != nil {
			return Visit{}, err
		}
		old = &found
	}
	c, err := s.prepare(ctx, server, old, draft, private)
	if err != nil {
		return Visit{}, err
	}
	return s.visit(ctx, c), nil
}

// CheckHistory reads how a health check went in the last day or in the last
// month.
func (s *Service) CheckHistory(ctx context.Context, server, id int64, month bool) (store.HealthCheck, time.Duration, []store.HealthPoint, error) {
	c, err := s.Store.HealthCheck(ctx, server, id)
	if errors.Is(err, store.ErrNotFound) {
		return c, 0, nil, noCheck()
	}
	if err != nil {
		return c, 0, nil, err
	}
	span, step, length := 1, 15*time.Minute, keepMinutes
	if month {
		span, step, length = 60, 12*time.Hour, keepQuarters
	}
	points, err := s.Store.HealthPoints(ctx, id, span, step, s.Now().Add(-length).Truncate(step))
	return c, step, points, err
}
