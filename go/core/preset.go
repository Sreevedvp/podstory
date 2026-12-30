package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// PresetAction is what the engine does for a preset.
type PresetAction string

const (
	// PresetStory explains the last crash of a container.
	PresetStory PresetAction = "story"
	// PresetStart explains what keeps a container from starting.
	PresetStart PresetAction = "start"
	// PresetLogs returns a piece of a log.
	PresetLogs PresetAction = "logs"
	// PresetPods lists the containers of a namespace that need attention.
	PresetPods PresetAction = "pods"
	// PresetEvents lists the warnings of a namespace.
	PresetEvents PresetAction = "events"
)

// NeedsPod reports whether the action is about one pod.
func (a PresetAction) NeedsPod() bool {
	return a == PresetStory || a == PresetStart || a == PresetLogs
}

// Preset is a question that people ask often, with everything needed to answer it.
type Preset struct {
	ID          string
	Name        string
	Description string
	Action      PresetAction
	Options     PresetOptions
}

// PresetOptions apply to PresetLogs.
type PresetOptions struct {
	// Tail is the largest number of lines to return.
	Tail int
	// Previous reads the run before the current one.
	Previous bool
	// Since is how far back to look. Zero means no limit.
	Since time.Duration
	// ErrorsOnly keeps only lines that look like errors.
	ErrorsOnly bool
}

// DefaultPresets returns the built-in presets.
func DefaultPresets() []Preset {
	return []Preset{
		{ID: "why-did-it-crash", Name: "Why did it crash?", Action: PresetStory,
			Description: "Cause, evidence, exit code, events and previous logs"},
		{ID: "logs-before-the-crash", Name: "Logs before the crash", Action: PresetLogs,
			Description: "The last 200 lines of the previous container", Options: PresetOptions{Tail: 200, Previous: true}},
		{ID: "unhealthy-pods", Name: "Unhealthy pods", Action: PresetPods,
			Description: "Pods that are failing, waiting or restarting"},
		{ID: "recent-errors", Name: "Recent errors", Action: PresetLogs,
			Description: "Error lines from the last 15 minutes", Options: PresetOptions{Tail: 500, Since: 15 * time.Minute, ErrorsOnly: true}},
		{ID: "why-wont-it-start", Name: "Why won’t it start?", Action: PresetStart,
			Description: "Image, configuration and scheduling problems"},
		{ID: "namespace-events", Name: "Namespace events", Action: PresetEvents,
			Description: "Recent warnings, newest first"},
	}
}

var presetID = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)

func checkPresets(presets []Preset) error {
	seen := map[string]bool{}
	for _, p := range presets {
		switch {
		case !presetID.MatchString(p.ID) || p.Name == "":
			return fmt.Errorf("podstory: preset %q needs a name and an ID of lower-case letters, digits and hyphens", p.ID)
		case seen[p.ID]:
			return fmt.Errorf("podstory: there are two presets with the ID %q", p.ID)
		case p.Action == PresetLogs && (p.Options.Tail < 1 || p.Options.Tail > MaxTail || p.Options.Since < 0):
			return fmt.Errorf("podstory: preset %q needs a tail from 1 to %d", p.ID, MaxTail)
		case !p.Action.NeedsPod() && p.Action != PresetPods && p.Action != PresetEvents:
			return fmt.Errorf("podstory: preset %q has the unknown action %q", p.ID, p.Action)
		}
		seen[p.ID] = true
	}
	return nil
}

// Presets lists what RunPreset accepts.
func (e *Engine) Presets() []Preset { return slices.Clone(e.config.Presets) }

// PresetResult holds the answer in the field that fits the action.
type PresetResult struct {
	Story  *Story         `json:"story,omitempty"`
	Log    *LogExcerpt    `json:"log,omitempty"`
	Pods   []TargetStatus `json:"pods,omitzero"`
	Events []Event        `json:"events,omitzero"`
}

// RunPreset answers one preset. The pod is needed for some actions and ignored for
// the others. The container may be empty. Access and audit work as for a stream.
func (e *Engine) RunPreset(ctx context.Context, principal Principal, id string, target Target) (PresetResult, error) {
	index := slices.IndexFunc(e.config.Presets, func(p Preset) bool { return p.ID == id })
	if index < 0 {
		return PresetResult{}, invalid("there is no such preset")
	}
	preset := e.config.Presets[index]
	if preset.Action.NeedsPod() {
		if err := target.Validate(); err != nil {
			return PresetResult{}, err
		}
	} else {
		target = Target{Namespace: target.Namespace}
		if !ValidNamespace(target.Namespace) {
			return PresetResult{}, invalid("the namespace name is not valid")
		}
	}
	if _, err := e.access(ctx, principal, target.resource(), "preset.run", map[string]string{"preset": preset.ID}); err != nil {
		return PresetResult{}, err
	}

	switch preset.Action {
	case PresetStory, PresetStart:
		explain := crashCause
		if preset.Action == PresetStart {
			explain = startOrFine
		}
		story, err := e.story(ctx, target, explain)
		if err != nil {
			return PresetResult{}, err
		}
		return PresetResult{Story: &story}, nil
	case PresetLogs:
		log, err := e.presetLog(ctx, target, preset.Options)
		if err != nil {
			return PresetResult{}, err
		}
		return PresetResult{Log: &log}, nil
	case PresetPods:
		targets, err := e.config.Source.Targets(ctx, target.Namespace)
		if err != nil {
			return PresetResult{}, sourceError("list pods", err)
		}
		return PresetResult{Pods: needAttention(targets, time.Now())}, nil
	default:
		events, err := e.config.Source.Events(ctx, target.Namespace)
		if err != nil {
			return PresetResult{}, sourceError("list events", err)
		}
		warnings := slices.DeleteFunc(slices.Clone(events), func(event Event) bool { return event.Type != "Warning" })
		e.redactEvents(warnings)
		warnings = newestFirst(warnings)
		return PresetResult{Events: warnings[:min(len(warnings), 200)]}, nil
	}
}

func startOrFine(pod PodSnapshot, c ContainerSnapshot) Cause {
	if cause := startCause(pod, c); cause != nil {
		return *cause
	}
	return Cause{
		Rule: RuleHealthy, Certainty: CertaintyNone,
		Title:    "Nothing keeps this container from starting",
		Detail:   "Kubernetes found a node and the image, and the configuration is complete.",
		Evidence: evidence("State", describeState(c.State)),
	}
}

func (e *Engine) presetLog(ctx context.Context, target Target, options PresetOptions) (LogExcerpt, error) {
	if target.Container == "" {
		_, c, err := e.inspect(ctx, target)
		if err != nil {
			return LogExcerpt{}, err
		}
		target.Container = c.Name
	}
	query := StreamOptions{Tail: options.Tail, Previous: options.Previous}
	var match func(string) bool
	if options.ErrorsOnly {
		// All lines have to be read to find the errors among them.
		query.Tail = -1
		match = looksLikeError
	}
	if options.Since > 0 {
		query.Since = time.Now().Add(-options.Since)
	}
	log, err := e.excerpt(ctx, target, query, options.Tail, match)
	switch {
	case errors.Is(err, ErrNotFound) && options.Previous:
		return LogExcerpt{Lines: []ExcerptLine{}, Note: "There is no previous run. Kubernetes keeps only the one before the current container, and nothing once the pod is deleted."}, nil
	case errors.Is(err, ErrNotFound):
		return LogExcerpt{Lines: []ExcerptLine{}, Note: "This container has no log yet."}, nil
	case err != nil:
		return LogExcerpt{}, err
	case len(log.Lines) == 0 && options.ErrorsOnly:
		log.Note = "No line looks like an error."
	}
	return log, nil
}

var (
	colorCodes = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	errorLine  = regexp.MustCompile(`\b(?:ERROR|FATAL|PANIC|CRITICAL|SEVERE)\b|(?i:"?\b(?:level|lvl|severity)"?\s*[=:]\s*"?(?:error|err|fatal|panic|critical)\b)|"level"\s*:\s*[56]0\b|^[EF]\d{4} \d{2}:|\w(?:Exception|Error)\b(?::|$| at)|^panic: |\[(?:error|fatal|crit)\]`)
)

func looksLikeError(line string) bool {
	return errorLine.MatchString(colorCodes.ReplaceAllString(line, ""))
}

// needAttention keeps containers that fail, wait or restarted within the last hour.
func needAttention(targets []TargetStatus, now time.Time) []TargetStatus {
	list := []TargetStatus{}
	for _, t := range targets {
		finished := t.State == StateTerminated && strings.EqualFold(t.Reason, "Completed")
		healthy := t.State == StateRunning && t.Ready
		restarted := t.Restarts > 0 && now.Sub(t.LastExit) < time.Hour
		if !finished && !healthy || restarted {
			list = append(list, t)
		}
	}
	return list
}
