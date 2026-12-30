// Package protocol reads and writes the messages of stream protocol version 1.
// The contract is in /protocol/README.md.
package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sreevedvp/podstory/go/core"
)

// Version is the protocol version this package speaks.
const Version = 1

const (
	TypeSubscribe   = "subscribe"
	TypeUnsubscribe = "unsubscribe"
)

// Error codes that a server can send.
const (
	CodeBadRequest     = "bad_request"
	CodeForbidden      = "forbidden"
	CodeNotFound       = "not_found"
	CodeTooManyStreams = "too_many_streams"
	CodeUnavailable    = "unavailable"
)

// ClientMessage is any message from the browser. Fields other than Type and ID
// are set only for subscribe.
type ClientMessage struct {
	V        int         `json:"v"`
	Type     string      `json:"type"`
	ID       string      `json:"id"`
	Target   core.Target `json:"target,omitzero"`
	Tail     *int        `json:"tail,omitempty"`
	Since    time.Time   `json:"since,omitzero"`
	Previous bool        `json:"previous,omitempty"`
}

// DecodeClient reads and checks one message. If it fails, the returned message
// may still hold the ID, so that the error can name the stream.
func DecodeClient(data []byte) (ClientMessage, error) {
	var message ClientMessage
	if err := json.Unmarshal(data, &message); err != nil {
		return ClientMessage{ID: validID(message.ID)}, errors.New("the message could not be read")
	}
	failed := ClientMessage{ID: validID(message.ID)}
	switch {
	case message.V != Version:
		return failed, fmt.Errorf("protocol version %d is not supported", message.V)
	case failed.ID == "":
		return failed, errors.New("the message needs an id of 1 to 64 characters")
	}
	switch message.Type {
	case TypeUnsubscribe:
		return message, nil
	case TypeSubscribe:
		if err := message.Target.Validate(); err != nil {
			return failed, err
		}
		if message.Tail != nil && (*message.Tail < 0 || *message.Tail > core.MaxTail) {
			return failed, fmt.Errorf("tail must be from 0 to %d", core.MaxTail)
		}
		return message, nil
	default:
		return failed, errors.New("the message type is not known")
	}
}

func validID(id string) string {
	if len(id) > 64 {
		return ""
	}
	return id
}

// Line is a log line as it is sent.
type Line struct {
	TS        string `json:"ts"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// ServerMessage is any message to the browser. Use the functions below to make
// one, since each type has its own fields.
type ServerMessage struct {
	V       int            `json:"v"`
	Type    string         `json:"type"`
	ID      string         `json:"id"`
	Lines   []Line         `json:"lines,omitempty"`
	Skipped int            `json:"skipped,omitempty"`
	Reason  core.EndReason `json:"reason,omitempty"`
	Code    string         `json:"code,omitempty"`
	Message string         `json:"message,omitempty"`
}

func Lines(id string, lines []core.Line) ServerMessage {
	wire := make([]Line, len(lines))
	for i, line := range lines {
		wire[i] = Line{TS: line.Timestamp, Text: line.Text, Truncated: line.Truncated}
	}
	return ServerMessage{V: Version, Type: "lines", ID: id, Lines: wire}
}

func Gap(id string, skipped int) ServerMessage {
	return ServerMessage{V: Version, Type: "gap", ID: id, Skipped: skipped}
}

func End(id string, reason core.EndReason) ServerMessage {
	return ServerMessage{V: Version, Type: "end", ID: id, Reason: reason}
}

func Error(id, code, message string) ServerMessage {
	return ServerMessage{V: Version, Type: "error", ID: id, Code: code, Message: message}
}

// ErrorFor turns an engine error into a message that is safe to show. Details
// of the failure stay on the server.
func ErrorFor(id string, err error) ServerMessage {
	switch {
	case errors.Is(err, core.ErrForbidden):
		return Error(id, CodeForbidden, "You do not have access to this namespace.")
	case errors.Is(err, core.ErrNotFound):
		return Error(id, CodeNotFound, "This container or its log does not exist.")
	case errors.Is(err, core.ErrInvalid):
		return Error(id, CodeBadRequest, "The request is not valid.")
	default:
		return Error(id, CodeUnavailable, "The log could not be opened. Try again in a moment.")
	}
}
