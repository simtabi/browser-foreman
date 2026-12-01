package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A server that answers already gets its page opened, and no second server is started.
func TestLaunchOpensARunningServersPage(t *testing.T) {
	var started, opened int
	l := launcher{
		Running: func(context.Context) (string, bool) { return "127.0.0.1:8765", true },
		Start:   func() error { started++; return nil },
		Open:    func(_ context.Context, addr string) error { opened++; return nil },
		Wait:    time.Second, Every: time.Millisecond,
	}
	if err := l.run(context.Background()); err != nil || started != 0 || opened != 1 {
		t.Fatalf("err %v, started %d, opened %d; want the page opened and nothing started", err, started, opened)
	}
}

// With no server, launch starts one, waits until it answers, and opens its page at the address it answers on.
func TestLaunchStartsAServerAndWaitsForIt(t *testing.T) {
	started, asks := false, 0
	var openedAt string
	l := launcher{
		Running: func(context.Context) (string, bool) {
			asks++
			return "127.0.0.1:8766", started && asks > 3
		},
		Start: func() error { started = true; return nil },
		Open:  func(_ context.Context, addr string) error { openedAt = addr; return nil },
		Wait:  5 * time.Second, Every: time.Millisecond,
	}
	if err := l.run(context.Background()); err != nil || openedAt != "127.0.0.1:8766" {
		t.Fatalf("err %v, opened %q", err, openedAt)
	}
}

// A server that never answers ends in an error naming its log, not a hang; one that cannot start says so.
func TestLaunchGivesUpWithTheLog(t *testing.T) {
	never := func(context.Context) (string, bool) { return "x", false }
	l := launcher{Running: never, Start: func() error { return nil }, Open: func(context.Context, string) error { return nil },
		Wait: 20 * time.Millisecond, Every: time.Millisecond, Log: "/state/app.log"}
	if err := l.run(context.Background()); err == nil || !strings.Contains(err.Error(), "/state/app.log") {
		t.Fatalf("err %v; want it to name the log", err)
	}
	l.Start = func() error { return errors.New("no such file") }
	if err := l.run(context.Background()); err == nil || !strings.Contains(err.Error(), "could not start") {
		t.Fatalf("err %v", err)
	}
}
