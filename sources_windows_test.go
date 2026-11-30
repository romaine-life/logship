package logship

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Each app's record names its logs: a path alone (a record from before logs had names)
// goes by the app's name, an object by its own, and each %VAR% is expanded.
func TestRegisteredReadsEveryAppsLogs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOGSHIP_TEST_ROOT", `C:\root`)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("at-update.json", `{"app":"at-update","repo":"romaine-life/at-update","tag":"v1","logs":["%LOGSHIP_TEST_ROOT%\\at-update\\runs.log"]}`)
	write("at-home-tools.json", `{"app":"at-home-tools","logs":[{"app":"strip-owner","path":"%LOGSHIP_TEST_ROOT%\\strip-owner.log"},{"app":"at-home-tools","path":"C:\\x\\*.log"}]}`)
	write("forgejo-runner.json", `{"app":"forgejo-runner","logs":[{"app":"forgejo-runner","path":"C:\\r\\daemon.log","thirdParty":"the runner's own log"}]}`)
	write("mgba.json", `{"app":"mgba","path":"C:\\mgba"}`)
	write("broken.json", `{`)
	write("notes.txt", `{"app":"x","logs":["C:\\x.log"]}`)
	got := Registered(dir)
	want := []Source{
		{App: "strip-owner", Path: `C:\root\strip-owner.log`},
		{App: "at-home-tools", Path: `C:\x\*.log`},
		{App: "at-update", Path: `C:\root\at-update\runs.log`},
		{App: "forgejo-runner", Path: `C:\r\daemon.log`, ThirdParty: "the runner's own log"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%+v", got)
	}
	if got := Registered(filepath.Join(dir, "missing")); got != nil {
		t.Fatal(got)
	}
}

// A file both home-sync's list and an app's record name ships once, as the first list
// names it.
func TestMergeNamesEachFileOnce(t *testing.T) {
	got := Merge(
		[]Source{{App: "tailscale", Path: `C:\t\*.txt`}, {App: "spt", Path: `C:\S\spt.log`}},
		[]Source{{App: "spt", Path: `c:\s\SPT.log`}, {App: "fzt", Path: `C:\f\fzt.log`}},
	)
	if len(got) != 3 || got[1].Path != `C:\S\spt.log` || got[2].App != "fzt" {
		t.Fatalf("%+v", got)
	}
}

// A folder already watched wakes for a name it gains.
func TestAWatchedFolderGainsAName(t *testing.T) {
	dir := t.TempDir()
	changes := make(chan struct{}, 1)
	w := NewWatcher(changes)
	w.Add([]Source{{App: "a", Path: filepath.Join(dir, "a.log")}})
	w.Add([]Source{{App: "b", Path: filepath.Join(strings.ToUpper(dir), "b.log")}})
	if len(w.folders) != 1 {
		t.Fatal(w.folders)
	}
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "b.log"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	awaitChange(t, changes, "a gained name")
}
