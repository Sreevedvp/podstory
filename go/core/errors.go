package core

import (
	"errors"
	"fmt"
)

var (
	// ErrForbidden means that no grant allows the action.
	ErrForbidden = errors.New("access denied")
	// ErrNotFound means that the pod or container does not exist.
	ErrNotFound = errors.New("not found")
	// ErrUnavailable means that something PodStory depends on failed. Access is
	// refused in that case, because it could not be confirmed.
	ErrUnavailable = errors.New("temporarily unavailable")
	// ErrInvalid means that the request itself is wrong.
	ErrInvalid = errors.New("invalid request")
)

func invalid(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalid, message)
}

func unavailable(what string, err error) error {
	return fmt.Errorf("%w: %s: %w", ErrUnavailable, what, err)
}

// EndReason says why an open stream stopped. The values are part of protocol v1.
type EndReason string

const (
	EndCompleted         EndReason = "completed"
	EndGrantExpired      EndReason = "grant_expired"
	EndGrantRevoked      EndReason = "grant_revoked"
	EndSessionEnded      EndReason = "session_ended"
	EndAccessCheckFailed EndReason = "access_check_failed"
	EndSourceError       EndReason = "source_error"
)

// EndError is returned by Stream.Next once the stream has stopped.
type EndError struct {
	Reason EndReason
	// Err is the cause, if there is one. Log it, but do not show it to users.
	Err error
}

func (e *EndError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("stream ended: %s: %v", e.Reason, e.Err)
	}
	return "stream ended: " + string(e.Reason)
}

func (e *EndError) Unwrap() error { return e.Err }
