package core_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sreevedvp/podstory/go/core"
	"github.com/sreevedvp/podstory/go/core/coretest"
)

var (
	alice  = core.Principal{ID: "alice"}
	target = core.Target{Namespace: "payments", Pod: "api-1", Container: "api"}
	follow = core.StreamOptions{Tail: 100, Follow: true}
)

type world struct {
	*core.Engine
	source *coretest.Source
	access *coretest.Authorizer
	audit  *coretest.Audit
}

func newWorld(t *testing.T, change func(*core.Config)) world {
	t.Helper()
	w := world{source: &coretest.Source{}, access: &coretest.Authorizer{}, audit: &coretest.Audit{}}
	config := core.Config{Source: w.source, Authorizer: w.access, Audit: w.audit}
	if change != nil {
		change(&config)
	}
	engine, err := core.New(config)
	if err != nil {
		t.Fatal(err)
	}
	w.Engine = engine
	return w
}

func (w world) allow(until time.Time) {
	w.access.Set("alice", core.ActionReadLogs, "payments", core.Decision{Allowed: true, ExpiresAt: until})
}

func (w world) open(t *testing.T, options core.StreamOptions) (*core.Stream, *coretest.Log) {
	t.Helper()
	stream, err := w.Open(t.Context(), alice, target, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stream.Close)
	logs := w.source.Logs()
	return stream, logs[len(logs)-1]
}

func endReason(t *testing.T, stream *core.Stream) core.EndReason {
	t.Helper()
	for {
		_, err := stream.Next(t.Context())
		var end *core.EndError
		if errors.As(err, &end) {
			return end.Reason
		}
		if err != nil {
			t.Fatalf("not an end error: %v", err)
		}
	}
}

func isClosed(log *coretest.Log) bool {
	select {
	case <-log.Closed:
		return true
	default:
		return false
	}
}

func TestNewNeedsEveryGuard(t *testing.T) {
	full := core.Config{Source: &coretest.Source{}, Authorizer: &coretest.Authorizer{}, Audit: &coretest.Audit{}}
	for name, remove := range map[string]func(*core.Config){
		"source":        func(c *core.Config) { c.Source = nil },
		"authorizer":    func(c *core.Config) { c.Authorizer = nil },
		"audit":         func(c *core.Config) { c.Audit = nil },
		"short recheck": func(c *core.Config) { c.RecheckInterval = time.Minute },
	} {
		config := full
		remove(&config)
		if _, err := core.New(config); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestRefusals(t *testing.T) {
	broken := errors.New("database is down")
	tests := map[string]struct {
		setup     func(world)
		principal core.Principal
		want      error
		audited   string
	}{
		"no grant":       {func(world) {}, alice, core.ErrForbidden, "logs.open.denied"},
		"other user":     {func(w world) { w.allow(time.Time{}) }, core.Principal{ID: "bob"}, core.ErrForbidden, "logs.open.denied"},
		"admin":          {func(world) {}, core.Principal{ID: "root", Admin: true}, core.ErrForbidden, "logs.open.denied"},
		"no identity":    {func(w world) { w.allow(time.Time{}) }, core.Principal{}, core.ErrForbidden, "logs.open.denied"},
		"expired":        {func(w world) { w.allow(time.Now().Add(-time.Second)) }, alice, core.ErrForbidden, "logs.open.denied"},
		"database error": {func(w world) { w.allow(time.Time{}); w.access.Fail(broken) }, alice, core.ErrUnavailable, ""},
		"audit error":    {func(w world) { w.allow(time.Time{}); w.audit.Fail(broken) }, alice, core.ErrUnavailable, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t, nil)
			test.setup(w)
			_, err := w.Open(t.Context(), test.principal, target, follow)
			if !errors.Is(err, test.want) {
				t.Errorf("got %v, want %v", err, test.want)
			}
			if len(w.source.Logs()) != 0 {
				t.Error("the source was contacted")
			}
			action := ""
			if events := w.audit.Events(); len(events) > 0 {
				action = events[0].Action
			}
			if action != test.audited {
				t.Errorf("audited %q, want %q", action, test.audited)
			}
		})
	}
}

func TestInvalidTargetsNeverReachAnything(t *testing.T) {
	w := newWorld(t, nil)
	for _, bad := range []core.Target{
		{},
		{Namespace: "payments"},
		{Namespace: "../kube-system", Pod: "x"},
		{Namespace: "payments", Pod: "a/../../secrets"},
		{Namespace: "payments", Pod: "a", Container: "B?x=1"},
		{Namespace: strings.Repeat("a", 64), Pod: "a"},
	} {
		if _, err := w.Open(t.Context(), alice, bad, follow); !errors.Is(err, core.ErrInvalid) {
			t.Errorf("%+v: got %v", bad, err)
		}
	}
	if _, err := w.Open(t.Context(), alice, target, core.StreamOptions{Tail: core.MaxTail + 1}); !errors.Is(err, core.ErrInvalid) {
		t.Errorf("huge tail: got %v", err)
	}
	if w.access.Calls() != 0 {
		t.Error("access was checked for an invalid request")
	}
}

func TestTargets(t *testing.T) {
	w := newWorld(t, nil)
	w.source.List = []core.TargetStatus{{Target: target}}
	if _, err := w.Targets(t.Context(), alice, "payments"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("without a grant: %v", err)
	}
	w.allow(time.Time{})
	if list, err := w.Targets(t.Context(), alice, "payments"); err != nil || len(list) != 1 {
		t.Errorf("with a grant: %v, %v", list, err)
	}
	if _, err := w.Targets(t.Context(), alice, "billing"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("another namespace: %v", err)
	}
}

func TestNamespaces(t *testing.T) {
	w := newWorld(t, func(c *core.Config) { c.Namespaces = []string{"orders", "payments"} })
	until := time.Now().Add(time.Hour)
	w.allow(until)
	w.access.Set("alice", core.ActionReadLogs, "private", core.Decision{Allowed: true})
	list, err := w.Namespaces(t.Context(), alice)
	if err != nil || len(list) != 1 || list[0].Name != "payments" || !list[0].ExpiresAt.Equal(until) {
		t.Errorf("got %v, %v", list, err)
	}
	if _, err := w.Targets(t.Context(), alice, "private"); !errors.Is(err, core.ErrForbidden) {
		t.Errorf("a namespace outside the list: %v", err)
	}
}

func TestStreamDeliversLinesAndRecordsWho(t *testing.T) {
	w := newWorld(t, func(c *core.Config) { c.MaxLineBytes = 10; c.Redactor = upper{} })
	w.allow(time.Time{})
	stream, log := w.open(t, follow)
	go func() {
		log.Write("2026-12-30T15:30:00.5+05:30 hello\r\nno time\n\n")
		log.Write("2026-12-30T15:30:01Z \n0123456789abc\nbad \xff\nlast")
		log.End(nil)
	}()
	var got []core.Line
	for {
		batch, err := stream.Next(t.Context())
		if err != nil {
			var end *core.EndError
			if !errors.As(err, &end) || end.Reason != core.EndCompleted {
				t.Fatal(err)
			}
			break
		}
		got = append(got, batch.Lines...)
	}
	want := []core.Line{
		{Timestamp: "2026-12-30T10:00:00.5Z", Text: "HELLO"},
		{Text: "NO TIME"},
		{},
		{Timestamp: "2026-12-30T15:30:01Z"},
		{Text: "0123456789", Truncated: true},
		{Text: "BAD \uFFFD"},
		{Text: "LAST"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	events := w.audit.Events()
	if len(events) != 1 || events[0].Action != "logs.open" || events[0].Principal != alice ||
		events[0].Resource != (core.Resource{Namespace: "payments", Pod: "api-1", Container: "api"}) || events[0].At.IsZero() {
		t.Errorf("audit: %+v", events)
	}
}

type upper struct{}

func (upper) Redact(line []byte) []byte { return bytes.ToUpper(line) }

func TestCloseStopsTheSource(t *testing.T) {
	w := newWorld(t, nil)
	w.allow(time.Time{})
	stream, log := w.open(t, follow)
	stream.Close()
	stream.Close()
	if !isClosed(log) {
		t.Error("the source is still open")
	}
}

func TestCancelStopsTheSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, nil)
		w.allow(time.Time{})
		ctx, cancel := context.WithCancel(t.Context())
		stream, err := w.Open(ctx, alice, target, follow)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		cancel()
		synctest.Wait()
		if !isClosed(w.source.Logs()[0]) {
			t.Error("the source is still open")
		}
		if _, err := stream.Next(t.Context()); !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	})
}

func TestExpiryClosesTheStreamOnTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, nil)
		w.allow(time.Now().Add(2 * time.Hour))
		start := time.Now()
		stream, log := w.open(t, follow)
		if reason := endReason(t, stream); reason != core.EndGrantExpired {
			t.Errorf("reason %s", reason)
		}
		if elapsed := time.Since(start); elapsed != 2*time.Hour {
			t.Errorf("ended after %v", elapsed)
		}
		synctest.Wait()
		if !isClosed(log) {
			t.Error("the source is still open")
		}
	})
}

func TestRevocationClosesTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, nil)
		w.allow(time.Time{})
		stream, log := w.open(t, follow)
		time.Sleep(time.Hour)
		w.access.Set("alice", core.ActionReadLogs, "payments", core.Decision{})
		revoked := time.Now()
		if err := log.Write("queued before the check\n"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(core.MaxRecheckInterval)
		// The queued line must not come out any more.
		if batch, err := stream.Next(t.Context()); err == nil {
			t.Errorf("got %v after revocation", batch)
		}
		if reason := endReason(t, stream); reason != core.EndGrantRevoked {
			t.Errorf("reason %s", reason)
		}
		if waited := time.Since(revoked); waited > core.MaxRecheckInterval {
			t.Errorf("took %v", waited)
		}
	})
}

func TestShortenedGrantAppliesToOpenStreams(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, nil)
		w.allow(time.Time{})
		start := time.Now()
		stream, _ := w.open(t, follow)
		w.allow(start.Add(50 * time.Second))
		if reason := endReason(t, stream); reason != core.EndGrantExpired {
			t.Errorf("reason %s", reason)
		}
		if elapsed := time.Since(start); elapsed != 50*time.Second {
			t.Errorf("ended after %v", elapsed)
		}
	})
}

func TestFailedRecheckClosesTheStream(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, nil)
		w.allow(time.Time{})
		stream, _ := w.open(t, follow)
		w.access.Fail(errors.New("database is down"))
		if reason := endReason(t, stream); reason != core.EndAccessCheckFailed {
			t.Errorf("reason %s", reason)
		}
	})
}

func TestSourceErrors(t *testing.T) {
	w := newWorld(t, nil)
	w.allow(time.Time{})
	stream, log := w.open(t, follow)
	log.End(errors.New("connection reset"))
	if reason := endReason(t, stream); reason != core.EndSourceError {
		t.Errorf("reason %s", reason)
	}
	for given, want := range map[error]error{
		core.ErrNotFound:       core.ErrNotFound,
		io.ErrUnexpectedEOF:    core.ErrUnavailable,
		errors.New("whatever"): core.ErrUnavailable,
	} {
		w.source.Err = given
		if _, err := w.Open(t.Context(), alice, target, follow); !errors.Is(err, want) {
			t.Errorf("%v became %v", given, err)
		}
	}
}

func TestSlowReaderSkipsLiveLines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(c *core.Config) { c.BufferLines = 100 })
		w.allow(time.Time{})
		stream, log := w.open(t, follow)
		// Nobody reads, and still no write may block.
		for i := range 1000 {
			if err := log.Write(fmt.Sprintf("line %d\n", i)); err != nil {
				t.Fatal(err)
			}
		}
		synctest.Wait()
		batch, err := stream.Next(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if batch.Skipped != 900 || len(batch.Lines) != 100 || batch.Lines[0].Text != "line 900" {
			t.Errorf("skipped %d, then %d lines from %q", batch.Skipped, len(batch.Lines), batch.Lines[0].Text)
		}
	})
}

func TestBufferIsLimitedInBytes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(c *core.Config) { c.BufferBytes = 10_000 })
		w.allow(time.Time{})
		stream, log := w.open(t, follow)
		for range 50 {
			log.Write(strings.Repeat("x", 1000) + "\n")
		}
		synctest.Wait()
		batch, err := stream.Next(t.Context())
		if err != nil || batch.Skipped+len(batch.Lines) != 50 || len(batch.Lines) != 9 {
			t.Errorf("skipped %d, kept %d, %v", batch.Skipped, len(batch.Lines), err)
		}
	})
}

func TestHistoryWaitsForASlowReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, func(c *core.Config) { c.BufferLines = 10 })
		w.allow(time.Time{})
		stream, log := w.open(t, follow)
		old := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
		go func() {
			for i := range 1000 {
				log.Write(fmt.Sprintf("%s line %d\n", old, i))
			}
			log.End(nil)
		}()
		next := 0
		for {
			batch, err := stream.Next(t.Context())
			if err != nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
			if batch.Skipped > 0 {
				t.Fatalf("skipped %d lines of history", batch.Skipped)
			}
			for _, line := range batch.Lines {
				if line.Text != fmt.Sprintf("line %d", next) {
					t.Fatalf("got %q, want line %d", line.Text, next)
				}
				next++
			}
		}
		if next != 1000 {
			t.Errorf("got %d lines", next)
		}
	})
}

func TestManyStreamsAtOnce(t *testing.T) {
	w := newWorld(t, func(c *core.Config) { c.RecheckInterval = time.Millisecond })
	w.allow(time.Time{})
	done := make(chan int)
	for range 20 {
		go func() {
			count := 0
			defer func() { done <- count }()
			source := &coretest.Source{}
			engine, _ := core.New(core.Config{Source: source, Authorizer: w.access, Audit: w.audit, RecheckInterval: time.Millisecond})
			stream, err := engine.Open(context.Background(), alice, target, follow)
			if err != nil {
				t.Error(err)
				return
			}
			defer stream.Close()
			log := source.Logs()[0]
			go func() {
				for range 2000 {
					log.Write("x\n")
				}
				log.End(nil)
			}()
			for {
				batch, err := stream.Next(context.Background())
				if err != nil {
					return
				}
				count += len(batch.Lines) + batch.Skipped
			}
		}()
	}
	for range 20 {
		if count := <-done; count != 2000 {
			t.Errorf("accounted for %d of 2000 lines", count)
		}
	}
}
