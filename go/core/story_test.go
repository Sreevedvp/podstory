package core_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/coretest"
)

func crashed(name string) core.PodSnapshot {
	end := time.Now().Add(-time.Minute)
	return core.PodSnapshot{
		Namespace: "payments", Name: name, Node: "worker-1",
		Containers: []core.ContainerSnapshot{
			{Name: "proxy", State: core.ContainerState{Kind: core.StateRunning}},
			{Name: "api", Restarts: 2, State: core.ContainerState{Kind: core.StateWaiting, Reason: "CrashLoopBackOff"},
				Last: &core.ContainerState{Kind: core.StateTerminated, Reason: "Error", ExitCode: 1, Message: "password=hunter2", FinishedAt: end}},
		},
		Events: []core.Event{
			{Type: "Normal", Reason: "Pulled", LastSeen: end.Add(-time.Hour)},
			{Type: "Warning", Reason: "BackOff", Message: "token=abc", LastSeen: end},
		},
	}
}

func TestStory(t *testing.T) {
	w := newWorld(t, nil)
	w.source.Pods = map[string]core.PodSnapshot{"api-1": crashed("api-1")}
	w.source.Text = "2026-12-30T12:00:00Z connecting with password=hunter2\n2026-12-30T12:00:01Z ERROR refused\n"
	question := core.Target{Namespace: "payments", Pod: "api-1"}

	if _, err := w.Story(t.Context(), alice, question); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("without a grant: %v", err)
	}
	w.allow(time.Time{})
	story, err := w.Story(t.Context(), alice, question)
	if err != nil {
		t.Fatal(err)
	}
	if story.Container != "api" || story.Cause.Rule != core.RuleExitCode || story.Log.Run != "previous" || len(story.Log.Lines) != 2 {
		t.Errorf("got %+v", story)
	}
	if story.Events[0].Reason != "BackOff" {
		t.Error("events are not newest first")
	}
	if text := fmt.Sprintf("%+v", story); strings.Contains(text, "hunter2") || strings.Contains(text, "abc") {
		t.Errorf("a secret got through: %s", text)
	}
	if opened := w.source.Logs()[0]; !opened.Options.Previous || opened.Options.Follow || opened.Target.Container != "api" {
		t.Errorf("read %+v", opened)
	}
	if events := w.audit.Events(); events[len(events)-1].Action != "story.open" {
		t.Errorf("audit: %+v", events)
	}
	if _, err := w.Story(t.Context(), alice, core.Target{Namespace: "payments", Pod: "api-1", Container: "nope"}); !errors.Is(err, core.ErrNotFound) {
		t.Errorf("unknown container: %v", err)
	}
}

func TestStoryWithoutLogOrEvents(t *testing.T) {
	w := newWorld(t, nil)
	w.allow(time.Time{})
	w.source.Pods = map[string]core.PodSnapshot{"api-1": {Name: "api-1", Node: "x", Containers: []core.ContainerSnapshot{
		{Name: "api", State: core.ContainerState{Kind: core.StateWaiting, Reason: "ErrImagePull"}}}}}
	story, err := w.Story(t.Context(), alice, core.Target{Namespace: "payments", Pod: "api-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(story.Log.Note, "never started") || !strings.Contains(story.EventsNote, "about an hour") || len(w.source.Logs()) != 0 {
		t.Errorf("got %+v", story)
	}
}

func TestPresets(t *testing.T) {
	custom := core.Preset{ID: "last-ten", Name: "Last ten", Action: core.PresetLogs, Options: core.PresetOptions{Tail: 10}}
	w := newWorld(t, func(c *core.Config) { c.Presets = []core.Preset{custom} })
	w.allow(time.Time{})
	now := time.Now()
	w.source.Pods = map[string]core.PodSnapshot{"api-1": crashed("api-1")}
	w.source.List = []core.TargetStatus{
		{Target: core.Target{Pod: "fine"}, State: "running", Ready: true, Restarts: 1, LastExit: now.Add(-2 * time.Hour)},
		{Target: core.Target{Pod: "job"}, State: "terminated", Reason: "Completed"},
		{Target: core.Target{Pod: "restarted"}, State: "running", Ready: true, Restarts: 1, LastExit: now.Add(-time.Minute)},
		{Target: core.Target{Pod: "waiting"}, State: "waiting"},
	}
	w.source.EventList = crashed("x").Events
	w.source.Text = strings.Repeat("INFO fine\n", 700) + strings.Repeat("ERROR bad\n", 1200)

	run := func(id string) core.PresetResult {
		t.Helper()
		result, err := w.RunPreset(t.Context(), alice, id, target)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		last := w.audit.Events()[len(w.audit.Events())-1]
		if last.Action != "preset.run" || last.Details["preset"] != id {
			t.Errorf("%s: audited as %+v", id, last)
		}
		return result
	}
	if got := run("why-did-it-crash"); got.Story == nil || got.Story.Cause.Rule != core.RuleExitCode {
		t.Errorf("story: %+v", got)
	}
	if got := run("why-wont-it-start"); got.Story == nil || got.Story.Cause.Rule != core.RuleHealthy {
		t.Errorf("start: %+v", got)
	}
	if got := run("logs-before-the-crash"); got.Log.Run != "previous" || len(got.Log.Lines) != 200 {
		t.Errorf("previous log: %d lines", len(got.Log.Lines))
	}
	if got := run("recent-errors"); len(got.Log.Lines) != 500 || got.Log.Lines[0].Text != "ERROR bad" || got.Log.Note == "" {
		t.Errorf("errors: %d lines", len(got.Log.Lines))
	}
	if got := run("last-ten"); len(got.Log.Lines) != 10 {
		t.Errorf("custom: %d lines", len(got.Log.Lines))
	}
	if got := run("unhealthy-pods"); len(got.Pods) != 2 || got.Pods[0].Pod != "restarted" || got.Pods[1].Pod != "waiting" {
		t.Errorf("pods: %+v", got.Pods)
	}
	if got := run("namespace-events"); len(got.Events) != 1 || got.Events[0].Message != "token=[redacted]" {
		t.Errorf("events: %+v", got.Events)
	}

	if _, err := w.RunPreset(t.Context(), alice, "nope", target); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("unknown preset: %v", err)
	}
	if _, err := w.RunPreset(t.Context(), alice, "why-did-it-crash", core.Target{Namespace: "payments"}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("no pod: %v", err)
	}
	if _, err := w.RunPreset(t.Context(), core.Principal{ID: "bob"}, "namespace-events", target); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("without a grant: %v", err)
	}
	if len(core.DefaultPresets()) != 6 {
		t.Error("the plan has six presets")
	}
}

func TestBadPresetsAreRefused(t *testing.T) {
	for _, preset := range []core.Preset{
		{ID: "unhealthy-pods", Name: "Taken", Action: core.PresetPods},
		{ID: "Bad ID", Name: "x", Action: core.PresetPods},
		{ID: "x", Name: "x", Action: "exec"},
		{ID: "x", Name: "x", Action: core.PresetLogs},
	} {
		if _, err := core.New(core.Config{Source: &coretest.Source{}, Authorizer: &coretest.Authorizer{}, Audit: &coretest.Audit{}, Presets: []core.Preset{preset}}); err == nil {
			t.Errorf("accepted %+v", preset)
		}
	}
}
