package logship

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func awaitChange(t *testing.T, changes <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("no change for ", what)
	}
}

func TestWatchSeesAClosedAndAFlushedWrite(t *testing.T) {
	dir := t.TempDir()
	changes := make(chan struct{}, 1)
	if err := Watch([]Source{{App: "a", Path: filepath.Join(dir, "*.log")}}, changes); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	file := filepath.Join(dir, "a.log")
	if err := os.WriteFile(file, []byte("closed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	awaitChange(t, changes, "a closed write")
	held, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	time.Sleep(100 * time.Millisecond)
	for len(changes) > 0 {
		<-changes
	}
	held.WriteString("flushed\n")
	held.Sync()
	awaitChange(t, changes, "a flushed write")
}

func TestWatchIgnoresOtherFiles(t *testing.T) {
	dir := t.TempDir()
	changes := make(chan struct{}, 1)
	if err := Watch([]Source{{App: "a", Path: filepath.Join(dir, "runs.log")}}, changes); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changes:
		t.Fatal("woke for a file no source covers")
	case <-time.After(300 * time.Millisecond):
	}
}
