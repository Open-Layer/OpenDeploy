package api

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-Layer/OpenDeploy/apps/server/internal/api/spec"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/docker"
	"github.com/Open-Layer/OpenDeploy/apps/server/internal/rbac"
)

// Pod is a group of containers of Podman.
type Pod struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	State      string          `json:"state" enum:"created,running,degraded,paused,stopped,exited,error" doc:"\"degraded\" says that only some of its containers run."`
	Created    time.Time       `json:"createdAt"`
	Networks   []string        `json:"networks"`
	Ports      []PublishedPort `json:"ports" doc:"The ones that its containers share."`
	Containers []PodContainer  `json:"containers" doc:"Without the one of Podman itself, which holds what the others share."`
	Self       bool            `json:"self" doc:"Whether the container of the panel is in it. The panel does not change that one."`
}

// PodContainer is a container of a pod.
type PodContainer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state" doc:"As in the list of the containers."`
}

type podInput struct {
	Name string `path:"name" doc:"The name or the identifier of the pod."`
}

func podFrom(pod docker.Pod) Pod {
	out := Pod{
		ID: pod.ID, Name: pod.Name, State: pod.State, Created: pod.Created, Networks: list(pod.Networks), Ports: publishedPorts(pod.Ports),
		Containers: make([]PodContainer, 0, len(pod.Containers)), Self: pod.Self,
	}
	for _, item := range pod.Containers {
		out.Containers = append(out.Containers, PodContainer{ID: item.ID, Name: item.Name, State: item.State})
	}
	return out
}

func notePod(ctx context.Context, name string) string {
	if pod, err := on(ctx).Engine.Pod(ctx, name); err == nil {
		name = pod.Name
	}
	note(ctx, "pod", name)
	return name
}

func registerPods(reg *spec.Registry, deps Dependencies) {
	read, write, run := string(rbac.ResourcesRead), string(rbac.ResourcesWrite), string(rbac.ContainersRun)
	const (
		onlyPodman = "Only Podman has pods: with Docker, it answers with the code `pod.not_supported`."
		ends       = "If Podman deletes one of its containers when it stops, and that one has access to the server, this needs the permission `host.access` too."
	)

	spec.Handle(reg, spec.Operation{
		ID: "pods.list", Method: http.MethodGet, Path: onServer + "/pods", Tag: tagPods, Permission: read,
		Summary: "Lists the pods.", Description: onlyPodman,
	}, func(ctx context.Context, _ *struct{}) ([]Pod, error) {
		pods, err := on(ctx).Engine.Pods(ctx)
		if err != nil {
			return nil, dockerError(err, kindPod)
		}
		out := make([]Pod, 0, len(pods))
		for _, pod := range pods {
			out = append(out, podFrom(pod))
		}
		return out, nil
	})

	spec.Handle(reg, spec.Operation{
		ID: "pods.get", Method: http.MethodGet, Path: onServer + "/pods/{name}", Tag: tagPods, Permission: read,
		Summary: "Describes a pod.",
	}, func(ctx context.Context, in *podInput) (Pod, error) {
		pod, err := on(ctx).Engine.Pod(ctx, in.Name)
		if err != nil {
			return Pod{}, dockerError(err, kindPod)
		}
		return podFrom(pod), nil
	})

	for _, action := range []struct {
		name        docker.Action
		summary     string
		description string
	}{
		{docker.ActionStart, "Starts the containers of a pod.", ""},
		{docker.ActionStop, "Stops the containers of a pod, and gives them time to end.", ends},
		{docker.ActionRestart, "Stops the containers of a pod and starts them again.", ends},
	} {
		spec.Handle(reg, spec.Operation{
			ID: "pods." + string(action.name), Method: http.MethodPost, Path: onServer + "/pods/{name}/" + string(action.name),
			Tag: tagPods, Permission: run, Timeout: changeTime, Summary: action.summary, Description: action.description,
		}, func(ctx context.Context, in *podInput) (spec.None, error) {
			notePod(ctx, in.Name)
			err := on(ctx).Engine.ControlPod(ctx, in.Name, action.name, docker.ChangeOptions{AllowHostAccess: can(ctx, rbac.HostAccess)})
			return spec.None{}, dockerError(err, kindPod)
		})
	}

	spec.Handle(reg, spec.Operation{
		ID: "pods.delete", Method: http.MethodDelete, Path: onServer + "/pods/{name}", Tag: tagPods, Permission: write,
		Timeout:     changeTime,
		Summary:     "Deletes a pod with its containers.",
		Description: "If one of them has access to the server, this needs the permission `host.access` too.",
	}, func(ctx context.Context, in *struct {
		Name  string `path:"name" doc:"The name or the identifier of the pod."`
		Force bool   `query:"force" doc:"Deletes it also if some of its containers run."`
	}) (spec.None, error) {
		name := notePod(ctx, in.Name)
		err := on(ctx).Engine.RemovePod(ctx, in.Name, docker.RemoveOptions{Force: in.Force, AllowHostAccess: can(ctx, rbac.HostAccess)})
		deps.audit(ctx, "pod.delete", "pod", name, "failed", err != nil)
		return spec.None{}, dockerError(err, kindPod)
	})
}
