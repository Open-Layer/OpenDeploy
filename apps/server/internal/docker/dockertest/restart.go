package dockertest

import "context"

// RestartServer only writes down that somebody asked for it. With RestartErr it
// fails after it has the image, as a server without systemd does.
func (f *Fake) RestartServer(_ context.Context, known string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return known, f.Err
	}
	f.record("RestartServer", known, nil)
	return "sha256:restarter", f.RestartErr
}
