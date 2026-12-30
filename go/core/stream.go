package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	batchLines = 500
	batchBytes = 256 << 10
	// redactMargin is read past the length limit before a line is cut, so that a
	// secret lying across the limit is still recognized.
	redactMargin = 1 << 10
)

var errClosed = errors.New("stream closed by reader")

// Stream is one open log. One goroutine may call Next, and any may call Close.
type Stream struct {
	engine    *Engine
	principal Principal
	resource  Resource
	opened    time.Time

	ctx    context.Context
	cancel context.CancelCauseFunc
	queue  *queue
	work   sync.WaitGroup

	// sourceErr is written before the queue finishes and read after.
	sourceErr error
}

// Open checks access, writes the audit record, and only then contacts the
// source. The stream ends when ctx does, when access ends, or on Close.
func (e *Engine) Open(ctx context.Context, principal Principal, target Target, options StreamOptions) (*Stream, error) {
	if err := target.Validate(); err != nil {
		return nil, err
	}
	if options.Tail > MaxTail {
		return nil, invalid("too many lines requested")
	}
	if options.Previous {
		options.Follow = false
	}
	details := map[string]string{"tail": strconv.Itoa(options.Tail)}
	if options.Previous {
		details["previous"] = "true"
	}
	if !options.Since.IsZero() {
		details["since"] = options.Since.UTC().Format(time.RFC3339Nano)
	}
	decision, err := e.access(ctx, principal, target.resource(), "logs.open", details)
	if err != nil {
		return nil, err
	}

	streamCtx, cancel := context.WithCancelCause(ctx)
	s := &Stream{
		engine:    e,
		principal: principal,
		resource:  target.resource(),
		opened:    time.Now(),
		ctx:       streamCtx,
		cancel:    cancel,
		queue:     newQueue(e.config.BufferLines, e.config.BufferBytes),
	}
	// Access can end while the source is still answering, so watch from here on.
	s.work.Go(func() { s.watch(decision) })
	body, err := e.config.Source.Stream(streamCtx, target, options)
	if err != nil {
		ended := s.endCause()
		s.Close()
		if ended != nil {
			return nil, ErrForbidden
		}
		return nil, sourceError("open log", err)
	}
	s.work.Go(func() { s.read(body, options.Follow) })
	return s, nil
}

// Next waits for lines. It returns an *EndError once the stream has stopped, or
// the error of ctx.
func (s *Stream) Next(ctx context.Context) (Batch, error) {
	for {
		// Checked first, so lines still in the queue are not sent after access ends.
		if err := s.endCause(); err != nil {
			return Batch{}, err
		}
		batch, done := s.queue.take(batchLines, batchBytes)
		if len(batch.Lines) > 0 || batch.Skipped > 0 {
			return batch, nil
		}
		if done {
			if s.sourceErr != nil {
				return Batch{}, &EndError{Reason: EndSourceError, Err: s.sourceErr}
			}
			return Batch{}, &EndError{Reason: EndCompleted}
		}
		select {
		case <-s.queue.ready:
		case <-s.ctx.Done():
		case <-ctx.Done():
			return Batch{}, ctx.Err()
		}
	}
}

// Close stops the request to the source and waits until everything the stream
// started has finished. It is safe to call more than once.
func (s *Stream) Close() {
	s.cancel(errClosed)
	s.work.Wait()
}

// endCause returns why the stream was stopped from outside, or nil.
func (s *Stream) endCause() error {
	if s.ctx.Err() == nil {
		return nil
	}
	return context.Cause(s.ctx)
}

// watch ends the stream when the grant expires or is no longer confirmed.
func (s *Stream) watch(decision Decision) {
	recheck := time.NewTicker(s.engine.config.RecheckInterval)
	defer recheck.Stop()
	for {
		var expiry <-chan time.Time
		var timer *time.Timer
		if !decision.ExpiresAt.IsZero() {
			timer = time.NewTimer(time.Until(decision.ExpiresAt))
			expiry = timer.C
		}
		select {
		case <-s.ctx.Done():
		case <-expiry:
			s.cancel(&EndError{Reason: EndGrantExpired})
		case <-recheck.C:
			next, err := s.engine.authorize(s.ctx, s.principal, ActionReadLogs, s.resource)
			switch {
			case err == nil:
				decision = next
			case expired(decision, time.Now()):
				s.cancel(&EndError{Reason: EndGrantExpired})
			case errors.Is(err, ErrForbidden):
				s.cancel(&EndError{Reason: EndGrantRevoked})
			default:
				s.cancel(&EndError{Reason: EndAccessCheckFailed, Err: err})
			}
		}
		if timer != nil {
			timer.Stop()
		}
		if s.ctx.Err() != nil {
			return
		}
	}
}

// read moves lines from the source to the queue.
//
// Lines from before the stream opened wait for a slow reader, because there is a
// limited number of them and losing history would be surprising. Newer lines
// never wait: a reader that falls behind loses the oldest ones instead.
func (s *Stream) read(body io.ReadCloser, follow bool) {
	defer s.queue.finish()
	// Reads may not notice that the context ended. Closing the body stops them.
	stop := context.AfterFunc(s.ctx, func() { body.Close() })
	defer func() {
		stop()
		body.Close()
	}()

	reader := bufio.NewReaderSize(body, 32<<10)
	for {
		raw, cut, err := readLine(reader, s.engine.config.MaxLineBytes+redactMargin)
		if len(raw) > 0 || err == nil {
			line, at := s.engine.parseLine(raw, cut)
			if follow && (at.IsZero() || at.After(s.opened)) {
				s.queue.pushDrop(line)
			} else if !s.queue.pushWait(s.ctx, line) {
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) && s.ctx.Err() == nil {
				s.sourceErr = err
			}
			return
		}
	}
}

// parseLine splits off the timestamp, masks secrets and applies the length limit.
func (e *Engine) parseLine(raw []byte, cut bool) (Line, time.Time) {
	var line Line
	var at time.Time
	if prefix, rest, found := bytes.Cut(raw, []byte(" ")); found || len(raw) <= len(time.RFC3339Nano) {
		if parsed, err := time.Parse(time.RFC3339Nano, string(prefix)); err == nil {
			at = parsed.UTC()
			line.Timestamp = at.Format(time.RFC3339Nano)
			raw = rest
		}
	}
	text := e.config.Redactor.Redact(bytes.TrimSuffix(raw, []byte("\r")))
	if limit := e.config.MaxLineBytes; len(text) > limit {
		text, cut = text[:limit], true
	}
	line.Text = strings.ToValidUTF8(string(text), "\uFFFD")
	line.Truncated = cut
	return line, at
}

// readLine reads one line without its line break. It keeps the first limit bytes
// and discards the rest, so a huge line cannot use up the memory.
func readLine(reader *bufio.Reader, limit int) (line []byte, cut bool, err error) {
	for {
		part, err := reader.ReadSlice('\n')
		if err == nil {
			part = part[:len(part)-1]
		}
		if room := limit - len(line); len(part) > room {
			part, cut = part[:room], true
		}
		line = append(line, part...)
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, cut, err
		}
	}
}
