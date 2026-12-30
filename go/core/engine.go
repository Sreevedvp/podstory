package core

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
)

const (
	// MaxRecheckInterval is the longest that a revoked grant can keep a stream
	// open, not counting the time of the check itself.
	MaxRecheckInterval = 30 * time.Second
	// MaxTail is the largest number of existing lines one stream may ask for.
	MaxTail = 10_000

	defaultRecheckInterval = 15 * time.Second
	defaultCheckTimeout    = 5 * time.Second
	defaultBufferLines     = 5_000
	defaultBufferBytes     = 4 << 20
	defaultMaxLineBytes    = 64 << 10
)

// Config holds the parts of an engine. Zero limits mean the defaults.
type Config struct {
	Source     LogSource
	Authorizer Authorizer
	Audit      AuditSink
	// Redactor masks secrets. Nil means DefaultRedactor. NoRedaction turns it off.
	Redactor Redactor
	Logger   *slog.Logger
	// Namespaces, if set, are the only ones this engine serves. A grant for any
	// other namespace has no effect.
	Namespaces []string
	// Presets are added to DefaultPresets.
	Presets []Preset

	// RecheckInterval is how often open streams confirm that access still holds.
	RecheckInterval time.Duration
	// CheckTimeout limits one access check or audit write.
	CheckTimeout time.Duration
	// BufferLines and BufferBytes limit what one stream holds in memory.
	BufferLines int
	BufferBytes int
	// MaxLineBytes is where longer lines are cut.
	MaxLineBytes int
}

// Engine checks access, records it, and streams logs. It is safe for
// concurrent use.
type Engine struct {
	config Config
}

// New builds an engine. It fails if the source, authorizer or audit sink is
// missing: there is no mode that skips them.
func New(config Config) (*Engine, error) {
	switch {
	case config.Source == nil:
		return nil, errors.New("podstory: a log source is required")
	case config.Authorizer == nil:
		return nil, errors.New("podstory: an authorizer is required")
	case config.Audit == nil:
		return nil, errors.New("podstory: an audit sink is required")
	case config.RecheckInterval < 0 || config.RecheckInterval > MaxRecheckInterval:
		return nil, errors.New("podstory: the recheck interval must be 30 seconds or less")
	case config.CheckTimeout < 0 || config.BufferLines < 0 || config.BufferBytes < 0 || config.MaxLineBytes < 0:
		return nil, errors.New("podstory: limits must not be negative")
	}
	if config.Redactor == nil {
		config.Redactor = DefaultRedactor()
	}
	if config.Logger == nil {
		config.Logger = slog.New(slog.DiscardHandler)
	}
	config.Presets = append(DefaultPresets(), config.Presets...)
	if err := checkPresets(config.Presets); err != nil {
		return nil, err
	}
	setDefault(&config.RecheckInterval, defaultRecheckInterval)
	setDefault(&config.CheckTimeout, defaultCheckTimeout)
	setDefault(&config.BufferLines, defaultBufferLines)
	setDefault(&config.BufferBytes, defaultBufferBytes)
	setDefault(&config.MaxLineBytes, defaultMaxLineBytes)
	return &Engine{config: config}, nil
}

func setDefault[T comparable](value *T, fallback T) {
	var zero T
	if *value == zero {
		*value = fallback
	}
}

// Targets lists the containers of a namespace.
func (e *Engine) Targets(ctx context.Context, principal Principal, namespace string) ([]TargetStatus, error) {
	if !ValidNamespace(namespace) {
		return nil, invalid("the namespace name is not valid")
	}
	if _, err := e.authorize(ctx, principal, ActionReadLogs, Resource{Namespace: namespace}); err != nil {
		return nil, err
	}
	targets, err := e.config.Source.Targets(ctx, namespace)
	if err != nil {
		return nil, sourceError("list pods", err)
	}
	return targets, nil
}

// Namespaces lists the configured namespaces that the principal may read.
func (e *Engine) Namespaces(ctx context.Context, principal Principal) ([]NamespaceAccess, error) {
	readable := []NamespaceAccess{}
	for _, namespace := range e.config.Namespaces {
		decision, err := e.authorize(ctx, principal, ActionReadLogs, Resource{Namespace: namespace})
		if errors.Is(err, ErrForbidden) {
			continue
		}
		if err != nil {
			return nil, err
		}
		readable = append(readable, NamespaceAccess{Name: namespace, ExpiresAt: decision.ExpiresAt})
	}
	return readable, nil
}

// authorize returns a decision only if it allows the action right now.
func (e *Engine) authorize(ctx context.Context, principal Principal, action Action, resource Resource) (Decision, error) {
	if principal.ID == "" || len(e.config.Namespaces) > 0 && !slices.Contains(e.config.Namespaces, resource.Namespace) {
		return Decision{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, e.config.CheckTimeout)
	defer cancel()
	decision, err := e.config.Authorizer.Authorize(ctx, principal, action, resource)
	if err != nil {
		return Decision{}, unavailable("check access", err)
	}
	if !decision.Allowed || expired(decision, time.Now()) {
		return Decision{}, ErrForbidden
	}
	return decision, nil
}

func expired(decision Decision, now time.Time) bool {
	return !decision.ExpiresAt.IsZero() && !now.Before(decision.ExpiresAt)
}

// access checks an action on logs and records it. The action may go ahead only
// if both succeed.
func (e *Engine) access(ctx context.Context, principal Principal, resource Resource, action string, details map[string]string) (Decision, error) {
	decision, err := e.authorize(ctx, principal, ActionReadLogs, resource)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			// The answer is no either way, so a failed write changes nothing here.
			if auditErr := e.record(ctx, principal, resource, action+".denied", details); auditErr != nil {
				e.config.Logger.Error("could not record a refused request", "error", auditErr)
			}
		}
		return Decision{}, err
	}
	if err := e.record(ctx, principal, resource, action, details); err != nil {
		return Decision{}, unavailable("write audit record", err)
	}
	return decision, nil
}

func (e *Engine) record(ctx context.Context, principal Principal, resource Resource, action string, details map[string]string) error {
	ctx, cancel := context.WithTimeout(ctx, e.config.CheckTimeout)
	defer cancel()
	return e.config.Audit.Record(ctx, AuditEvent{
		Principal: principal,
		Action:    action,
		Resource:  resource,
		At:        time.Now().UTC(),
		Details:   details,
	})
}

func sourceError(what string, err error) error {
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalid) {
		return err
	}
	return unavailable(what, err)
}
