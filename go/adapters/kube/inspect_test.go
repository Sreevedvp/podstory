package kube

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/sreevedvp/podstory/go/core"
)

func TestInspect(t *testing.T) {
	end := metav1.NewTime(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "payments", Name: "api-1"},
		Spec:       corev1.PodSpec{NodeName: "worker-1", Containers: []corev1.Container{{Name: "api", Image: "api:1"}, {Name: "new"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{
			Name: "api", RestartCount: 2,
			State:                corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137, FinishedAt: end}},
		}}},
	}
	got, err := NewSource(fake.NewClientset(pod)).Inspect(t.Context(), "payments", "api-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Node != "worker-1" || len(got.Containers) != 2 {
		t.Fatalf("got %+v", got)
	}
	api := got.Containers[0]
	if api.Image != "api:1" || api.Restarts != 2 || api.State.Reason != "CrashLoopBackOff" || api.Last == nil || api.Last.ExitCode != 137 || !api.Last.FinishedAt.Equal(end.Time) {
		t.Errorf("got %+v, last %+v", api, api.Last)
	}
	if fresh := got.Containers[1]; fresh.State.Kind != core.StateWaiting || fresh.Last != nil {
		t.Errorf("got %+v", fresh)
	}
}

func TestBothFormsOfEvents(t *testing.T) {
	early, late := metav1.NewTime(time.Unix(100, 0)), metav1.NewTime(time.Unix(200, 0))
	old := eventOf(&corev1.Event{
		Reason: "Unhealthy", Message: "Liveness probe failed: \n", Count: 7, FirstTimestamp: early, LastTimestamp: late,
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api-1", FieldPath: "spec.containers{api}"},
	})
	if old.Object != "Pod/api-1" || old.Container != "api" || old.Count != 7 || old.FirstSeen.Unix() != 100 || old.LastSeen.Unix() != 200 || old.Message != "Liveness probe failed:" {
		t.Errorf("got %+v", old)
	}
	recent := eventOf(&corev1.Event{
		EventTime: metav1.NewMicroTime(early.Time),
		Series:    &corev1.EventSeries{Count: 3, LastObservedTime: metav1.NewMicroTime(late.Time)},
	})
	if recent.Count != 3 || recent.FirstSeen.Unix() != 100 || recent.LastSeen.Unix() != 200 || recent.Container != "" {
		t.Errorf("got %+v", recent)
	}
}
