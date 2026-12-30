package core

import (
	"bufio"
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
)

const (
	storyLines  = 200
	readTimeout = 20 * time.Second
)

// Story tells why a container stopped, or why it does not start.
type Story struct {
	Target
	Node     string         `json:"node,omitempty"`
	Restarts int            `json:"restarts"`
	State    ContainerState `json:"state"`
	Cause    Cause          `json:"cause"`
	Log      LogExcerpt     `json:"log"`
	Events   []Event        `json:"events"`
	// EventsNote explains an empty list.
	EventsNote string `json:"eventsNote,omitempty"`
}

// LogExcerpt is a finished piece of a log.
type LogExcerpt struct {
	// Run is previous or current, or empty if there is no log.
	Run   string        `json:"run,omitempty"`
	Lines []ExcerptLine `json:"lines"`
	// Note explains a missing or shortened log.
	Note string `json:"note,omitempty"`
}

// ExcerptLine has the same form as a line of the stream protocol.
type ExcerptLine struct {
	TS        string `json:"ts"`
	Text      string `json:"text"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Story explains the last crash in a pod. Without a container, it picks the one
// that has a problem.
func (e *Engine) Story(ctx context.Context, principal Principal, target Target) (Story, error) {
	if err := target.Validate(); err != nil {
		return Story{}, err
	}
	if _, err := e.access(ctx, principal, target.resource(), "story.open", nil); err != nil {
		return Story{}, err
	}
	return e.story(ctx, target, crashCause)
}

// story needs a caller that has checked access.
func (e *Engine) story(ctx context.Context, target Target, explain func(PodSnapshot, ContainerSnapshot) Cause) (Story, error) {
	pod, c, err := e.inspect(ctx, target)
	if err != nil {
		return Story{}, err
	}
	target.Container = c.Name
	story := Story{
		Target: target, Node: pod.Node, Restarts: c.Restarts, State: c.State,
		Cause: explain(pod, c), Log: e.lastLines(ctx, target, c), Events: newestFirst(pod.Events),
	}
	if len(story.Events) == 0 {
		story.EventsNote = "Kubernetes has no events for this pod any more. It often keeps them for about an hour."
	}
	return story, nil
}

// inspect loads a pod and finds the container in question. Secrets in messages are
// masked here, so everything that is built from the result is masked, too.
func (e *Engine) inspect(ctx context.Context, target Target) (PodSnapshot, ContainerSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	pod, err := e.config.Source.Inspect(ctx, target.Namespace, target.Pod)
	if err != nil {
		return PodSnapshot{}, ContainerSnapshot{}, sourceError("inspect pod", err)
	}
	pod.Message = e.redact(pod.Message)
	pod.Unschedulable = e.redact(pod.Unschedulable)
	e.redactEvents(pod.Events)
	for i := range pod.Containers {
		c := &pod.Containers[i]
		c.State.Message = e.redact(c.State.Message)
		if c.Last != nil {
			c.Last.Message = e.redact(c.Last.Message)
		}
	}
	if target.Container == "" {
		if picked := pickContainer(pod); picked != nil {
			return pod, *picked, nil
		}
	}
	for _, c := range pod.Containers {
		if c.Name == target.Container {
			return pod, c, nil
		}
	}
	return PodSnapshot{}, ContainerSnapshot{}, ErrNotFound
}

// lastLines reads the end of the log of the run that ended last.
func (e *Engine) lastLines(ctx context.Context, target Target, c ContainerSnapshot) LogExcerpt {
	options := StreamOptions{Tail: storyLines}
	switch {
	case c.State.Kind == StateRunning && c.Last == nil:
		return LogExcerpt{Lines: []ExcerptLine{}, Note: "The container is running. Open its live log to read along."}
	case lastRun(c) == nil:
		return LogExcerpt{Lines: []ExcerptLine{}, Note: "This container never started, so it has no log. The events say more."}
	case c.State.Kind != StateTerminated:
		options.Previous = true
	}
	excerpt, err := e.excerpt(ctx, target, options, storyLines, nil)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			e.config.Logger.Warn("could not read the log for a story", "target", target, "error", err)
		}
		return LogExcerpt{Lines: []ExcerptLine{}, Note: "Kubernetes has no log of this run any more."}
	}
	return excerpt
}

// excerpt reads a log that ends, and keeps the last lines that match.
func (e *Engine) excerpt(ctx context.Context, target Target, options StreamOptions, limit int, match func(string) bool) (LogExcerpt, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	options.Follow = false
	body, err := e.config.Source.Stream(ctx, target, options)
	if err != nil {
		return LogExcerpt{}, sourceError("read log", err)
	}
	defer body.Close()

	result := LogExcerpt{Run: "current", Lines: []ExcerptLine{}}
	if options.Previous {
		result.Run = "previous"
	}
	reader := bufio.NewReaderSize(body, 32<<10)
	dropped := false
	for {
		raw, cut, err := readLine(reader, e.config.MaxLineBytes+redactMargin)
		if len(raw) > 0 || err == nil {
			line, _ := e.parseLine(raw, cut)
			if match == nil || match(line.Text) {
				result.Lines = append(result.Lines, ExcerptLine{line.Timestamp, line.Text, line.Truncated})
				if len(result.Lines) >= 2*limit {
					result.Lines = slices.Clone(result.Lines[len(result.Lines)-limit:])
					dropped = true
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return LogExcerpt{}, unavailable("read log", err)
		}
	}
	if len(result.Lines) > limit {
		result.Lines = result.Lines[len(result.Lines)-limit:]
		dropped = true
	}
	if dropped {
		result.Note = "Only the newest lines are shown."
	}
	return result, nil
}

func (e *Engine) redact(text string) string {
	return strings.ToValidUTF8(string(e.config.Redactor.Redact([]byte(text))), "\uFFFD")
}

func (e *Engine) redactEvents(events []Event) {
	for i := range events {
		events[i].Message = e.redact(events[i].Message)
	}
}

func newestFirst(events []Event) []Event {
	sorted := slices.Clone(events)
	if sorted == nil {
		sorted = []Event{}
	}
	slices.SortStableFunc(sorted, func(a, b Event) int { return b.LastSeen.Compare(a.LastSeen) })
	return sorted
}
