package dockertest

import (
	"context"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// OpenServerTerminal opens a terminal as the one of a container.
func (f *Fake) OpenServerTerminal(_ context.Context, known string, cols, rows uint) (docker.Terminal, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return nil, known, f.Err
	}
	f.record("OpenServerTerminal", known, nil)
	if f.HostErr != nil {
		return nil, known, f.HostErr
	}
	return f.openTerminal(cols, rows), "sha256:host", nil
}

// CloseServerTerminals only counts that somebody asked for it.
func (f *Fake) CloseServerTerminals(ctx context.Context) error {
	return f.call(ctx, "CloseServerTerminals")
}

// PanelContainer returns Panel.
func (f *Fake) PanelContainer(context.Context) (docker.PanelContainer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return docker.PanelContainer{}, f.Err
	}
	if f.Panel == nil {
		return docker.PanelContainer{}, docker.ErrNotFound
	}
	return *f.Panel, nil
}

// StartUpgrade starts one that runs until somebody changes Upgrades.
func (f *Fake) StartUpgrade(_ context.Context, known string, upgrade docker.Upgrade, _ *docker.Credentials) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return known, f.Err
	}
	f.record("StartUpgrade", upgrade.Repository+":"+upgrade.Version, upgrade)
	if f.HostErr != nil {
		return known, f.HostErr
	}
	f.Upgrades = append(f.Upgrades, docker.UpgradeJob{ID: "job", Version: upgrade.Version, Running: true})
	return "sha256:host", nil
}

// UpgradeJob returns the last one of Upgrades.
func (f *Fake) UpgradeJob(context.Context) (*docker.UpgradeJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil || len(f.Upgrades) == 0 {
		return nil, f.Err
	}
	last := f.Upgrades[len(f.Upgrades)-1]
	return &last, nil
}

// ForgetUpgrade takes one from Upgrades.
func (f *Fake) ForgetUpgrade(_ context.Context, job *docker.UpgradeJob) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Upgrades = slices.DeleteFunc(f.Upgrades, func(one docker.UpgradeJob) bool { return one.ID == job.ID })
	return f.Err
}
