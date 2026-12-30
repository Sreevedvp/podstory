package core

import "time"

// PodSnapshot is what the source knows about a pod at one moment.
type PodSnapshot struct {
	Namespace string
	Name      string
	// Node is empty while no node has been chosen.
	Node string
	// Phase, Reason and Message describe the pod as a whole.
	Phase   string
	Reason  string
	Message string
	// Unschedulable is the scheduler's explanation, if no node could take the pod.
	Unschedulable string
	Containers    []ContainerSnapshot
	Events        []Event
}

// ContainerSnapshot is one container of a pod.
type ContainerSnapshot struct {
	Name     string
	Init     bool
	Image    string
	Ready    bool
	Restarts int
	State    ContainerState
	// Last is the run before the current one, if there was one.
	Last *ContainerState
}

// Kinds of container states.
const (
	StateRunning    = "running"
	StateWaiting    = "waiting"
	StateTerminated = "terminated"
)

// ContainerState is a run of a container, or the wait for one.
type ContainerState struct {
	Kind    string `json:"kind"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	// ExitCode has a meaning only for a terminated state.
	ExitCode   int       `json:"exitCode"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
}

// Event is something the cluster reported about an object.
type Event struct {
	// Type is Normal or Warning.
	Type    string `json:"type"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	// Object is the kind and name, such as Pod/api-1.
	Object string `json:"object"`
	// Container is set if the event concerns only one container.
	Container string    `json:"container,omitempty"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"firstSeen,omitzero"`
	LastSeen  time.Time `json:"lastSeen,omitzero"`
}
