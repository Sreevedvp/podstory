package core

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Certainty separates what the cluster confirmed from what PodStory suspects.
type Certainty string

const (
	CertaintyConfirmed Certainty = "confirmed"
	CertaintyLikely    Certainty = "likely"
	// CertaintyExit means that the exit is a fact and the reason for it is not known.
	CertaintyExit    Certainty = "exit_confirmed"
	CertaintyUnknown Certainty = "unknown"
	// CertaintyNone means that there is no problem to explain.
	CertaintyNone Certainty = "none"
)

// Cause is the answer to why a container stopped or does not start.
type Cause struct {
	// Rule identifies the rule that matched.
	Rule      string     `json:"rule"`
	Title     string     `json:"title"`
	Detail    string     `json:"detail"`
	Certainty Certainty  `json:"certainty"`
	Evidence  []Evidence `json:"evidence"`
}

// Evidence is one fact that the cause rests on.
type Evidence struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Rule names.
const (
	RuleEvicted      = "evicted"
	RuleScheduling   = "no_node"
	RuleImage        = "image_pull"
	RuleConfig       = "container_config"
	RuleStart        = "container_start"
	RuleMemory       = "out_of_memory"
	RuleProbe        = "failed_probe"
	RuleForceStopped = "force_stopped"
	RuleExitCode     = "exit_code"
	RuleFinished     = "finished"
	RuleNoRecord     = "no_record"
	RuleHealthy      = "healthy"
)

var (
	imageReasons = []string{"ErrImagePull", "ImagePullBackOff", "InvalidImageName", "ErrImageNeverPull", "RegistryUnavailable", "ImageInspectError"}
	startReasons = []string{"CreateContainerError", "RunContainerError", "StartError", "ContainerCannotRun"}
)

// startCause explains why a container cannot start. It returns nil if nothing
// stops it.
func startCause(pod PodSnapshot, c ContainerSnapshot) *Cause {
	if pod.Node == "" {
		message := pod.Unschedulable
		if event := latest(pod.Events, func(e Event) bool { return e.Reason == "FailedScheduling" }); event != nil && message == "" {
			message = event.Message
		}
		if message == "" {
			return nil
		}
		return &Cause{
			Rule: RuleScheduling, Certainty: CertaintyConfirmed,
			Title:    "No node could take this pod",
			Detail:   "The scheduler looked at every node and none fits. The pod starts once one does.",
			Evidence: []Evidence{{"Scheduler", message}},
		}
	}
	reason, message := c.State.Reason, c.State.Message
	switch {
	case c.State.Kind != StateWaiting:
	case slices.Contains(imageReasons, reason):
		// While Kubernetes waits to retry, the state only says so. The event of the
		// failed attempt has the real reason.
		failed := func(e Event) bool {
			return e.Reason == "Failed" && concerns(e, c) && strings.Contains(e.Message, "pull image") && len(e.Message) > len(message)
		}
		if event := latest(pod.Events, failed); event != nil {
			message = event.Message
		}
		return &Cause{
			Rule: RuleImage, Certainty: CertaintyConfirmed,
			Title:    "The image could not be pulled",
			Detail:   "Check the image name and tag, and whether the cluster may read from this registry.",
			Evidence: evidence("Image", c.Image, "State", reason, "Message", message),
		}
	case reason == "CreateContainerConfigError":
		return &Cause{
			Rule: RuleConfig, Certainty: CertaintyConfirmed,
			Title:    "Required configuration is missing or invalid",
			Detail:   "The container refers to a ConfigMap, a Secret or a setting that Kubernetes could not use.",
			Evidence: evidence("State", reason, "Message", message),
		}
	case slices.Contains(startReasons, reason):
		return startFailure(reason, message)
	}
	// A failed start counts as a finished run, and the state goes on to
	// CrashLoopBackOff.
	if run := lastRun(c); run != nil && slices.Contains(startReasons, run.Reason) {
		return startFailure(run.Reason, run.Message)
	}
	return nil
}

func startFailure(reason, message string) *Cause {
	return &Cause{
		Rule: RuleStart, Certainty: CertaintyConfirmed,
		Title:    "The container could not be started",
		Detail:   "The image is there, but its command could not run. Check the command and the arguments.",
		Evidence: evidence("State", reason, "Message", message),
	}
}

// crashCause explains the last end of a container. CrashLoopBackOff is never the
// answer: it only says that the container keeps failing.
func crashCause(pod PodSnapshot, c ContainerSnapshot) Cause {
	if pod.Reason == "Evicted" {
		return Cause{
			Rule: RuleEvicted, Certainty: CertaintyConfirmed,
			Title:    "The node removed this pod",
			Detail:   "The node ran short of a resource and evicted the pod to protect itself.",
			Evidence: evidence("Pod", pod.Reason, "Message", pod.Message),
		}
	}
	if cause := startCause(pod, c); cause != nil {
		return *cause
	}
	run := lastRun(c)
	if run == nil {
		if c.Restarts > 0 {
			return Cause{
				Rule: RuleNoRecord, Certainty: CertaintyUnknown,
				Title:    "The container restarted, but the record is gone",
				Detail:   "Kubernetes keeps only the run before the current one, and has no details of it any more.",
				Evidence: evidence("Restarts", strconv.Itoa(c.Restarts)),
			}
		}
		return Cause{
			Rule: RuleHealthy, Certainty: CertaintyNone,
			Title:    "This container has not crashed",
			Detail:   "It has not stopped since the pod was created.",
			Evidence: evidence("State", describeState(c.State)),
		}
	}
	facts := evidence("Exit code", strconv.Itoa(run.ExitCode), "Reason", run.Reason, "Ran for", duration(run), "Restarts", strconv.Itoa(c.Restarts), "Message", run.Message)

	if run.Reason == "OOMKilled" {
		return Cause{
			Rule: RuleMemory, Certainty: CertaintyConfirmed,
			Title:    "The container was killed for running out of memory",
			Detail:   "It reached its memory limit. Either the app needs a higher limit, or it uses more memory than it should.",
			Evidence: facts,
		}
	}
	if probe := failedProbe(pod, c, run); probe != nil {
		return Cause{
			Rule: RuleProbe, Certainty: CertaintyLikely,
			Title:    "A failed health check probably caused the restart",
			Detail:   "Kubernetes restarts a container whose liveness or startup check fails. The app may have been stuck, or the check may be too strict.",
			Evidence: append(evidence("Health check", probe.Message), facts...),
		}
	}
	switch {
	case run.ExitCode == 137:
		return Cause{
			Rule: RuleForceStopped, Certainty: CertaintyUnknown,
			Title:    "The process was force-stopped",
			Detail:   "Exit code 137 means signal 9. Kubernetes did not report a memory kill, so what sent the signal is not known.",
			Evidence: facts,
		}
	case run.ExitCode != 0:
		detail := "Kubernetes confirms the exit but does not know the reason. The last lines of the app usually say more."
		if signal := run.ExitCode - 128; signal > 0 && signal < 32 {
			detail = fmt.Sprintf("This code usually means that signal %d ended the process. The last lines of the app may say more.", signal)
		}
		return Cause{
			Rule: RuleExitCode, Certainty: CertaintyExit,
			Title:    fmt.Sprintf("The app exited with code %d", run.ExitCode),
			Detail:   detail,
			Evidence: facts,
		}
	default:
		return Cause{
			Rule: RuleFinished, Certainty: CertaintyConfirmed,
			Title:    "The app finished without an error",
			Detail:   "It ended by itself with exit code 0. If it should keep running, look at why it returned.",
			Evidence: facts,
		}
	}
}

// failedProbe returns the event of a health check that failed before the run ended.
func failedProbe(pod PodSnapshot, c ContainerSnapshot, run *ContainerState) *Event {
	if c.Restarts == 0 {
		return nil
	}
	return latest(pod.Events, func(e Event) bool {
		return e.Reason == "Unhealthy" && concerns(e, c) &&
			(strings.HasPrefix(e.Message, "Liveness probe") || strings.HasPrefix(e.Message, "Startup probe")) &&
			(run.FinishedAt.IsZero() || !e.FirstSeen.After(run.FinishedAt.Add(time.Second)))
	})
}

// lastRun returns the newest run that has ended, or nil.
func lastRun(c ContainerSnapshot) *ContainerState {
	if c.State.Kind == StateTerminated {
		return &c.State
	}
	return c.Last
}

// pickContainer finds the container that a question about the whole pod is about:
// one with a real problem, before one that merely ended, before a healthy one.
func pickContainer(pod PodSnapshot) *ContainerSnapshot {
	var best *ContainerSnapshot
	score := -1
	for i := range pod.Containers {
		c := &pod.Containers[i]
		value := 0
		switch cause := crashCause(pod, *c); {
		case cause.Certainty == CertaintyNone:
			if !c.Init {
				value = 1
			}
		case cause.Rule == RuleFinished && c.Init:
			// A finished init container did its job.
		case cause.Rule == RuleFinished:
			value = 2
		case c.State.Kind == StateRunning:
			value = 3
		default:
			value = 4
		}
		if value > score {
			best, score = c, value
		}
	}
	return best
}

func latest(events []Event, match func(Event) bool) *Event {
	var found *Event
	for i := range events {
		if match(events[i]) && (found == nil || events[i].LastSeen.After(found.LastSeen)) {
			found = &events[i]
		}
	}
	return found
}

func concerns(e Event, c ContainerSnapshot) bool {
	return e.Container == "" || e.Container == c.Name
}

// evidence takes pairs of label and value and leaves out empty values.
func evidence(pairs ...string) []Evidence {
	list := []Evidence{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			list = append(list, Evidence{pairs[i], pairs[i+1]})
		}
	}
	return list
}

func duration(run *ContainerState) string {
	if run.StartedAt.IsZero() || run.FinishedAt.Before(run.StartedAt) {
		return ""
	}
	length := run.FinishedAt.Sub(run.StartedAt).Round(time.Second)
	if length < time.Second {
		return "less than a second"
	}
	return length.String()
}

func describeState(state ContainerState) string {
	if state.Reason != "" {
		return state.Kind + ", " + state.Reason
	}
	return state.Kind
}
