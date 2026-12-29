package dockertest

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
)

// checkStack is a simple version of what the real client checks. The caller
// holds the lock.
func (f *Fake) checkStack(spec docker.StackSpec, options docker.ChangeOptions) (docker.StackPlan, error) {
	var plan docker.StackPlan
	if f.Err != nil {
		return plan, f.Err
	}
	for _, c := range f.stored {
		if c.Project != spec.Name {
			continue
		}
		if c.Self {
			return plan, docker.ErrSelf
		}
		if !slices.ContainsFunc(spec.Services, func(s docker.StackService) bool { return s.Name == c.Service }) {
			if err := deletable(options.AllowHostAccess, c); err != nil {
				return plan, err
			}
			plan.Removed = append(plan.Removed, c.Service)
		}
	}
	for _, service := range spec.Services {
		access := service.Container
		for _, m := range service.Mounts {
			access.Mounts = append(access.Mounts, m.MountSpec)
		}
		access.Networks = []string{service.NetworkMode}
		if reasons := hostAccess(access); len(reasons) > 0 {
			if !options.AllowHostAccess {
				return plan, &docker.ServiceError{Service: service.Name, Reason: &docker.HostAccessError{Reasons: reasons}}
			}
			plan.Access = append(plan.Access, docker.StackAccess{Kind: docker.KindService, Name: service.Name, Reasons: reasons})
			if slices.Contains(f.Unsure, service.Container.Image) {
				plan.Unsure = append(plan.Unsure, service.Container.Image)
			}
		}
		if image := service.Container.Image; !slices.Contains(f.Pulled, image) && !slices.Contains(plan.Missing, image) {
			plan.Missing = append(plan.Missing, image)
		}
	}
	return plan, nil
}

// CheckStack says what a deployment would do.
func (f *Fake) CheckStack(_ context.Context, spec docker.StackSpec, options docker.ChangeOptions) (docker.StackPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.checkStack(spec, options)
}

// DeployStack gives a container to each service, and takes the others of the
// project away. With StackGate it waits until the test closes it.
func (f *Fake) DeployStack(ctx context.Context, spec docker.StackSpec, options docker.ChangeOptions, report func(docker.StackProgress)) error {
	f.mu.Lock()
	f.record("DeployStack", spec.Name, spec)
	plan, err := f.checkStack(spec, options)
	gate, failure := f.StackGate, f.ChangeErr
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if len(plan.Missing) > 0 {
		return fmt.Errorf("%w: %s", docker.ErrImageMissing, plan.Missing[0])
	}
	for _, service := range spec.Services {
		report(docker.StackProgress{Service: service.Name, Step: docker.StepWaiting})
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if failure != nil {
		return failure
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stored = slices.DeleteFunc(f.stored, func(c *docker.Container) bool { return c.Project == spec.Name })
	for _, service := range spec.Services {
		var networks []docker.ContainerNetwork
		for _, connection := range service.Networks {
			networks = append(networks, docker.ContainerNetwork{Name: connection.Network})
		}
		for number := range service.Replicas {
			f.add(docker.Container{
				Name: fmt.Sprintf("%s-%s-%d", spec.Name, service.Name, number+1), Spec: service.Container, Networks: networks,
				Project: spec.Name, Service: service.Name, Created: time.Now().UTC(), StartedAt: time.Now().UTC(),
			})
		}
		report(docker.StackProgress{Service: service.Name, Step: docker.StepCreated})
	}
	return nil
}

// project finds the containers of a stack. The caller holds the lock.
func (f *Fake) project(name string) ([]*docker.Container, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	var out []*docker.Container
	for _, c := range f.stored {
		if c.Project != name {
			continue
		}
		if c.Self {
			return nil, docker.ErrSelf
		}
		out = append(out, c)
	}
	return out, nil
}

// ControlStack changes the state of the containers of a project.
func (f *Fake) ControlStack(_ context.Context, project string, action docker.Action, _ docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	list, err := f.project(project)
	if err != nil {
		return err
	}
	f.record("ControlStack", project, action)
	if len(list) == 0 {
		return fmt.Errorf("%w: the stack %s has no containers", docker.ErrNotFound, project)
	}
	if f.ChangeErr != nil {
		return f.ChangeErr
	}
	for _, c := range list {
		c.State = docker.StateRunning
		if action == docker.ActionStop {
			c.State = docker.StateExited
		}
	}
	return nil
}

// RemoveStack takes away the containers, the networks and maybe the volumes
// of a project.
func (f *Fake) RemoveStack(_ context.Context, project string, volumes bool, options docker.ChangeOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	list, err := f.project(project)
	if err != nil {
		return err
	}
	if err := deletable(options.AllowHostAccess, list...); err != nil {
		return err
	}
	f.record("RemoveStack", project, volumes)
	if f.ChangeErr != nil {
		return f.ChangeErr
	}
	f.stored = slices.DeleteFunc(f.stored, func(c *docker.Container) bool { return c.Project == project })
	f.StoredNetworks = slices.DeleteFunc(f.StoredNetworks, func(n docker.Network) bool { return n.Project == project })
	if volumes {
		f.StoredVolumes = slices.DeleteFunc(f.StoredVolumes, func(v docker.Volume) bool { return v.Project == project })
	}
	return nil
}
