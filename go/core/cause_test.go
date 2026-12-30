package core

import (
	"strings"
	"testing"
	"time"
)

var noon = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func ended(reason string, code int) *ContainerState {
	return &ContainerState{Kind: StateTerminated, Reason: reason, ExitCode: code, StartedAt: noon.Add(-time.Minute), FinishedAt: noon}
}

func waiting(reason, message string) ContainerState {
	return ContainerState{Kind: StateWaiting, Reason: reason, Message: message}
}

func TestCauses(t *testing.T) {
	backOff := waiting("CrashLoopBackOff", "back-off 5m0s restarting failed container")
	running := ContainerState{Kind: StateRunning}
	probe := Event{Type: "Warning", Reason: "Unhealthy", Message: "Liveness probe failed: timeout", Container: "app", FirstSeen: noon.Add(-10 * time.Second), LastSeen: noon.Add(time.Hour)}

	for name, test := range map[string]struct {
		pod       PodSnapshot
		container ContainerSnapshot
		rule      string
		certainty Certainty
		mentions  string
	}{
		"memory":          {container: ContainerSnapshot{State: backOff, Last: ended("OOMKilled", 137), Restarts: 3}, rule: RuleMemory, certainty: CertaintyConfirmed, mentions: "137"},
		"memory, no loop": {container: ContainerSnapshot{State: *ended("OOMKilled", 137)}, rule: RuleMemory, certainty: CertaintyConfirmed},
		"image": {
			pod: PodSnapshot{Events: []Event{
				{Reason: "Failed", Message: `Failed to pull image "x:nope": not found, a longer explanation`, Container: "app", LastSeen: noon},
				{Reason: "Failed", Message: "Error: ImagePullBackOff", Container: "app", LastSeen: noon.Add(time.Minute)},
			}},
			container: ContainerSnapshot{Image: "x:nope", State: waiting("ImagePullBackOff", "Back-off pulling image")}, rule: RuleImage, certainty: CertaintyConfirmed, mentions: "a longer explanation"},
		"image without events": {container: ContainerSnapshot{State: waiting("ErrImagePull", "not found")}, rule: RuleImage, certainty: CertaintyConfirmed, mentions: "not found"},
		"configuration":        {container: ContainerSnapshot{State: waiting("CreateContainerConfigError", `configmap "settings" not found`)}, rule: RuleConfig, certainty: CertaintyConfirmed, mentions: "settings"},
		"bad command":          {container: ContainerSnapshot{State: backOff, Last: &ContainerState{Kind: StateTerminated, Reason: "StartError", ExitCode: 128, Message: "no such file"}, Restarts: 1}, rule: RuleStart, certainty: CertaintyConfirmed, mentions: "no such file"},
		"scheduling event":     {pod: PodSnapshot{Node: "-", Events: []Event{{Reason: "FailedScheduling", Message: "0/3 nodes are available"}}}, container: ContainerSnapshot{State: waiting("", "")}, rule: RuleScheduling, certainty: CertaintyConfirmed, mentions: "0/3 nodes"},
		"scheduling condition": {pod: PodSnapshot{Node: "-", Unschedulable: "0/3 nodes fit"}, container: ContainerSnapshot{State: waiting("", "")}, rule: RuleScheduling, certainty: CertaintyConfirmed, mentions: "0/3 nodes fit"},
		"probe":                {pod: PodSnapshot{Events: []Event{probe}}, container: ContainerSnapshot{State: running, Last: ended("Error", 137), Restarts: 1}, rule: RuleProbe, certainty: CertaintyLikely, mentions: "timeout"},
		"probe of another container": {
			pod:       PodSnapshot{Events: []Event{{Reason: "Unhealthy", Message: probe.Message, Container: "proxy", FirstSeen: probe.FirstSeen}}},
			container: ContainerSnapshot{State: running, Last: ended("Error", 1), Restarts: 1}, rule: RuleExitCode, certainty: CertaintyExit},
		"probe that failed later": {
			pod:       PodSnapshot{Events: []Event{{Reason: "Unhealthy", Message: probe.Message, Container: "app", FirstSeen: noon.Add(time.Minute)}}},
			container: ContainerSnapshot{State: running, Last: ended("Error", 1), Restarts: 1}, rule: RuleExitCode, certainty: CertaintyExit},
		"readiness does not restart": {
			pod:       PodSnapshot{Events: []Event{{Reason: "Unhealthy", Message: "Readiness probe failed", FirstSeen: probe.FirstSeen}}},
			container: ContainerSnapshot{State: running, Last: ended("Error", 2), Restarts: 1}, rule: RuleExitCode, certainty: CertaintyExit},
		"memory beats probe": {pod: PodSnapshot{Events: []Event{probe}}, container: ContainerSnapshot{State: running, Last: ended("OOMKilled", 137), Restarts: 1}, rule: RuleMemory, certainty: CertaintyConfirmed},
		"exit code":          {container: ContainerSnapshot{State: backOff, Last: ended("Error", 3), Restarts: 9}, rule: RuleExitCode, certainty: CertaintyExit, mentions: "code 3"},
		"signal":             {container: ContainerSnapshot{State: backOff, Last: ended("Error", 139), Restarts: 9}, rule: RuleExitCode, certainty: CertaintyExit, mentions: "signal 11"},
		"force-stopped":      {container: ContainerSnapshot{State: backOff, Last: ended("Error", 137), Restarts: 9}, rule: RuleForceStopped, certainty: CertaintyUnknown},
		"finished":           {container: ContainerSnapshot{State: *ended("Completed", 0)}, rule: RuleFinished, certainty: CertaintyConfirmed},
		"evicted":            {pod: PodSnapshot{Reason: "Evicted", Message: "low on memory"}, container: ContainerSnapshot{State: *ended("Error", 137)}, rule: RuleEvicted, certainty: CertaintyConfirmed, mentions: "low on memory"},
		"lost record":        {container: ContainerSnapshot{State: backOff, Restarts: 4}, rule: RuleNoRecord, certainty: CertaintyUnknown},
		"healthy":            {container: ContainerSnapshot{State: running}, rule: RuleHealthy, certainty: CertaintyNone},
	} {
		t.Run(name, func(t *testing.T) {
			if test.pod.Node == "" {
				test.pod.Node = "worker-1"
			} else {
				test.pod.Node = ""
			}
			test.container.Name = "app"
			got := crashCause(test.pod, test.container)
			if got.Rule != test.rule || got.Certainty != test.certainty {
				t.Errorf("got %s, %s", got.Rule, got.Certainty)
			}
			text := got.Title + got.Detail
			for _, e := range got.Evidence {
				text += e.Label + e.Value
			}
			if !strings.Contains(text, test.mentions) {
				t.Errorf("%q is missing in %s", test.mentions, text)
			}
			if strings.Contains(text, "CrashLoopBackOff") || len(got.Evidence) == 0 {
				t.Errorf("CrashLoopBackOff given as a cause, or no evidence: %+v", got)
			}
		})
	}
}

func TestPickContainer(t *testing.T) {
	setup := ContainerSnapshot{Name: "setup", Init: true, State: *ended("Completed", 0)}
	fine := ContainerSnapshot{Name: "fine", State: ContainerState{Kind: StateRunning}}
	recovered := ContainerSnapshot{Name: "recovered", State: ContainerState{Kind: StateRunning}, Last: ended("Error", 1), Restarts: 1}
	failing := ContainerSnapshot{Name: "failing", State: waiting("CrashLoopBackOff", ""), Last: ended("Error", 1), Restarts: 1}
	for want, containers := range map[string][]ContainerSnapshot{
		"fine":      {setup, fine},
		"recovered": {setup, fine, recovered},
		"failing":   {setup, recovered, failing, fine},
	} {
		if got := pickContainer(PodSnapshot{Node: "x", Containers: containers}); got == nil || got.Name != want {
			t.Errorf("got %+v, want %s", got, want)
		}
	}
	if pickContainer(PodSnapshot{}) != nil {
		t.Error("picked a container from an empty pod")
	}
}

func TestLooksLikeError(t *testing.T) {
	for line, want := range map[string]bool{
		"\x1b[31mERROR\x1b[0m failed":        true,
		`{"level":"error","msg":"x"}`:        true,
		`{"level":50,"msg":"x"}`:             true,
		"time=x level=fatal msg=y":           true,
		"E1230 15:30:00.1 1 main.go:1] no":   true,
		"java.lang.IllegalStateException: x": true,
		"TypeError: x is not a function":     true,
		"panic: runtime error":               true,
		"finished with no error":             false,
		`{"level":"info","errors":0}`:        false,
		"INFO all good":                      false,
	} {
		if looksLikeError(line) != want {
			t.Errorf("%q: want %v", line, want)
		}
	}
}
