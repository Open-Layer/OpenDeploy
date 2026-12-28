package outside

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestWhatThePanelVisits(t *testing.T) {
	n := &Network{Port: 9700}
	cases := map[string]struct{ forbidden, private bool }{
		"93.184.215.14:443":                  {},
		"[2606:2800:21f:cb07::1]:443":        {},
		"127.0.0.1:80":                       {forbidden: true},
		"127.8.8.8:80":                       {forbidden: true},
		"[::1]:80":                           {forbidden: true},
		"[::ffff:127.0.0.1]:80":              {forbidden: true},
		"0.0.0.0:80":                         {forbidden: true},
		"0.1.2.3:80":                         {forbidden: true},
		"[::]:80":                            {forbidden: true},
		"169.254.169.254:80":                 {forbidden: true},
		"[::ffff:169.254.169.254]:80":        {forbidden: true},
		"[fe80::1%eth0]:80":                  {forbidden: true},
		"[fd00:ec2::254]:80":                 {forbidden: true},
		"168.63.129.16:80":                   {forbidden: true},
		"100.100.100.200:80":                 {forbidden: true},
		"224.0.0.1:80":                       {forbidden: true},
		"255.255.255.255:80":                 {forbidden: true},
		"10.0.0.5:80":                        {private: true},
		"172.17.0.1:80":                      {private: true},
		"192.168.1.9:80":                     {private: true},
		"[::ffff:192.168.1.9]:80":            {private: true},
		"100.64.3.2:80":                      {private: true},
		"[fd12:3456::1]:80":                  {private: true},
		"[64:ff9b::7f00:1]:80":               {private: true},
		"[2002:7f00:1::]:80":                 {private: true},
		"[::127.0.0.1]:80":                   {private: true},
		"[2001:0:53aa:64c:0:0:80ff:fffe]:80": {private: true},
	}
	for text, want := range cases {
		address := netip.MustParseAddrPort(text)
		if err := n.Check(address, false); errors.Is(err, ErrForbidden) != want.forbidden || errors.Is(err, ErrPrivate) != want.private {
			t.Errorf("%s: %v", text, err)
		}
		if err := n.Check(address, true); errors.Is(err, ErrForbidden) != want.forbidden || errors.Is(err, ErrPrivate) {
			t.Errorf("%s for an administrator: %v", text, err)
		}
	}

	// The addresses of this computer, with the port of the panel.
	all, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range all {
		ip, ok := netip.AddrFromSlice(one.(*net.IPNet).IP)
		if !ok || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
			continue
		}
		if err := n.Check(netip.AddrPortFrom(ip, 9700), true); !errors.Is(err, ErrForbidden) {
			t.Errorf("the panel at %s: %v", ip, err)
		}
		if err := n.Check(netip.AddrPortFrom(ip, 9701), true); err != nil {
			t.Errorf("another port at %s: %v", ip, err)
		}
	}
}

func TestTheConnectionIsWhatIsChecked(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("somebody visited it") }))
	defer s.Close()
	n := &Network{}
	client := http.Client{Transport: n.Transport(true, nil)}
	// A name, whose address the panel only knows when it opens the connection.
	address := strings.Replace(s.URL, "127.0.0.1", "localhost", 1) + "/bot-SECRET"
	_, err := client.Get(address) //nolint:bodyclose // There is no answer.
	if ProblemOf(err) != ProblemForbidden {
		t.Errorf("a visit to the server itself: %v", err)
	}
	if err := Clean(err); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("the error has the address: %v", err)
	}
	if err := n.Resolve(t.Context(), "localhost", 80, true); !errors.Is(err, ErrForbidden) {
		t.Errorf("the name of the server itself: %v", err)
	}
	if err := n.Resolve(t.Context(), "nobody.invalid", 80, false); err != nil {
		t.Errorf("a name that nobody knows: %v", err)
	}
	if _, err := client.Get("http://nobody.invalid/"); ProblemOf(err) != ProblemName { //nolint:bodyclose // There is no answer.
		t.Errorf("a name that nobody knows is %q", ProblemOf(err))
	}
}

func TestWhyAVisitFails(t *testing.T) {
	s := httptest.NewTLSServer(http.NotFoundHandler())
	n := &Network{Allow: func(netip.AddrPort) bool { return true }}
	client := http.Client{Transport: n.Transport(false, nil)}
	if _, err := client.Get(s.URL); ProblemOf(err) != ProblemCertificate { //nolint:bodyclose // There is no answer.
		t.Errorf("a certificate that nobody signed is %q: %v", ProblemOf(err), err)
	}
	s.Close()
	if _, err := client.Get(s.URL); ProblemOf(err) != ProblemConnection { //nolint:bodyclose // There is no answer.
		t.Errorf("a server that is off is %q: %v", ProblemOf(err), err)
	}
}
