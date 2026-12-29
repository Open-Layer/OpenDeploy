package backups

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/remote"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/s3"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/secrets"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/store"
)

// The kinds of a place.
const (
	// KindSSH is another server, over SSH. KindRsync is one that runs rsync as
	// a service, as many NAS do.
	KindSSH   = "ssh"
	KindRsync = "rsync"
	// KindFolder is a folder of the server that makes the copy.
	KindFolder = "folder"
	KindS3     = "s3"
)

const (
	secretPurpose = "secret of a place of the backups"

	maxName = 64
	maxPath = 512
	// keyLife is how long a key waits for its place, and maxKeys how many of
	// them the panel keeps.
	keyLife = 2 * time.Hour
	maxKeys = 32
)

// The words of what a place keeps of each file. See keeps.
const (
	// ownersReal is a place that gives each file to its owner. ownersSaved is
	// one that writes the owner next to the file, and ownersLost one that
	// forgets it. It is only for the copies of v1.0.0, which have the files as they
	// are: an archive keeps the owner of each one in every place.
	ownersReal  = "real"
	ownersSaved = "saved"
	ownersLost  = "lost"
)

var (
	modulePattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
	bucketPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{1,62}$`)
	regionPattern = regexp.MustCompile(`^[A-Za-z0-9-]{0,64}$`)
	accessPattern = regexp.MustCompile(`^[\x21-\x7e]{1,256}$`)
)

// PlaceDraft is a place that somebody writes.
type PlaceDraft struct {
	Name string
	Kind string
	// Server is the only one that can use it, or zero for all of them.
	Server   int64
	Address  string
	Port     int
	Username string
	Area     string
	Region   string
	Path     string
	// Flags change what the panel asks of a storage of S3, with the names that
	// rclone gives them.
	Flags []string
	// Secret is the password, or empty for the one that the place has.
	Secret string
	// Key is the one that NewKey returned for a new place of SSH, or empty for
	// the one that the place has.
	Key string
	// Fingerprint is the one that the person saw. Without it, a place of SSH is
	// not stored.
	Fingerprint string
}

// Found is what the test of a place says.
type Found struct {
	// Fingerprint is the one of the server of SSH.
	Fingerprint string

	hostKey string
	// keeps is how it keeps each file, for the copies of v1.0.0.
	keeps string
}

// Places keeps where the copies go. All the servers share them.
type Places struct {
	store *store.Store
	box   *secrets.Box

	mu   sync.Mutex
	keys map[string]waitingKey
}

type waitingKey struct {
	text string
	at   time.Time
}

// target is a place with its secret, ready to use.
type target struct {
	store.BackupPlace
	secret string
}

// NewPlaces returns the places of a panel.
func NewPlaces(db *store.Store, box *secrets.Box) *Places {
	return &Places{store: db, box: box, keys: map[string]waitingKey{}}
}

// List returns every place.
func (p *Places) List(ctx context.Context) ([]store.BackupPlace, error) {
	return p.store.BackupPlaces(ctx)
}

func noPlace() error { return spec.NotFound("backup.no_place", "there is no such place") }

// Get returns a place.
func (p *Places) Get(ctx context.Context, id int64) (store.BackupPlace, error) {
	found, err := p.store.BackupPlace(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return store.BackupPlace{}, noPlace()
	}
	return found, err
}

// Delete forgets a place. The copies that it has stay there.
func (p *Places) Delete(ctx context.Context, id int64) error {
	switch err := p.store.DeleteBackupPlace(ctx, id); {
	case errors.Is(err, store.ErrNotFound):
		return noPlace()
	case errors.Is(err, store.ErrPlaceUsed):
		return spec.Conflict("backup.place_used", "a backup sends its copies there")
	default:
		return err
	}
}

// NewKey creates the key of a new place of SSH. It returns its name, for the
// draft, and the line that the other server needs.
func (p *Places) NewKey() (name, line string, err error) {
	text, err := remote.NewKey()
	if err != nil {
		return "", "", err
	}
	line, err = lineOf(text)
	if err != nil {
		return "", "", err
	}
	name = rand.Text()
	p.mu.Lock()
	defer p.mu.Unlock()
	oldest := ""
	for other, key := range p.keys {
		if time.Since(key.at) > keyLife {
			delete(p.keys, other)
		} else if oldest == "" || key.at.Before(p.keys[oldest].at) {
			oldest = other
		}
	}
	if len(p.keys) >= maxKeys {
		delete(p.keys, oldest)
	}
	p.keys[name] = waitingKey{text: text, at: time.Now()}
	return name, line, nil
}

// lineOf is the line that lets the key of a place in. Besides that, the key
// opens nothing: no terminal, no port and no agent.
func lineOf(text string) (string, error) {
	key, err := remote.ParseKey(text)
	if err != nil {
		return "", err
	}
	return "restrict " + key.Public() + "-backups", nil
}

func (p *Places) waiting(name string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key, found := p.keys[name]
	if !found || time.Since(key.at) > keyLife {
		return "", false
	}
	return key.text, true
}

func (p *Places) used(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.keys, name)
}

// open returns a place with its secret.
func (p *Places) open(ctx context.Context, id int64) (target, error) {
	found, err := p.Get(ctx, id)
	if err != nil {
		return target{}, err
	}
	t := target{BackupPlace: found}
	if len(found.Secret) == 0 {
		return t, nil
	}
	if t.secret, err = p.box.Open(found.Secret, secretPurpose); err != nil {
		return target{}, spec.Conflict("backup.secret_lost", "the panel lost the key that opens the password of the place: write it again")
	}
	return t, nil
}

// printable says whether a text can be shown in one line.
func printable(text string, limit int) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, func(r rune) bool { return !unicode.IsPrint(r) })
}

// cleanPath checks a folder. rsync would understand some characters as a
// pattern.
func cleanPath(text string, absolute bool) (string, bool) {
	text = strings.TrimSpace(text)
	if !printable(text, maxPath) || strings.ContainsAny(text, `*?[]\"'~`) || strings.HasPrefix(text, "-") {
		return text, false
	}
	if text == "" {
		return "", !absolute
	}
	if slices.Contains(strings.Split(text, "/"), "..") {
		return text, false
	}
	text = path.Clean(text)
	return text, text != "/" && text != "." && (!absolute || strings.HasPrefix(text, "/"))
}

type problems []spec.FieldError

func (p *problems) add(field, code, detail string) {
	*p = append(*p, spec.FieldError{Field: field, Code: code, Detail: detail})
}

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return &spec.Error{Status: http.StatusUnprocessableEntity, Code: "request.invalid", Detail: "the request is not valid", Fields: p}
}

// cleanFlags divides what somebody wrote, one or several in each line, in flags
// with their values.
func cleanFlags(lines []string) []string {
	var out []string
	for _, line := range lines {
		line = strings.TrimSpace(line)
		for line != "" {
			at := strings.Index(line, " --")
			if at < 0 {
				at = len(line)
			}
			out = append(out, strings.TrimSpace(line[:at]))
			line = strings.TrimSpace(line[at:])
		}
	}
	return out
}

// prepare checks a draft, and completes it with what the place already has. id
// is zero for a new one. What a copy needs to be found never changes: the kind,
// the area and the path.
func (p *Places) prepare(ctx context.Context, id int64, draft PlaceDraft) (target, error) {
	t := target{BackupPlace: store.BackupPlace{
		ID: id, Name: strings.TrimSpace(draft.Name), Kind: draft.Kind, Server: draft.Server, Address: strings.TrimSpace(draft.Address), Port: draft.Port,
		Username: strings.TrimSpace(draft.Username), Area: strings.TrimSpace(draft.Area), Region: strings.TrimSpace(draft.Region), Path: draft.Path,
		Flags: cleanFlags(draft.Flags),
	}}
	var old store.BackupPlace
	if id != 0 {
		var err error
		if old, err = p.Get(ctx, id); err != nil {
			return target{}, err
		}
		t.Kind, t.Area, t.Path = old.Kind, old.Area, old.Path
		t.Public, t.HostKey = old.Public, old.HostKey
	}
	var wrong problems
	if t.Name == "" || !printable(t.Name, maxName) {
		wrong.add("name", "invalid_format", fmt.Sprintf("it needs a name of at most %d characters", maxName))
	}
	if t.Port < 0 || t.Port > 65535 {
		wrong.add("port", "too_large", "it is a number from 1 to 65535")
	}
	clean, ok := cleanPath(t.Path, t.Kind == KindFolder)
	if !ok {
		wrong.add("path", "invalid_format", "it is a folder, without the characters that rsync uses for a pattern")
	}
	t.Path = clean
	if t.Kind != KindS3 {
		t.Flags = nil
	}
	switch t.Kind {
	case KindSSH, KindRsync:
		t.Address = strings.ToLower(strings.Trim(t.Address, "[]"))
		if !remote.ValidHost(t.Address) {
			wrong.add("address", "invalid_format", "it is a name or an IP address, without a protocol or a port")
		}
		t.Region = ""
		if t.Kind == KindSSH {
			t.Port, t.Area = cmp.Or(t.Port, 22), ""
			if !remote.ValidUser(t.Username) {
				wrong.add("username", "invalid_format", "it is not the name of a user")
			}
			break
		}
		t.Port = cmp.Or(t.Port, 873)
		if !modulePattern.MatchString(t.Area) {
			wrong.add("area", "invalid_format", "it is not the name of a module of rsync")
		}
		if t.Username != "" && !remote.ValidUser(t.Username) {
			wrong.add("username", "invalid_format", "it is not the name of a user")
		}
	case KindFolder:
		t.Address, t.Port, t.Username, t.Area, t.Region = "", 0, "", "", ""
		if t.Server == 0 {
			wrong.add("server", "required", "a folder is of one server")
		}
	case KindS3:
		t.Port = 0
		t.Path = strings.Trim(t.Path, "/")
		if !bucketPattern.MatchString(t.Area) {
			wrong.add("area", "invalid_format", "it is not the name of a bucket")
		} else if _, err := s3.New(s3.Config{Endpoint: t.Address, Region: t.Region, Bucket: t.Area}); err != nil {
			wrong.add("address", "invalid_format", "it is an address as https://s3.example.com")
		} else if _, err := s3.New(s3.Config{Endpoint: t.Address, Region: t.Region, Bucket: t.Area, Flags: t.Flags}); err != nil {
			var flag *s3.FlagError
			code := "invalid_format"
			if errors.As(err, &flag) && !flag.Value {
				code = "not_found"
			}
			wrong.add("flags", code, err.Error())
		}
		if !regionPattern.MatchString(t.Region) {
			wrong.add("region", "invalid_format", "it is not the name of a region")
		}
		if !accessPattern.MatchString(t.Username) {
			wrong.add("username", "invalid_format", "it is not a key of a storage")
		}
	default:
		wrong.add("kind", "not_allowed", "there is no such kind of place")
	}
	if err := wrong.err(); err != nil {
		return target{}, err
	}
	if t.Server != 0 && (id == 0 || t.Server != old.Server) {
		if err := p.onlyFor(ctx, id, t.Server); err != nil {
			return target{}, err
		}
	}
	return t, p.unlock(&t, old, draft)
}

// onlyFor fails when a place cannot be only for a server.
func (p *Places) onlyFor(ctx context.Context, id, server int64) error {
	servers, err := p.store.Servers(ctx)
	if err != nil {
		return err
	}
	exists := false
	for _, other := range servers {
		if other.ID == server {
			exists = true
			continue
		}
		plans, err := p.store.BackupPlans(ctx, other.ID)
		if err != nil {
			return err
		}
		if id != 0 && slices.ContainsFunc(plans, func(plan store.BackupPlan) bool { return slices.Contains(plan.Places, id) }) {
			return spec.Conflict("backup.place_used", "a backup of another server sends its copies there")
		}
	}
	if !exists {
		return spec.Invalid("server", "not_found", "there is no such server")
	}
	return nil
}

// unlock finds the secret of a place that somebody writes.
func (p *Places) unlock(t *target, old store.BackupPlace, draft PlaceDraft) error {
	secret := draft.Secret
	switch t.Kind {
	case KindFolder:
		return nil
	case KindSSH:
		secret = ""
		if draft.Key != "" {
			var found bool
			if secret, found = p.waiting(draft.Key); !found {
				return spec.Conflict("backup.key_gone", "the panel does not have this key anymore: create another one, and write its line in the server")
			}
			line, err := lineOf(secret)
			if err != nil {
				return err
			}
			t.Public = line
		} else if t.ID == 0 {
			return spec.Invalid("key", "required", "it needs a key")
		}
	case KindRsync:
		if t.Username == "" {
			return nil
		}
		if strings.ContainsAny(secret, "\r\n\x00") || len(secret) > 1024 {
			return spec.Invalid("secret", "invalid_format", "a password of rsync is one line")
		}
	case KindS3:
		if secret != "" && !accessPattern.MatchString(secret) {
			return spec.Invalid("secret", "invalid_format", "it is not a key of a storage")
		}
	}
	if secret == "" {
		// The secret only goes to the address that it was written for.
		if t.ID == 0 || len(old.Secret) == 0 || t.Kind != KindSSH && (old.Address != t.Address || old.Port != t.Port || old.Username != t.Username) {
			return spec.Invalid("secret", "required", "it needs its password")
		}
		var err error
		if secret, err = p.box.Open(old.Secret, secretPurpose); err != nil {
			return spec.Conflict("backup.secret_lost", "the panel lost the key that opens the password of the place: write it again")
		}
	}
	closed, err := p.box.Close(secret, secretPurpose)
	if err != nil {
		return err
	}
	t.Secret, t.secret = closed, secret
	return nil
}

// save stores a place that was tested.
func (p *Places) save(ctx context.Context, t target, draft PlaceDraft, found Found) (store.BackupPlace, error) {
	if t.Kind == KindSSH && draft.Fingerprint != found.Fingerprint {
		return store.BackupPlace{}, &spec.Error{
			Status: http.StatusConflict, Code: "backup.fingerprint", Detail: "the server has another fingerprint: " + found.Fingerprint,
			Fields: []spec.FieldError{{Field: "fingerprint", Code: "backup.fingerprint", Detail: found.Fingerprint}},
		}
	}
	t.HostKey, t.Keeps = found.hostKey, found.keeps
	stored, err := p.store.SetBackupPlace(ctx, t.BackupPlace)
	switch {
	case errors.Is(err, store.ErrBackupName):
		return store.BackupPlace{}, spec.Conflict("backup.place_name", "another place has this name")
	case errors.Is(err, store.ErrNoServer):
		return store.BackupPlace{}, spec.Invalid("server", "not_found", "there is no such server")
	case err != nil:
		return store.BackupPlace{}, err
	}
	p.used(draft.Key)
	return stored, nil
}

// Fingerprint is how people compare the key of the server of a place.
func Fingerprint(place store.BackupPlace) string { return remote.Fingerprint(place.HostKey) }
