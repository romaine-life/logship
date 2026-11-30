package logship

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/sys/windows"
)

// Registered is the logs every installed app declares (AHT-231): each app's record in
// at-update's registered folder (%LOCALAPPDATA%\at-update\registered\<app>.json), whose
// logs name the app their lines go by (the app's own by default), with each %VAR% in
// their paths expanded. A record that can't be read is skipped; the next change to the
// folder reads it again.
func Registered(dir string) []Source {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	var out []Source
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var rec struct {
			App  string      `json:"app"`
			Logs []recordLog `json:"logs"`
		}
		if json.Unmarshal(b, &rec) != nil {
			continue
		}
		for _, l := range rec.Logs {
			app := l.App
			if app == "" {
				app = rec.App
			}
			if app == "" || l.Path == "" {
				continue
			}
			out = append(out, Source{App: app, Path: Expand(l.Path), ThirdParty: l.ThirdParty})
		}
	}
	return out
}

// recordLog is one log in at-update's record: an object, or its path alone in a record
// written before logs had names.
type recordLog struct {
	App        string `json:"app"`
	Path       string `json:"path"`
	ThirdParty string `json:"thirdParty"`
}

func (l *recordLog) UnmarshalJSON(b []byte) error {
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '"' {
		*l = recordLog{}
		return json.Unmarshal(b, &l.Path)
	}
	type plain recordLog
	return json.Unmarshal(b, (*plain)(l))
}

// Merge is the lists' sources in order, each file or pattern once: a path a list
// already named, compared by its long name and case-insensitively (%TEMP% may expand to
// an 8.3 short name), is dropped, so no file ships twice.
func Merge(lists ...[]Source) []Source {
	seen := map[string]bool{}
	var out []Source
	for _, list := range lists {
		for _, s := range list {
			key := pathKey(s.Path)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, s)
		}
	}
	return out
}

func pathKey(p string) string {
	dir, name := filepath.Split(p)
	return strings.ToLower(filepath.Join(LongPath(filepath.Clean(dir)), name))
}

// Expand is s with each %VAR% replaced by this process's environment, as Windows
// expands it.
func Expand(s string) string {
	src, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return s
	}
	n, err := windows.ExpandEnvironmentStrings(src, nil, 0)
	if err != nil || n == 0 {
		return s
	}
	out := make([]uint16, n)
	if _, err := windows.ExpandEnvironmentStrings(src, &out[0], n); err != nil {
		return s
	}
	return windows.UTF16ToString(out)
}

// LongPath is path with each 8.3 short name in it written long, or path when it
// doesn't exist.
func LongPath(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetLongPathName(p, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 {
			return path
		}
		if int(n) < len(buf) {
			return windows.UTF16ToString(buf[:n])
		}
		buf = make([]uint16, n)
	}
}
