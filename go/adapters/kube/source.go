// Package kube reads pods and logs through the Kubernetes API.
package kube

import (
	"context"
	"fmt"
	"io"
	"net/http"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	"github.com/sreevedvp/podstory/go/core"
)

// Source is a core.LogSource for one cluster. It needs permission to get and
// list pods and events, and to get pod logs.
type Source struct {
	client kubernetes.Interface
}

var _ core.LogSource = (*Source)(nil)

// NewSource uses the given client. The client must not have a request timeout,
// because that would also end log streams.
func NewSource(client kubernetes.Interface) *Source {
	return &Source{client: client}
}

// Targets lists every container of every pod, in the order of the pod spec.
func (s *Source) Targets(ctx context.Context, namespace string) ([]core.TargetStatus, error) {
	pods, err := s.client.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, translate(err)
	}
	targets := []core.TargetStatus{}
	for i := range pods.Items {
		targets = append(targets, podTargets(&pods.Items[i])...)
	}
	return targets, nil
}

func podTargets(pod *corev1.Pod) []core.TargetStatus {
	statuses := map[string]corev1.ContainerStatus{}
	for _, list := range [][]corev1.ContainerStatus{
		pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses, pod.Status.EphemeralContainerStatuses,
	} {
		for _, status := range list {
			statuses[status.Name] = status
		}
	}
	reason := pod.Status.Reason
	if unschedulable(pod) != "" {
		reason = corev1.PodReasonUnschedulable
	}
	var targets []core.TargetStatus
	add := func(name string, init bool) {
		target := core.TargetStatus{
			Target: core.Target{Namespace: pod.Namespace, Pod: pod.Name, Container: name},
			Node:   pod.Spec.NodeName,
			Init:   init,
			State:  "waiting",
			Reason: reason,
		}
		if status, found := statuses[name]; found {
			target.Ready = status.Ready
			target.Restarts = int(status.RestartCount)
			target.State, target.Reason = describe(status.State)
			if last := status.LastTerminationState.Terminated; last != nil {
				target.LastExit = last.FinishedAt.Time
			}
		}
		targets = append(targets, target)
	}
	for _, container := range pod.Spec.InitContainers {
		add(container.Name, true)
	}
	for _, container := range pod.Spec.Containers {
		add(container.Name, false)
	}
	for _, container := range pod.Spec.EphemeralContainers {
		add(container.Name, false)
	}
	return targets
}

func describe(state corev1.ContainerState) (name, reason string) {
	switch {
	case state.Running != nil:
		return "running", ""
	case state.Terminated != nil:
		return "terminated", state.Terminated.Reason
	case state.Waiting != nil:
		return "waiting", state.Waiting.Reason
	default:
		return "waiting", ""
	}
}

// Stream opens the pod log API. Each line starts with the time at which the
// container runtime received it.
func (s *Source) Stream(ctx context.Context, target core.Target, options core.StreamOptions) (io.ReadCloser, error) {
	query := &corev1.PodLogOptions{
		Container:  target.Container,
		Follow:     options.Follow && !options.Previous,
		Previous:   options.Previous,
		Timestamps: true,
	}
	if options.Tail >= 0 {
		tail := int64(options.Tail)
		query.TailLines = &tail
	}
	if !options.Since.IsZero() {
		since := metav1.NewTime(options.Since)
		query.SinceTime = &since
	}
	body, err := s.client.CoreV1().Pods(target.Namespace).GetLogs(target.Pod, query).Stream(ctx)
	if err != nil {
		return nil, translate(err)
	}
	return body, nil
}

// translate keeps the original error for the server's log.
func translate(err error) error {
	switch {
	case apierrors.IsNotFound(err):
		return fmt.Errorf("%w: %w", core.ErrNotFound, err)
	case apierrors.ReasonForError(err) == metav1.StatusReasonBadRequest,
		apierrors.ReasonForError(err) == metav1.StatusReasonUnknown && statusCode(err) == http.StatusBadRequest:
		// Kubernetes answers this way when the container has not started, when it
		// has no previous run, and when a pod has several containers and none was
		// named. In each case there is no log to show.
		return fmt.Errorf("%w: %w", core.ErrNotFound, err)
	default:
		return err
	}
}

func statusCode(err error) int32 {
	if status, ok := err.(apierrors.APIStatus); ok {
		return status.Status().Code
	}
	return 0
}
