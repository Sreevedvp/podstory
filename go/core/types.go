package core

import (
	"context"
	"io"
	"regexp"
	"time"
)

// Principal is a person who has logged in.
type Principal struct {
	// ID is stable and unique within this installation.
	ID    string
	Email string
	Admin bool
}

// Action is something a principal may be allowed to do.
type Action string

const (
	// ActionReadLogs covers logs, pod lists, presets and crash stories.
	ActionReadLogs Action = "logs.read"
	// ActionGrantViewer covers giving and removing viewer access.
	ActionGrantViewer Action = "grants.viewer"
	// ActionGrantOwner covers making someone an owner, and undoing it.
	ActionGrantOwner Action = "grants.owner"
	// ActionReadAudit covers the audit list of a namespace.
	ActionReadAudit Action = "audit.read"
)

// Resource is what an action applies to. Access is decided per namespace; the
// other fields let a custom Authorizer be stricter.
type Resource struct {
	Namespace string
	Pod       string
	Container string
}

// Decision is the answer of an Authorizer. The zero value refuses.
type Decision struct {
	Allowed bool
	// ExpiresAt is when the access ends. Zero means that it does not.
	ExpiresAt time.Time
}

// NamespaceAccess is a namespace that a principal may read.
type NamespaceAccess struct {
	Name string `json:"name"`
	// ExpiresAt is when the access ends. Zero means that it does not.
	ExpiresAt time.Time `json:"expiresAt,omitzero"`
}

// Target names one container. Container may be empty if the pod has only one.
type Target struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container,omitempty"`
}

// TargetStatus is a container that can be read, and how it is doing.
type TargetStatus struct {
	Target
	Node string `json:"node,omitempty"`
	Init bool   `json:"init,omitempty"`
	// State is running, waiting or terminated.
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	Ready    bool   `json:"ready"`
	Restarts int    `json:"restarts"`
	// LastExit is when the previous run ended.
	LastExit time.Time `json:"lastExit,omitzero"`
}

// StreamOptions selects which lines to read.
type StreamOptions struct {
	// Tail is how many existing lines to send first. Negative means all.
	Tail int
	// Since skips lines before this time. Sources may round it down to a second.
	Since time.Time
	// Previous reads the last finished run of the container.
	Previous bool
	// Follow waits for new lines. It has no effect on a previous run.
	Follow bool
}

// AuditEvent records what someone did or tried to do.
type AuditEvent struct {
	Principal Principal
	Action    string
	Resource  Resource
	At        time.Time
	Details   map[string]string
}

// LogSource finds containers, reads their logs and knows how they are doing.
type LogSource interface {
	Targets(ctx context.Context, namespace string) ([]TargetStatus, error)
	// Inspect returns everything known about one pod, with its events.
	Inspect(ctx context.Context, namespace, pod string) (PodSnapshot, error)
	// Events returns the events of a namespace in any order.
	Events(ctx context.Context, namespace string) ([]Event, error)
	// Stream returns log lines separated by "\n". A line may start with an
	// RFC 3339 timestamp and one space. Cancelling ctx must stop the request.
	// It returns ErrNotFound if the container does not exist.
	Stream(ctx context.Context, target Target, options StreamOptions) (io.ReadCloser, error)
}

// Authorizer decides what a principal may do. An error counts as a refusal.
type Authorizer interface {
	Authorize(ctx context.Context, principal Principal, action Action, resource Resource) (Decision, error)
}

// AuditSink stores audit events. If it returns an error, the audited action
// does not happen.
type AuditSink interface {
	Record(ctx context.Context, event AuditEvent) error
}

// Redactor masks secrets in one line. It may be called from many goroutines and
// may change the slice it is given.
type Redactor interface {
	Redact(line []byte) []byte
}

var (
	labelPattern     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	subdomainPattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

// ValidNamespace reports whether name could be a Kubernetes namespace.
func ValidNamespace(name string) bool {
	return len(name) <= 63 && labelPattern.MatchString(name)
}

// Validate checks the names, so that a crafted one can never reach a source.
func (t Target) Validate() error {
	switch {
	case !ValidNamespace(t.Namespace):
		return invalid("the namespace name is not valid")
	case len(t.Pod) > 253 || !subdomainPattern.MatchString(t.Pod):
		return invalid("the pod name is not valid")
	case t.Container != "" && (len(t.Container) > 63 || !labelPattern.MatchString(t.Container)):
		return invalid("the container name is not valid")
	}
	return nil
}

func (t Target) resource() Resource {
	return Resource{Namespace: t.Namespace, Pod: t.Pod, Container: t.Container}
}
