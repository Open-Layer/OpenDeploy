package dockertest

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// OpenSandbox starts one with an image that the engine has.
func (f *Fake) OpenSandbox(ctx context.Context, spec docker.SandboxSpec) (docker.Sandbox, error) {
	if err := f.call(ctx, "OpenSandbox"); err != nil {
		return docker.Sandbox{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.Pulled, spec.Image) {
		return docker.Sandbox{}, fmt.Errorf("%w: %s", docker.ErrImageMissing, spec.Image)
	}
	if slices.ContainsFunc(f.OpenSandboxes, func(one docker.Sandbox) bool { return one.Name == spec.Name }) {
		return docker.Sandbox{}, docker.ErrNameTaken
	}
	f.record("OpenSandbox", spec.Name, spec)
	if f.ChangeErr != nil {
		return docker.Sandbox{}, f.ChangeErr
	}
	now := time.Now().UTC()
	one := docker.Sandbox{
		ID: "sandbox-" + spec.Name, Name: spec.Name, Image: spec.Image, Owner: spec.Owner, CPUs: spec.CPUs, Memory: spec.Memory, Internet: spec.Internet,
		Runtime: spec.Runtime, Created: now, Until: now.Add(spec.Life), Port: spec.Port, Public: spec.Public,
	}
	if spec.Port != 0 {
		one.HostPort = 32768
	}
	f.OpenSandboxes = append(f.OpenSandboxes, one)
	return one, nil
}

// Sandboxes lists the ones that somebody opened.
func (f *Fake) Sandboxes(ctx context.Context) ([]docker.Sandbox, error) {
	if err := f.call(ctx, "Sandboxes"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.OpenSandboxes), nil
}

// RunInSandbox does what SandboxRun says. Without it, every program ends well.
func (f *Fake) RunInSandbox(ctx context.Context, name string, options docker.SandboxRun) (docker.SandboxResult, error) {
	if err := f.call(ctx, "RunInSandbox"); err != nil {
		return docker.SandboxResult{}, err
	}
	f.mu.Lock()
	found := slices.ContainsFunc(f.OpenSandboxes, func(one docker.Sandbox) bool { return one.Name == name })
	run := f.SandboxRun
	if found {
		f.record("RunInSandbox", name, options)
	}
	f.mu.Unlock()
	if !found {
		return docker.SandboxResult{}, fmt.Errorf("%w: there is no sandbox %s", docker.ErrNotFound, name)
	}
	if run == nil {
		return docker.SandboxResult{}, nil
	}
	return run(ctx, name, options)
}

// CloseSandbox deletes one.
func (f *Fake) CloseSandbox(ctx context.Context, name string) error {
	if err := f.call(ctx, "CloseSandbox"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	at := slices.IndexFunc(f.OpenSandboxes, func(one docker.Sandbox) bool { return one.Name == name })
	if at < 0 {
		return fmt.Errorf("%w: there is no sandbox %s", docker.ErrNotFound, name)
	}
	f.record("CloseSandbox", name, nil)
	f.OpenSandboxes = slices.Delete(f.OpenSandboxes, at, at+1)
	return f.ChangeErr
}
