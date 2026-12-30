// Package coretest has in-memory versions of the core interfaces, for tests of
// the engine and of services that embed it.
package coretest

import (
	"context"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/sreevedvp/podstory/go/core"
)

// Authorizer answers from a map that tests can change at any time. It is empty
// at first, so it refuses everything.
type Authorizer struct {
	mu     sync.Mutex
	grants map[key]core.Decision
	err    error
	calls  int
}

type key struct {
	principal string
	action    core.Action
	namespace string
}

// Set changes one answer. The zero Decision refuses.
func (a *Authorizer) Set(principal string, action core.Action, namespace string, decision core.Decision) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.grants == nil {
		a.grants = map[key]core.Decision{}
	}
	a.grants[key{principal, action, namespace}] = decision
}

// Fail makes every check return err until it is called with nil.
func (a *Authorizer) Fail(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

// Calls is how often access was checked.
func (a *Authorizer) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

func (a *Authorizer) Authorize(_ context.Context, p core.Principal, action core.Action, r core.Resource) (core.Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.calls++
	return a.grants[key{p.ID, action, r.Namespace}], a.err
}

// Audit keeps events in memory.
type Audit struct {
	mu     sync.Mutex
	events []core.AuditEvent
	err    error
}

// Fail makes every write return err until it is called with nil.
func (a *Audit) Fail(err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.err = err
}

func (a *Audit) Events() []core.AuditEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.events)
}

func (a *Audit) Record(_ context.Context, event core.AuditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.err != nil {
		return a.err
	}
	a.events = append(a.events, event)
	return nil
}

// Source serves logs that a test writes while they are being read.
type Source struct {
	// List is the answer of Targets.
	List []core.TargetStatus
	// Pods are the answers of Inspect, by pod name.
	Pods map[string]core.PodSnapshot
	// EventList is the answer of Events.
	EventList []core.Event
	// Text, if set, is the whole log of every stream that does not follow.
	Text string
	// Err, if set, is returned by every method.
	Err error

	mu   sync.Mutex
	open []*Log
}

// Log is one opened stream, seen from the container's side.
type Log struct {
	Target  core.Target
	Options core.StreamOptions
	// Closed is closed when the engine stops reading.
	Closed <-chan struct{}

	writer *io.PipeWriter
}

// Write sends text to the engine. It blocks until the engine has read it.
func (l *Log) Write(text string) error {
	_, err := io.WriteString(l.writer, text)
	return err
}

// End finishes the log. A nil error means that the container stopped normally.
func (l *Log) End(err error) { l.writer.CloseWithError(err) }

// Logs returns every stream opened so far.
func (s *Source) Logs() []*Log {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.open)
}

func (s *Source) Targets(context.Context, string) ([]core.TargetStatus, error) {
	return s.List, s.Err
}

func (s *Source) Inspect(_ context.Context, _, pod string) (core.PodSnapshot, error) {
	if s.Err != nil {
		return core.PodSnapshot{}, s.Err
	}
	snapshot, found := s.Pods[pod]
	if !found {
		return core.PodSnapshot{}, core.ErrNotFound
	}
	return snapshot, nil
}

func (s *Source) Events(context.Context, string) ([]core.Event, error) {
	return s.EventList, s.Err
}

func (s *Source) Stream(_ context.Context, target core.Target, options core.StreamOptions) (io.ReadCloser, error) {
	if s.Err != nil {
		return nil, s.Err
	}
	reader, writer := io.Pipe()
	closed := make(chan struct{})
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = append(s.open, &Log{Target: target, Options: options, Closed: closed, writer: writer})
	if s.Text != "" && !options.Follow {
		return io.NopCloser(strings.NewReader(s.Text)), nil
	}
	return &body{PipeReader: reader, closed: closed}, nil
}

type body struct {
	*io.PipeReader
	once   sync.Once
	closed chan struct{}
}

func (b *body) Close() error {
	b.once.Do(func() { close(b.closed) })
	return b.PipeReader.Close()
}
