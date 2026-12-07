package logship

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"forgejo.romaine.life/ix/logline"
	"forgejo.romaine.life/ix/netclient"
	"forgejo.romaine.life/ix/sessionnote"
)

type fixture struct {
	t     *testing.T
	s     *Shipper
	dir   string
	share string
	notes *sessionnote.Outbox

	mu     sync.Mutex
	status int                // What the stand-in session-index answers.
	noted  []sessionnote.Note // What it accepted.
}

const day = "2026-11-05.log"

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir, share := t.TempDir(), t.TempDir()
	c := Config{PC: "upstairspc", Share: share, Sources: []Source{{App: "spt", Path: filepath.Join(dir, "*.log")}}}
	f := &fixture{t: t, dir: dir, share: share, status: http.StatusNoContent}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.status == http.StatusNoContent {
			var n sessionnote.Note
			json.NewDecoder(r.Body).Decode(&n)
			f.noted = append(f.noted, n)
		}
		w.WriteHeader(f.status)
	}))
	t.Cleanup(srv.Close)
	f.notes = sessionnote.New(filepath.Join(dir, "state", "notes"), func(context.Context) (string, error) { return "tok", nil })
	f.notes.URL = srv.URL
	f.notes.HTTP = netclient.New(netclient.Options{NoRetry: true}) // the test reads a refusal's own handling
	f.reopen(c)
	return f
}

func (f *fixture) reopen(c Config) {
	f.t.Helper()
	state := filepath.Join(f.dir, "state", "places.json")
	s, err := Open(c, state, filepath.Join(f.dir, "state", "status.json"), f.notes)
	if err != nil {
		f.t.Fatal(err)
	}
	s.Now = func() time.Time { return time.Date(2026, 11, 5, 20, 0, 0, 0, time.UTC) }
	f.s = s
}

func (f *fixture) log(name, text string) {
	f.t.Helper()
	out, err := os.OpenFile(filepath.Join(f.dir, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		f.t.Fatal(err)
	}
	defer out.Close()
	if _, err := out.WriteString(text); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) ship() {
	f.t.Helper()
	if err := f.s.Ship(); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) pile() string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.share, "upstairspc", "spt", day))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		f.t.Fatal(err)
	}
	return string(b)
}

func TestOnlyNewLinesShip(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "one\n")
	f.ship()
	f.ship()
	f.log("a.log", "two\n")
	f.ship()
	if got := f.pile(); got != "one\ntwo\n" {
		t.Fatalf("%q", got)
	}
}

func TestALineShipsWhenItEnds(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "whole\nhal")
	f.ship()
	if got := f.pile(); got != "whole\n" {
		t.Fatalf("%q", got)
	}
	f.log("a.log", "f\n")
	f.ship()
	if got := f.pile(); got != "whole\nhalf\n" {
		t.Fatalf("%q", got)
	}
}

func TestAPlaceSurvivesARestart(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "one\n")
	f.ship()
	f.reopen(f.s.Config)
	f.log("a.log", "two\n")
	f.ship()
	if got := f.pile(); got != "one\ntwo\n" {
		t.Fatalf("%q", got)
	}
}

func TestAnUnreachableShareLosesNothing(t *testing.T) {
	f := newFixture(t)
	good := f.s.Config.Share
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.s.Config.Share = blocked // A path that can't be a folder, as a down NAS can't be written.
	f.log("a.log", "while down\n")
	if err := f.s.Ship(); err == nil {
		t.Fatal("no error")
	}
	var status Status
	readStatus(t, f.s, &status)
	if status.OK || status.Error == "" {
		t.Fatal(status)
	}
	f.s.Config.Share = good
	f.ship()
	if got := f.pile(); got != "while down\n" {
		t.Fatalf("%q", got)
	}
	readStatus(t, f.s, &status)
	if !status.OK || status.Error != "" {
		t.Fatal(status)
	}
}

func TestARewrittenFileShipsAgain(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "a long first version\n")
	f.ship()
	if err := os.WriteFile(filepath.Join(f.dir, "a.log"), []byte("short\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.ship()
	if got := f.pile(); got != "a long first version\nshort\n" {
		t.Fatalf("%q", got)
	}
}

func TestEveryMatchingFileShips(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "from a\n")
	f.log("b.log", "from b\n")
	f.log("skip.txt", "not a log\n")
	f.ship()
	got := f.pile()
	if !strings.Contains(got, "from a") || !strings.Contains(got, "from b") || strings.Contains(got, "not a log") {
		t.Fatalf("%q", got)
	}
}

func TestALongLineGoesInPieces(t *testing.T) {
	f := newFixture(t)
	long := strings.Repeat("x", chunk+10) + "\n"
	f.log("a.log", long)
	f.ship()
	if got := f.pile(); got != long {
		t.Fatal(len(got))
	}
}

func TestABigFileAlreadyThereShipsOnlyItsEnd(t *testing.T) {
	f := newFixture(t)
	line := strings.Repeat("y", 1023) + "\n"
	f.log("big.log", strings.Repeat(line, 6000)) // Over the backfill.
	f.log("big.log", "the newest line\n")
	f.ship()
	got := f.pile()
	if int64(len(got)) > backfill || !strings.HasSuffix(got, "the newest line\n") || !strings.HasPrefix(got, "yyy") || len(got)%1024 != 16 {
		t.Fatal(len(got))
	}
	f.log("big.log", "then this\n")
	f.ship()
	if !strings.HasSuffix(f.pile(), "the newest line\nthen this\n") {
		t.Fatal("lost its place")
	}
}

func TestAPlaceForAGoneFileIsForgotten(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "one\n")
	f.ship()
	if err := os.Remove(filepath.Join(f.dir, "a.log")); err != nil {
		t.Fatal(err)
	}
	f.ship()
	if len(f.s.offsets) != 0 {
		t.Fatal(f.s.offsets)
	}
}

// A source dropped while its file stays (an app's log moving from home-sync's list to
// the app's manifest) keeps its place, so naming it again sends only what it gained.
func TestADroppedSourceKeepsItsPlace(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "one\n")
	f.ship()
	sources := f.s.Config.Sources
	f.s.Config.Sources = nil
	f.ship()
	f.log("a.log", "two\n")
	f.s.Refresh = func() ([]Source, bool) { return sources, true }
	f.ship()
	if got := f.pile(); got != "one\ntwo\n" {
		t.Fatalf("%q", got)
	}
}

func TestStatusIsWrittenOnlyWhenItChanges(t *testing.T) {
	f := newFixture(t)
	f.ship()
	file := f.s.StatusFile
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	f.ship()
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("written again with nothing to say", err)
	}
}

func TestAChangeWakesRun(t *testing.T) {
	f := newFixture(t)
	changes := make(chan struct{}, 1)
	done := make(chan struct{})
	f.log("a.log", "at start\n")
	go func() { f.s.Run(changes); close(done) }()
	f.log("a.log", "after\n")
	changes <- struct{}{}
	close(changes)
	<-done
	if got := f.pile(); got != "at start\nafter\n" {
		t.Fatalf("%q", got)
	}
}

func readStatus(t *testing.T, s *Shipper, into *Status) {
	t.Helper()
	*into = Status{}
	b, err := os.ReadFile(s.StatusFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshal(b, into); err != nil {
		t.Fatal(err)
	}
}

// Each pass tells session-index which days it wrote; one it didn't hear goes with the
// next pass, and until then the status says so.
func TestAPassTellsSessionIndexWhatItWrote(t *testing.T) {
	f := newFixture(t)
	f.log("a.log", "one\n")
	f.ship()
	f.ship() // Nothing new: nothing to say.
	if len(f.noted) != 1 || strings.Join(f.noted[0].Logs, ",") != "upstairspc/spt/"+day {
		t.Fatalf("noted %+v", f.noted)
	}
	f.status = http.StatusBadGateway
	f.log("a.log", "two\n")
	if err := f.s.Ship(); err == nil {
		t.Fatal("an unheard note passed")
	}
	if b, _ := os.ReadFile(f.s.StatusFile); !strings.Contains(string(b), "session-index") {
		t.Fatalf("the status doesn't say: %s", b)
	}
	f.status = http.StatusNoContent
	f.ship()
	if len(f.noted) != 2 || strings.Join(f.noted[1].Logs, ",") != "upstairspc/spt/"+day {
		t.Fatalf("noted %+v", f.noted)
	}
}

// A task's logon of its own starts with no NAS credential, so a refused write signs in
// once and tries again (AHT-181).
func TestARefusedWriteSignsInAndTriesAgain(t *testing.T) {
	f := newFixture(t)
	good := f.s.Config.Share
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.s.Config.Share = blocked
	signIns := 0
	f.s.SignIn = func() error { signIns++; f.s.Config.Share = good; return nil }
	f.log("a.log", "first\n")
	f.log("b.log", "second\n")
	f.ship()
	if signIns != 1 || !strings.Contains(f.pile(), "first\n") {
		t.Fatal(signIns, f.pile())
	}
}

// A sign-in that fails leaves the lines on the PC and says why, once a pass.
func TestAFailedSignInIsReported(t *testing.T) {
	f := newFixture(t)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	f.s.Config.Share = blocked
	signIns := 0
	f.s.SignIn = func() error { signIns++; return errors.New("the machine key is unavailable or locked") }
	f.log("a.log", "kept\n")
	f.log("b.log", "kept too\n")
	if err := f.s.Ship(); err == nil || !strings.Contains(err.Error(), "machine key") {
		t.Fatal(err)
	}
	if signIns != 1 {
		t.Fatal(signIns)
	}
}

// How long the passes have failed survives a changed error and a restart, so home-sync
// can tell a day of failing from a blink (AHT-181).
func TestFailingSinceIsKept(t *testing.T) {
	f := newFixture(t)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	first := time.Date(2026, 11, 5, 20, 0, 0, 0, time.UTC)
	f.s.Config.Share = blocked
	f.log("a.log", "x\n")
	f.s.Ship()
	c := f.s.Config
	c.Sources = append(c.Sources, Source{App: "other", Path: filepath.Join(f.dir, "missing-[")})
	f.reopen(c)
	f.s.Resume()
	f.s.Now = func() time.Time { return first.Add(time.Hour) }
	f.s.Ship()
	var status Status
	readStatus(t, f.s, &status)
	if status.OK || !status.At.Equal(first.Add(time.Hour)) || !status.Since.Equal(first) {
		t.Fatal(status)
	}
}

// reports gives the shipper its own log and returns a reader of what it reported.
func (f *fixture) reports() func() []logline.Entry {
	f.t.Helper()
	path := filepath.Join(f.dir, "state", "log-ship.log")
	f.s.Log = logline.OpenFile(path)
	return func() []logline.Entry {
		f.t.Helper()
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			f.t.Fatal(err)
		}
		var out []logline.Entry
		for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
			e, err := logline.Parse(strings.TrimRight(line, "\r"))
			if err != nil {
				f.t.Fatalf("log-ship's own line %q: %v", line, err)
			}
			out = append(out, e)
		}
		return out
	}
}

func field(e logline.Entry, key string) string {
	for _, f := range e.Fields {
		if f.Key == key {
			return f.Value
		}
	}
	return ""
}

func TestNonStandardLinesShipAndAreCounted(t *testing.T) {
	f := newFixture(t)
	read := f.reports()
	standard := logline.Format(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC), 7, logline.Info, "started")
	f.log("a.log", standard+"\nINFO tuner started\r\nno time at all token=abc123\n")
	f.ship()
	if got := f.pile(); got != standard+"\nINFO tuner started\r\nno time at all token=abc123\n" {
		t.Fatalf("every line ships as it was written: %q", got)
	}
	got := read()
	if len(got) != 1 || got[0].Level != logline.Warn || got[0].Message != "non-standard lines shipped" {
		t.Fatalf("one warning: %+v", got)
	}
	if field(got[0], "app") != "spt" || field(got[0], "count") != "2" || field(got[0], "first") != "INFO tuner started" {
		t.Fatalf("app, count and first example: %+v", got[0].Fields)
	}
}

func TestTheExampleIsMasked(t *testing.T) {
	f := newFixture(t)
	read := f.reports()
	f.log("a.log", "no time at all token=abc123\n")
	f.ship()
	if got := read(); len(got) != 1 || strings.Contains(field(got[0], "first"), "abc123") {
		t.Fatalf("the example's credential is masked: %+v", got)
	}
}

func TestAnAppIsReportedAtMostOnceAMinute(t *testing.T) {
	f := newFixture(t)
	read := f.reports()
	now := time.Date(2026, 11, 5, 20, 0, 0, 0, time.UTC)
	f.s.Now = func() time.Time { return now }
	f.log("a.log", "one\n")
	f.ship()
	f.log("a.log", "two\nthree\n")
	now = now.Add(30 * time.Second)
	f.ship()
	if got := read(); len(got) != 1 {
		t.Fatalf("within the minute, nothing more: %+v", got)
	}
	f.log("a.log", logline.Format(now, 7, logline.Info, "fine")+"\n")
	now = now.Add(31 * time.Second)
	f.ship()
	got := read()
	if len(got) != 2 || field(got[1], "count") != "2" || field(got[1], "first") != "two" {
		t.Fatalf("the count kept goes with the first pass after the minute: %+v", got)
	}
	now = now.Add(5 * time.Minute)
	f.ship()
	if got := read(); len(got) != 2 {
		t.Fatalf("nothing new, nothing reported: %+v", got)
	}
}

func TestAThirdPartySourceIsNotChecked(t *testing.T) {
	f := newFixture(t)
	c := f.s.Config
	c.Sources[0].ThirdParty = "spotify-player's own log"
	f.reopen(c)
	read := f.reports()
	f.log("a.log", "INFO spotify started\n")
	f.ship()
	if f.pile() != "INFO spotify started\n" {
		t.Fatal("a third-party line still ships")
	}
	if got := read(); len(got) != 0 {
		t.Fatalf("and isn't counted: %+v", got)
	}
}

func TestAFolderPatternShipsEachFileUnderItsFolder(t *testing.T) {
	f := newFixture(t)
	c := f.s.Config
	c.Sources = []Source{{App: "ordos", Path: filepath.Join(f.dir, "logs", "*", "*.log")}}
	f.reopen(c)
	for _, app := range []string{"tuner", "spt"} {
		if err := os.MkdirAll(filepath.Join(f.dir, "logs", app), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	f.log(filepath.Join("logs", "tuner", "tuner.log"), "tuning\n")
	f.log(filepath.Join("logs", "spt", "spt.log"), "playing\n")
	f.ship()
	if f.pile() != "playing\n" {
		t.Fatalf("spt's folder ships as spt: %q", f.pile())
	}
	b, _ := os.ReadFile(filepath.Join(f.share, "upstairspc", "tuner", day))
	if string(b) != "tuning\n" {
		t.Fatalf("tuner's folder ships as tuner: %q", b)
	}
	if _, err := os.Stat(filepath.Join(f.share, "upstairspc", "ordos")); err == nil {
		t.Fatal("nothing ships under the source's own name")
	}
	if got := AppOf(Source{App: "fzt", Path: filepath.Join("C:", "x", "*.log")}, filepath.Join("C:", "x", "a.log")); got != "fzt" {
		t.Fatalf("a pattern without a folder `*` keeps its app: %q", got)
	}
}

func TestALineInPiecesIsNotJudged(t *testing.T) {
	f := newFixture(t)
	read := f.reports()
	long := logline.Format(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC), 7, logline.Info, "big", "data", strings.Repeat("x", chunk+10))
	f.log("a.log", long+"\n")
	f.ship()
	f.log("a.log", "after\n")
	f.ship()
	got := read()
	if len(got) != 1 || field(got[0], "count") != "1" || field(got[0], "first") != "after" {
		t.Fatalf("a line shipped in pieces is not judged by its pieces; the next line is: %+v", got)
	}
}
