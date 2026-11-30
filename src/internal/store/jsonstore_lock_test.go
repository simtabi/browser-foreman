package store

import (
	"context"
	"testing"
	"time"
)

// `browser-foreman mcp` with no server running opens the JSON store in its own process, beside any command that opens
// it too (import, sort). A write in one waits for a write in another, so neither loses the other's change.
func TestAJSONWriteWaitsForAnotherStoreOnTheSameFolder(t *testing.T) {
	d := t.TempDir()
	a, err := OpenJSON(d)
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenJSON(d)
	if err != nil {
		t.Fatal(err)
	}
	unlock := a.lock()
	done := make(chan error, 1)
	go func() {
		_, err := b.CreateWorkspace(context.Background(), "w", "W", time.Now())
		done <- err
	}()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("the second store wrote while the first held the folder (err %v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second store's write never went ahead")
	}
}
