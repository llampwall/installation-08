// SPDX-License-Identifier: AGPL-3.0-only. Additional terms: see NOTICE.md.

package meshjobs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// gatedBuilds is a Builder whose builds run until the test lets them go: a build ends when
// its gate is released, or, when the module honours its context, as soon as the runner
// cancels it. No test below sleeps to give a build time to run; the only clock is the
// safety timeout of recv, which a passing run never reaches.
type gatedBuilds struct {
	mu        sync.Mutex
	gates     map[string]chan struct{}
	ctxs      map[string]context.Context // the context of each module's latest build
	runs      map[string]int
	ignoreCtx map[string]bool // modules whose build does not watch its context
	done      map[string]bool
	live      int
	maxLive   int
	started   chan string // one value per build start, in order
}

func newGatedBuilds() *gatedBuilds {
	return &gatedBuilds{
		gates:     map[string]chan struct{}{},
		ctxs:      map[string]context.Context{},
		runs:      map[string]int{},
		ignoreCtx: map[string]bool{},
		done:      map[string]bool{},
		started:   make(chan string, 64),
	}
}

func (g *gatedBuilds) gate(module string) chan struct{} {
	if g.gates[module] == nil {
		g.gates[module] = make(chan struct{})
	}
	return g.gates[module]
}

// release lets the module's build end successfully.
func (g *gatedBuilds) release(module string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	close(g.gate(module))
	delete(g.gates, module) // a later run of the same module waits for its own release
}

func (g *gatedBuilds) ready(module string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.done[module]
}

func (g *gatedBuilds) build(ctx context.Context, module, _, _ string) (BuildResult, error) {
	g.mu.Lock()
	g.runs[module]++
	g.ctxs[module] = ctx
	gate := g.gate(module)
	ignore := g.ignoreCtx[module]
	g.live++
	if g.live > g.maxLive {
		g.maxLive = g.live
	}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.live--
		g.mu.Unlock()
	}()
	g.started <- module
	var cancelled <-chan struct{}
	if !ignore {
		cancelled = ctx.Done()
	}
	select {
	case <-gate:
		g.mu.Lock()
		g.done[module] = true
		g.mu.Unlock()
		return BuildResult{Bytes: 1}, nil
	case <-cancelled:
		return BuildResult{}, ctx.Err()
	}
}

// ctxOf is the context of module's latest build.
func (g *gatedBuilds) ctxOf(module string) context.Context {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ctxs[module]
}

func (g *gatedBuilds) runCount(module string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs[module]
}

// recv waits for the next build start and checks it is module.
func (g *gatedBuilds) recv(t *testing.T, module string) {
	t.Helper()
	select {
	case got := <-g.started:
		if got != module {
			t.Fatalf("build started = %s, want %s", got, module)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("build of %s never started", module)
	}
}

// gatedRunner wires a started Runner to g. interruptible lists the module keys an awaited
// build may stop.
func gatedRunner(t *testing.T, g *gatedBuilds, interruptible ...string) *Runner {
	t.Helper()
	r, err := New(g.build, "", g.ready)
	if err != nil {
		t.Fatal(err)
	}
	set := map[string]bool{}
	for _, m := range interruptible {
		set[m] = true
	}
	r.SetInterruptible(func(module string) bool { return set[module] })
	r.Start()
	t.Cleanup(func() { r.Stop(2 * time.Second) })
	return r
}

// logCapture records the runner's slog lines as "msg key=value ..." for the test's duration.
type logCapture struct {
	mu    sync.Mutex
	lines []string
}

func (c *logCapture) Enabled(context.Context, slog.Level) bool { return true }
func (c *logCapture) WithAttrs([]slog.Attr) slog.Handler       { return c }
func (c *logCapture) WithGroup(string) slog.Handler            { return c }
func (c *logCapture) Handle(_ context.Context, rec slog.Record) error {
	var b strings.Builder
	b.WriteString(rec.Message)
	rec.Attrs(func(a slog.Attr) bool {
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
		return true
	})
	c.mu.Lock()
	c.lines = append(c.lines, b.String())
	c.mu.Unlock()
	return nil
}

func (c *logCapture) has(prefix string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.lines {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

func captureLogs(t *testing.T) *logCapture {
	t.Helper()
	c := &logCapture{}
	prev := slog.Default()
	slog.SetDefault(slog.New(c))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return c
}

// TestPreemptBackgroundForAwaited: a build the viewer waits on stops the running background
// build, starts at once, and the background build starts again behind it, from the head of
// the background builds. At most one build runs at any moment, the log says what happened,
// and the snapshot of the stopped build reads queued, not cancelled or failed.
func TestPreemptBackgroundForAwaited(t *testing.T) {
	logs := captureLogs(t)
	g := newGatedBuilds()
	r := gatedRunner(t, g, "lib")

	r.Enqueue("lib")
	g.recv(t, "lib")
	r.Enqueue("bg2")
	if s := r.EnqueueFirst("map"); s.State != StateQueued {
		t.Fatalf("map = %s, want queued behind the build that is stopping", s.State)
	}
	g.recv(t, "map") // the library build did not have to finish for the map to start

	if s := r.Snapshot("lib"); s.State != StateQueued || s.QueuePosition != 1 {
		t.Fatalf("lib = %s at %d, want queued first of the background builds", s.State, s.QueuePosition)
	}
	if _, q := r.Activity(); fmt.Sprint(q) != "[lib bg2]" {
		t.Fatalf("queue = %v, want [lib bg2]", q)
	}
	if active, _ := r.Activity(); active == nil || active.ModuleKey != "map" {
		t.Fatalf("active = %+v, want the map build", active)
	}

	g.release("map")
	g.recv(t, "lib") // resumed right after the awaited build
	g.release("lib")
	g.recv(t, "bg2")
	g.release("bg2")
	waitState(t, r, "bg2", StateReady)
	waitState(t, r, "lib", StateReady)

	if n := g.runCount("lib"); n != 2 {
		t.Fatalf("lib ran %d times, want 2 (stopped once, resumed once)", n)
	}
	g.mu.Lock()
	maxLive := g.maxLive
	g.mu.Unlock()
	if maxLive != 1 {
		t.Fatalf("%d builds ran at once, want 1", maxLive)
	}
	// The stopped build is neither a completed nor a new job in the overall count.
	if done, total := r.Progress(); done != 3 || total != 3 {
		t.Fatalf("progress = %d/%d, want 3/3", done, total)
	}
	for _, line := range []string{"build preempted job=lib", "build requeued job=lib", "build resumed job=lib"} {
		if !logs.has(line) {
			t.Errorf("log has no %q line; got %q", line, logs.lines)
		}
	}
}

// TestPreemptKeepsAwaitedOrder: awaited builds run in the order they were asked for, then the
// stopped background build, then the rest of the background builds.
func TestPreemptKeepsAwaitedOrder(t *testing.T) {
	g := newGatedBuilds()
	r := gatedRunner(t, g, "lib")

	r.Enqueue("lib")
	g.recv(t, "lib")
	r.Enqueue("bg2")
	r.EnqueueFirst("map")
	r.EnqueueFirst("variant")
	for _, want := range []string{"map", "variant", "lib", "bg2"} {
		g.recv(t, want)
		g.release(want)
	}
	waitState(t, r, "bg2", StateReady)
}

// TestAwaitedNeverStopsAwaited: a second awaited build waits for the first; it does not
// stop it.
func TestAwaitedNeverStopsAwaited(t *testing.T) {
	g := newGatedBuilds()
	r := gatedRunner(t, g, "map1", "map2", "lib") // even a build that could be stopped is protected once awaited

	r.EnqueueFirst("map1")
	g.recv(t, "map1")
	r.EnqueueFirst("map2")
	if err := g.ctxOf("map1").Err(); err != nil {
		t.Fatalf("map1 was cancelled by a second awaited build: %v", err)
	}
	if s := r.Snapshot("map1"); s.State != StateBuilding {
		t.Fatalf("map1 = %s, want still building", s.State)
	}
	g.release("map1")
	g.recv(t, "map2")
	g.release("map2")
	waitState(t, r, "map2", StateReady)
	if n := g.runCount("map1"); n != 1 {
		t.Fatalf("map1 ran %d times, want 1", n)
	}
}

// TestJoinedBackgroundBuildIsAwaited: a background build the viewer then asks for is awaited
// from that moment, so a later awaited build does not stop it.
func TestJoinedBackgroundBuildIsAwaited(t *testing.T) {
	g := newGatedBuilds()
	r := gatedRunner(t, g, "lib")

	r.Enqueue("lib")
	g.recv(t, "lib")
	if s := r.EnqueueFirst("lib"); s.State != StateBuilding {
		t.Fatalf("lib = %s, want joined while building", s.State)
	}
	r.EnqueueFirst("map")
	if err := g.ctxOf("lib").Err(); err != nil {
		t.Fatalf("an awaited build was stopped by another: %v", err)
	}
	g.release("lib")
	g.recv(t, "map")
	g.release("map")
	waitState(t, r, "map", StateReady)
}

// TestNonInterruptibleBuildIsNotStopped: a background build outside the interruptible list
// runs to its end; the awaited build starts after it, as before.
func TestNonInterruptibleBuildIsNotStopped(t *testing.T) {
	g := newGatedBuilds()
	r := gatedRunner(t, g, "lib")

	r.Enqueue("icons")
	g.recv(t, "icons")
	r.EnqueueFirst("map")
	if err := g.ctxOf("icons").Err(); err != nil {
		t.Fatalf("a build outside the interruptible list was cancelled: %v", err)
	}
	g.release("icons")
	g.recv(t, "map")
	g.release("map")
	waitState(t, r, "map", StateReady)
	if n := g.runCount("icons"); n != 1 {
		t.Fatalf("icons ran %d times, want 1", n)
	}
}

// TestNoInterruptibleListNeverStops: a runner nobody called SetInterruptible on keeps the
// old rule, the running build is never interrupted.
func TestNoInterruptibleListNeverStops(t *testing.T) {
	g := newGatedBuilds()
	r, err := New(g.build, "", g.ready)
	if err != nil {
		t.Fatal(err)
	}
	r.Start()
	t.Cleanup(func() { r.Stop(2 * time.Second) })

	r.Enqueue("lib")
	g.recv(t, "lib")
	r.EnqueueFirst("map")
	if err := g.ctxOf("lib").Err(); err != nil {
		t.Fatalf("lib cancelled without an interruptible list: %v", err)
	}
	g.release("lib")
	g.recv(t, "map")
	g.release("map")
	waitState(t, r, "map", StateReady)
}

// TestPreemptedBuildThatIgnoresItsContextCompletes: a build that does not watch its context
// finishes what it was doing; it counts as done and is not run a second time.
func TestPreemptedBuildThatIgnoresItsContextCompletes(t *testing.T) {
	g := newGatedBuilds()
	g.ignoreCtx["lib"] = true
	r := gatedRunner(t, g, "lib")

	r.Enqueue("lib")
	g.recv(t, "lib")
	r.EnqueueFirst("map")
	g.release("lib")
	g.recv(t, "map")
	g.release("map")
	waitState(t, r, "map", StateReady)
	waitState(t, r, "lib", StateReady)
	if n := g.runCount("lib"); n != 1 {
		t.Fatalf("lib ran %d times, want 1 (it finished, nothing to resume)", n)
	}
}
