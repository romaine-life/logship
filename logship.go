// Package logship copies the home apps' log files to the pile on the NAS as they grow
// (AHT-25). A PC keeps writing its own files, so an outage costs nothing: log-ship keeps
// its place in each file and picks up from there. session-index (nelsong6/session-index)
// indexes the pile. See docs/app-logs.md.
//
// It is public because home-sync, in its own repository (romaine-life/home-sync,
// AHT-231), writes log-ship's Config and reads the logs apps declare (Registered).
package logship

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"forgejo.romaine.life/ix/logline"
	"forgejo.romaine.life/ix/sessionnote"
)

const (
	// chunk is how much of a file one pass reads, and the longest line kept whole.
	chunk = 1 << 20
	// backfill is how much of a file already there when first seen is sent, from its
	// end. Shows' log alone is hundreds of megabytes, and the pile starts from now.
	backfill = 4 * chunk
	// oddExample caps the example line a non-standard report quotes, as homesvc's does.
	oddExample = 300
	// oddEvery is how often an app's non-standard lines are reported at most: the count
	// gathers in between and goes with the first pass after.
	oddEvery = time.Minute
)

// Source is one app's log files, or several apps' when its pattern names each file's app by
// a folder: a `*` standing for a whole folder, as the world's log folder does
// (`%LOCALAPPDATA%\ordos\logs\*\*.log`, kb world-owns-every-log), ships each file under the
// name of the folder it matched there, not App.
type Source struct {
	App  string `json:"app"`
	Path string `json:"path"` // A file, or a pattern for several.
	// ThirdParty, when set, says why the source never writes the standard line (a
	// program we don't write): its lines ship unchecked.
	ThirdParty string `json:"thirdParty,omitempty"`
}

// Config is what home-sync writes for log-ship: its Sources are the logs that belong to
// no app (appLogs in the home state). Each app's own are in at-update's records
// (Registered), which log-ship ships beside them.
type Config struct {
	PC      string   `json:"pc"`
	Share   string   `json:"share"`
	Sources []Source `json:"sources"`
}

// Status is the last outcome, which home-sync reads.
type Status struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Error string    `json:"error,omitempty"`
	// Since is when the passes began failing, kept while the error changes, so home-sync
	// can tell a day of failing from a blink (AHT-181).
	Since time.Time `json:"since,omitzero"`
}

// Shipper holds log-ship's place in every file. A crash between the write and saving
// the place sends those lines again, so the pile can repeat a line but not lose one.
type Shipper struct {
	Config     Config
	StateFile  string
	StatusFile string
	Now        func() time.Time
	// Notes tells session-index which days of the pile a pass wrote.
	Notes *sessionnote.Outbox
	// SignIn signs this logon in to the NAS. A pass calls it once after a refused
	// write and tries that write again, because a task's logon of its own starts with
	// no NAS credential (AHT-181). Nil leaves the logon as it is.
	SignIn func() error
	// Refresh, when set, is called at each pass's start and answers the sources to ship
	// from then on, or false to keep them (log-ship's re-read of the apps' records).
	Refresh func() ([]Source, bool)

	signedIn bool // this pass has signed in

	// Log is log-ship's own log, where non-standard lines are reported. Nil reports
	// nothing.
	Log *logline.Logger
	odd map[string]*oddLines // By app: non-standard lines shipped, not yet reported.

	offsets map[string]int64
	last    *Status
	wrote   map[string]bool // Pile paths this pass wrote, relative to the share.
}

// Open reads the saved places.
func Open(c Config, stateFile, statusFile string, notes *sessionnote.Outbox) (*Shipper, error) {
	s := &Shipper{Config: c, StateFile: stateFile, StatusFile: statusFile, Now: time.Now, Notes: notes, offsets: map[string]int64{}, wrote: map[string]bool{}}
	b, err := os.ReadFile(stateFile)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.offsets); err != nil {
		return nil, fmt.Errorf("reading %s: %w", stateFile, err)
	}
	return s, nil
}

// Resume takes up the last status a run wrote, so a failure that goes on across a
// restart keeps when it began.
func (s *Shipper) Resume() {
	var last Status
	if b, err := os.ReadFile(s.StatusFile); err == nil && json.Unmarshal(b, &last) == nil && !last.At.IsZero() {
		s.last = &last
	}
}

// Ship sends what every source has gained and reports the outcome.
func (s *Shipper) Ship() error {
	s.signedIn = false
	if s.Refresh != nil {
		if sources, changed := s.Refresh(); changed {
			s.Config.Sources = sources
		}
	}
	seen := map[string]bool{}
	var failed error
	for _, src := range s.Config.Sources {
		files, err := filepath.Glob(src.Path)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", src.App, err))
			continue
		}
		sort.Strings(files)
		for _, file := range files {
			seen[file] = true
			if err := s.shipFile(src, file); err != nil {
				failed = errors.Join(failed, fmt.Errorf("%s: %w", src.App, err))
			}
		}
	}
	// A place is forgotten once its file is gone. One no source names any more is kept
	// while the file is there, so a source dropped and named again (an app's logs moving
	// between home-sync's list and its own manifest) picks up where it left off, sending
	// nothing twice.
	for file := range s.offsets {
		if seen[file] {
			continue
		}
		if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
			delete(s.offsets, file)
		}
	}
	if err := s.save(); err != nil {
		failed = errors.Join(failed, err)
	}
	// What a refused note named is sent again with the next pass's.
	var n sessionnote.Note
	for rel := range s.wrote {
		n.Logs = append(n.Logs, rel)
	}
	clear(s.wrote)
	if err := s.Notes.Send(context.Background(), n); err != nil {
		failed = errors.Join(failed, err)
	}
	s.reportOdd()
	if err := s.report(failed); err != nil {
		failed = errors.Join(failed, err)
	}
	return failed
}

// AppOf is the app a file src's pattern matched ships under: the folder the pattern's first
// whole-folder `*` matched, or src.App when the pattern has none.
func AppOf(src Source, file string) string {
	pattern := strings.Split(filepath.Clean(src.Path), string(filepath.Separator))
	parts := strings.Split(filepath.Clean(file), string(filepath.Separator))
	for i, part := range pattern[:max(len(pattern)-1, 0)] {
		if part == "*" && len(parts) == len(pattern) && parts[i] != "" {
			return parts[i]
		}
	}
	return src.App
}

func (s *Shipper) shipFile(src Source, file string) error {
	app := AppOf(src, file)
	in, err := os.Open(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	offset, known := s.offsets[file]
	if info.Size() < offset {
		offset = 0 // Rewritten or rolled: all of it is new.
	}
	buf := make([]byte, chunk)
	piece := false // The chunk starts inside a line longer than a chunk.
	if !known && info.Size() > backfill {
		if offset, err = lineAfter(in, buf, info.Size()-backfill); err != nil {
			return err
		}
	}
	for offset < info.Size() {
		n, err := in.ReadAt(buf, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		whole := bytes.LastIndexByte(buf[:n], '\n') + 1
		if whole == 0 {
			if n < chunk {
				break // A line still being written: it ships when it ends.
			}
			whole = n // Longer than a chunk, so it goes in pieces.
		}
		err = s.write(app, buf[:whole])
		if err != nil && s.SignIn != nil && !s.signedIn {
			s.signedIn = true
			if signInErr := s.SignIn(); signInErr != nil {
				return errors.Join(err, fmt.Errorf("signing in to the NAS: %w", signInErr))
			}
			err = s.write(app, buf[:whole])
		}
		if err != nil {
			return err
		}
		// Checked once shipped, so a write tried again isn't counted twice.
		if src.ThirdParty == "" {
			piece = s.check(app, buf[:whole], piece)
		}
		offset += int64(whole)
		s.offsets[file] = offset
		if err := s.save(); err != nil {
			return err
		}
	}
	s.offsets[file] = offset
	return nil
}

// lineAfter is where the first whole line after from starts.
func lineAfter(in *os.File, buf []byte, from int64) (int64, error) {
	n, err := in.ReadAt(buf, from)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	return from + int64(bytes.IndexByte(buf[:n], '\n')) + 1, nil
}

// write appends to the day's file and closes it.
func (s *Shipper) write(app string, lines []byte) error {
	rel := s.Config.PC + "/" + app + "/" + s.Now().UTC().Format(time.DateOnly) + ".log"
	path := filepath.Join(s.Config.Share, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = out.Write(lines)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		s.wrote[rel] = true
	}
	return err
}

func (s *Shipper) save() error {
	b, err := json.Marshal(s.offsets)
	if err != nil {
		return err
	}
	return replace(s.StateFile, b)
}

// report writes the status only when it changes, so a file watch on its folder doesn't
// see every pass.
func (s *Shipper) report(failed error) error {
	now := Status{At: s.Now(), OK: failed == nil}
	if failed != nil {
		now.Error = strings.ReplaceAll(failed.Error(), "\n", "; ")
		now.Since = now.At
		if s.last != nil && !s.last.OK {
			now.Since = s.last.Since
			if now.Since.IsZero() {
				now.Since = s.last.At
			}
		}
	}
	if s.last != nil && s.last.OK == now.OK && s.last.Error == now.Error {
		return nil
	}
	b, err := json.MarshalIndent(now, "", "  ")
	if err != nil {
		return err
	}
	if err := replace(s.StatusFile, append(b, '\n')); err != nil {
		return err
	}
	s.last = &now
	return nil
}

func replace(file string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}

// Run ships at start and then each time a source changes. Nothing runs on a timer: when
// the NAS can't be reached, the next log write or the next sign-in tries again.
func (s *Shipper) Run(changes <-chan struct{}) {
	for {
		s.Ship() // The outcome is in the status file.
		if _, open := <-changes; !open {
			return
		}
	}
}

// oddLines is an app's non-standard lines shipped since its last report.
type oddLines struct {
	count    int
	example  string
	reported time.Time
}

// check counts the lines just shipped that aren't the standard line (logline.Parse);
// they ship as they are all the same. inPiece says the first line is the rest of one
// longer than a chunk, which isn't judged; it returns whether the next chunk starts
// inside a line.
func (s *Shipper) check(app string, lines []byte, inPiece bool) bool {
	rest := lines
	for len(rest) > 0 {
		line, after, ended := bytes.Cut(rest, []byte("\n"))
		rest = after
		if !ended {
			return true // Cut off at the chunk: the rest comes with the next one.
		}
		if inPiece {
			inPiece = false
			continue
		}
		text := strings.TrimRight(string(line), "\r")
		if _, err := logline.Parse(text); err == nil {
			continue
		}
		if s.odd == nil {
			s.odd = map[string]*oddLines{}
		}
		o := s.odd[app]
		if o == nil {
			o = &oddLines{}
			s.odd[app] = o
		}
		if o.count == 0 {
			o.example = logline.Redact(text)
			if len(o.example) > oddExample {
				o.example = o.example[:oddExample]
			}
		}
		o.count++
	}
	return false
}

// reportOdd writes a warning for each app that shipped non-standard lines, at most once
// a minute each, so a writer off the standard is found in the pile (search logs
// "non-standard lines shipped"). Nothing runs on a timer: a count not yet reported goes
// with the first pass after its minute.
func (s *Shipper) reportOdd() {
	if s.Log == nil {
		return
	}
	now := s.Now()
	apps := make([]string, 0, len(s.odd))
	for app := range s.odd {
		apps = append(apps, app)
	}
	sort.Strings(apps)
	for _, app := range apps {
		o := s.odd[app]
		if o.count == 0 || !o.reported.IsZero() && now.Sub(o.reported) < oddEvery {
			continue
		}
		s.Log.Warn("non-standard lines shipped", "app", app, "count", o.count, "first", o.example)
		o.count, o.example, o.reported = 0, "", now
	}
}
