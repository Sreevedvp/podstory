package kube

import (
	"context"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"

	"github.com/sreevedvp/podstory/go/core"
)

// maxEvents limits one list. A busy namespace can have many thousands.
const maxEvents = 1000

// Inspect reads a pod and its events.
func (s *Source) Inspect(ctx context.Context, namespace, name string) (core.PodSnapshot, error) {
	pod, err := s.client.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return core.PodSnapshot{}, translate(err)
	}
	// The ID leaves out events of an older pod with the same name.
	events, err := s.events(ctx, namespace, fields.Set{
		"involvedObject.kind": "Pod",
		"involvedObject.name": name,
		"involvedObject.uid":  string(pod.UID),
	})
	if err != nil {
		return core.PodSnapshot{}, err
	}
	snapshot := core.PodSnapshot{
		Namespace:     namespace,
		Name:          name,
		Node:          pod.Spec.NodeName,
		Phase:         string(pod.Status.Phase),
		Reason:        pod.Status.Reason,
		Message:       pod.Status.Message,
		Unschedulable: unschedulable(pod),
		Events:        events,
	}
	add := func(containers []corev1.Container, statuses []corev1.ContainerStatus, init bool) {
		for _, container := range containers {
			c := core.ContainerSnapshot{
				Name: container.Name, Init: init, Image: container.Image,
				State: core.ContainerState{Kind: core.StateWaiting},
			}
			for _, status := range statuses {
				if status.Name == container.Name {
					c.Ready = status.Ready
					c.Restarts = int(status.RestartCount)
					c.State = stateOf(status.State)
					if status.LastTerminationState.Terminated != nil {
						last := stateOf(status.LastTerminationState)
						c.Last = &last
					}
				}
			}
			snapshot.Containers = append(snapshot.Containers, c)
		}
	}
	add(pod.Spec.InitContainers, pod.Status.InitContainerStatuses, true)
	add(pod.Spec.Containers, pod.Status.ContainerStatuses, false)
	return snapshot, nil
}

// Events lists the events of a namespace.
func (s *Source) Events(ctx context.Context, namespace string) ([]core.Event, error) {
	return s.events(ctx, namespace, nil)
}

func (s *Source) events(ctx context.Context, namespace string, selector fields.Set) ([]core.Event, error) {
	list, err := s.client.CoreV1().Events(namespace).List(ctx, metav1.ListOptions{
		FieldSelector: selector.String(), Limit: maxEvents,
	})
	if err != nil {
		return nil, translate(err)
	}
	events := make([]core.Event, len(list.Items))
	for i := range list.Items {
		events[i] = eventOf(&list.Items[i])
	}
	return events, nil
}

// eventOf reads both forms of events: older ones have a count and two times, newer
// ones have one time and a series.
func eventOf(e *corev1.Event) core.Event {
	event := core.Event{
		Type: e.Type, Reason: e.Reason, Message: strings.TrimSpace(e.Message),
		Object: e.InvolvedObject.Kind + "/" + e.InvolvedObject.Name,
		Count:  max(1, int(e.Count)),
		// spec.containers{api} names the container.
		Container: between(e.InvolvedObject.FieldPath, "{", "}"),
		FirstSeen: firstTime(e.FirstTimestamp.Time, e.EventTime.Time, e.CreationTimestamp.Time),
		LastSeen:  firstTime(e.LastTimestamp.Time, e.EventTime.Time, e.CreationTimestamp.Time),
	}
	if e.Series != nil {
		event.Count = max(event.Count, int(e.Series.Count))
		event.LastSeen = firstTime(e.Series.LastObservedTime.Time, event.LastSeen)
	}
	return event
}

func firstTime(times ...time.Time) time.Time {
	for _, t := range times {
		if !t.IsZero() {
			return t.UTC()
		}
	}
	return time.Time{}
}

func between(text, start, end string) string {
	_, rest, found := strings.Cut(text, start)
	if !found {
		return ""
	}
	inner, _, _ := strings.Cut(rest, end)
	return inner
}

func stateOf(state corev1.ContainerState) core.ContainerState {
	switch {
	case state.Running != nil:
		return core.ContainerState{Kind: core.StateRunning, StartedAt: state.Running.StartedAt.UTC()}
	case state.Terminated != nil:
		t := state.Terminated
		return core.ContainerState{
			Kind: core.StateTerminated, Reason: t.Reason, Message: strings.TrimSpace(t.Message), ExitCode: int(t.ExitCode),
			StartedAt: t.StartedAt.UTC(), FinishedAt: t.FinishedAt.UTC(),
		}
	case state.Waiting != nil:
		return core.ContainerState{Kind: core.StateWaiting, Reason: state.Waiting.Reason, Message: state.Waiting.Message}
	default:
		return core.ContainerState{Kind: core.StateWaiting}
	}
}

// unschedulable returns the scheduler's explanation, or an empty string.
func unschedulable(pod *corev1.Pod) string {
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse && condition.Reason == corev1.PodReasonUnschedulable {
			return condition.Message
		}
	}
	return ""
}
