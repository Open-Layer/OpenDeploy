package dockertest

import (
	"context"
	"fmt"
	"slices"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// Pods returns StoredPods, or the error of an engine without pods.
func (f *Fake) Pods(ctx context.Context) ([]docker.Pod, error) {
	if err := f.call(ctx, "Pods"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.InfoValue.Podman {
		return nil, docker.ErrNoPods
	}
	return slices.Clone(f.StoredPods), nil
}

// Pod finds one of StoredPods.
func (f *Fake) Pod(ctx context.Context, name string) (docker.Pod, error) {
	pods, err := f.Pods(ctx)
	if err != nil {
		return docker.Pod{}, err
	}
	at := slices.IndexFunc(pods, func(pod docker.Pod) bool { return pod.Name == name || pod.ID == name })
	if at < 0 {
		return docker.Pod{}, fmt.Errorf("%w: there is no pod with the name %q", docker.ErrNotFound, name)
	}
	return pods[at], nil
}

// changePod finds a pod that somebody wants to change, with the rules of its
// containers.
func (f *Fake) changePod(ctx context.Context, name string) (docker.Pod, error) {
	pod, err := f.Pod(ctx, name)
	if err == nil && pod.Self {
		err = docker.ErrSelf
	}
	return pod, err
}

// ControlPod changes the state of a pod.
func (f *Fake) ControlPod(ctx context.Context, name string, action docker.Action, options docker.ChangeOptions) error {
	pod, err := f.changePod(ctx, name)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record("ControlPod", pod.Name, []any{action, options})
	if f.ChangeErr != nil {
		return f.ChangeErr
	}
	for i := range f.StoredPods {
		if f.StoredPods[i].ID != pod.ID {
			continue
		}
		f.StoredPods[i].State = docker.StateRunning
		if action == docker.ActionStop {
			f.StoredPods[i].State = docker.StateExited
		}
	}
	return nil
}

// RemovePod takes a pod away. One of its containers with access to the server
// needs the option that allows it.
func (f *Fake) RemovePod(ctx context.Context, name string, options docker.RemoveOptions) error {
	pod, err := f.changePod(ctx, name)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.stored {
		if slices.ContainsFunc(pod.Containers, func(item docker.PodContainer) bool { return item.ID == c.ID }) {
			if err := deletable(options.AllowHostAccess, c); err != nil {
				return err
			}
		}
	}
	f.record("RemovePod", pod.Name, options)
	if pod.State == docker.StateRunning && !options.Force {
		return fmt.Errorf("%w: pod %s has running containers", docker.ErrConflict, pod.ID)
	}
	f.StoredPods = slices.DeleteFunc(f.StoredPods, func(other docker.Pod) bool { return other.ID == pod.ID })
	return nil
}
