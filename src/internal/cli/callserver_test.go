package cli

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/simtabi/browser-foreman/src/internal/config"
)

// A webhook test waits as long as the server may wait for the receiver (webhooks.timeout, up to 2 minutes), and a
// slow answer is reported as slow, not as a server that is not running.
func TestTheCLIWaitsLongerThanTheServerMayWaitForAWebhook(t *testing.T) {
	var c config.Config
	c.Webhooks.Timeout = config.Duration{Duration: 2 * time.Minute}
	if w := callTimeout(c); w <= 2*time.Minute {
		t.Fatalf("waits %s for a webhook the server may wait 2m for", w)
	}
	c.Webhooks.Timeout = config.Duration{Duration: time.Second}
	if w := callTimeout(c); w < 30*time.Second {
		t.Fatalf("waits only %s", w)
	}
	if msg := unreachable(context.DeadlineExceeded, "127.0.0.1:8765", time.Minute).Error(); msg == "" || !contains(msg, "did not answer within 1m0s") {
		t.Fatalf("a slow answer reads %q", msg)
	}
	if msg := unreachable(errors.New("connection refused"), "127.0.0.1:8765", time.Minute).Error(); !contains(msg, "start it") {
		t.Fatalf("a refused connection reads %q", msg)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

