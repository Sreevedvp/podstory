package kube

import (
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/sreevedvp/podstory/go/core"
)

func TestTargets(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "payments", Name: "api-1"},
		Spec: corev1.PodSpec{
			NodeName:       "worker-1",
			InitContainers: []corev1.Container{{Name: "setup"}},
			Containers:     []corev1.Container{{Name: "api"}, {Name: "new"}},
		},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{{Name: "setup", State: corev1.ContainerState{
				Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "api", Ready: true, RestartCount: 3,
				State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}},
		},
	}
	other := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "x"}}
	got, err := NewSource(fake.NewClientset(pod, other)).Targets(t.Context(), "payments")
	if err != nil {
		t.Fatal(err)
	}
	target := func(container string) core.Target {
		return core.Target{Namespace: "payments", Pod: "api-1", Container: container}
	}
	want := []core.TargetStatus{
		{Target: target("setup"), Node: "worker-1", Init: true, State: "terminated", Reason: "Completed"},
		{Target: target("api"), Node: "worker-1", State: "running", Ready: true, Restarts: 3},
		{Target: target("new"), Node: "worker-1", State: "waiting"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got  %+v\nwant %+v", got[i], want[i])
		}
	}
}

func TestErrors(t *testing.T) {
	pods := schema.GroupResource{Resource: "pods"}
	if err := translate(apierrors.NewNotFound(pods, "x")); !errors.Is(err, core.ErrNotFound) {
		t.Error(err)
	}
	if err := translate(apierrors.NewBadRequest("previous terminated container not found")); !errors.Is(err, core.ErrNotFound) {
		t.Error(err)
	}
	if err := translate(apierrors.NewForbidden(pods, "x", nil)); errors.Is(err, core.ErrNotFound) {
		t.Error(err)
	}
}
