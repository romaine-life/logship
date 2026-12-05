package logship

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCompare writes the Go package's answers over generated inputs into
// $CMP_DIR/go-logship.json, for the Rust crate to be checked against
// (rust/src/compare.rs): Config as home-sync writes it (json.MarshalIndent), Registered
// over generated folders of at-update records, and Expand. Without CMP_DIR it does
// nothing. README.md, Testing.
func TestCompare(t *testing.T) {
	dir := os.Getenv("CMP_DIR")
	if dir == "" {
		t.Skip("CMP_DIR not set")
	}
	for k, v := range cmpEnv {
		t.Setenv(k, v)
	}
	r := rand.New(rand.NewPCG(266, 93))
	type cfgCase struct {
		Config Config `json:"config"`
		Nil    bool   `json:"nil"`
		Text   string `json:"text"`
	}
	type regCase struct {
		Files []cmpFile `json:"files"`
		Got   []Source  `json:"got"`
	}
	out := struct {
		Env      map[string]string `json:"env"`
		Configs  []cfgCase         `json:"configs"`
		Folders  []regCase         `json:"folders"`
		Expanded [][2]string       `json:"expanded"`
	}{Env: cmpEnv}
	for range 600 {
		c := Config{PC: cmpWord(r), Share: cmpWord(r)}
		n := r.IntN(5) - 1
		for range n {
			c.Sources = append(c.Sources, Source{App: cmpWord(r), Path: cmpPath(r), ThirdParty: pick(r, []string{"", "", cmpWord(r)})})
		}
		if n == 0 {
			c.Sources = []Source{}
		}
		b, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		out.Configs = append(out.Configs, cfgCase{Config: c, Nil: c.Sources == nil, Text: string(b)})
	}
	for i := range 500 {
		files := cmpFolder(r, i)
		d := t.TempDir()
		for _, f := range files {
			p := filepath.Join(d, f.Name)
			if f.Dir {
				if err := os.MkdirAll(p, 0o755); err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err := os.WriteFile(p, []byte(f.Text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out.Folders = append(out.Folders, regCase{Files: files, Got: Registered(d)})
	}
	out.Folders = append(out.Folders, regCase{Got: Registered(filepath.Join(t.TempDir(), "missing"))})
	for range 300 {
		s := cmpPath(r)
		out.Expanded = append(out.Expanded, [2]string{s, Expand(s)})
	}
	for _, s := range []string{"", "%", "%%", "%LOGSHIP_CMP_A%%LOGSHIP_CMP_B%", "%LOGSHIP_CMP_A", "100%", "%LOGSHIP_CMP_NONE%", "a\x00%LOGSHIP_CMP_A%", "%logship_cmp_a%", "%LOGSHIP_CMP_LONG%"} {
		out.Expanded = append(out.Expanded, [2]string{s, Expand(s)})
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go-logship.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d configs, %d folders, %d expansions", len(out.Configs), len(out.Folders), len(out.Expanded))
}

// cmpEnv is set in both the Go and the Rust comparison's processes.
var cmpEnv = map[string]string{
	"LOGSHIP_CMP_A":    `C:\root`,
	"LOGSHIP_CMP_B":    "d é",
	"LOGSHIP_CMP_LONG": strings.Repeat("x", 600),
}

type cmpFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
	Dir  bool   `json:"dir,omitempty"`
}

func pick[T any](r *rand.Rand, xs []T) T { return xs[r.IntN(len(xs))] }

func cmpWord(r *rand.Rand) string {
	return pick(r, []string{"", "at-update", "strip-owner", "nelsonpc", `\\NelsonNAS\logs`, "a<b>&c", "日本", `quote"d`, "tab\tnl\n", "\u2028", "x"})
}

func cmpPath(r *rand.Rand) string {
	return pick(r, []string{"", `C:\x\*.log`, `%LOGSHIP_CMP_A%\at-update\runs.log`, `%LOGSHIP_CMP_B%\x.log`, `%LOGSHIP_CMP_NONE%\y.log`, `%LOGSHIP_CMP_A%%LOGSHIP_CMP_B%`, `%%`, `100%`, `%LOGSHIP_CMP_LONG%\z`, `C:\r\daemon.log`, `%logship_cmp_a%\lower`})
}

func cmpQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func cmpLog(r *rand.Rand) string {
	switch r.IntN(9) {
	case 0:
		return cmpQuote(cmpPath(r))
	case 1:
		return "null"
	case 2:
		return "7"
	case 3:
		return "[]"
	case 4:
		return `{"app":5,"path":` + cmpQuote(cmpPath(r)) + `}`
	case 5:
		return `{"PATH":` + cmpQuote(cmpPath(r)) + `,"App":` + cmpQuote(cmpWord(r)) + `}`
	default:
		parts := []string{}
		if r.IntN(3) > 0 {
			parts = append(parts, `"app":`+cmpQuote(cmpWord(r)))
		}
		if r.IntN(5) > 0 {
			parts = append(parts, `"path":`+cmpQuote(cmpPath(r)))
		}
		if r.IntN(3) == 0 {
			parts = append(parts, `"thirdParty":`+cmpQuote(cmpWord(r)))
		}
		if r.IntN(6) == 0 {
			parts = append(parts, `"extra":{"x":[1,2]}`)
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
}

func cmpFolder(r *rand.Rand, i int) []cmpFile {
	var files []cmpFile
	for j := range r.IntN(5) {
		name := pick(r, []string{fmt.Sprintf("app%d.json", j), fmt.Sprintf("App%d.JSON", j), fmt.Sprintf("n%d.txt", j), fmt.Sprintf("z%d.json", j), fmt.Sprintf(".h%d.json", j)})
		var text string
		switch r.IntN(10) {
		case 0:
			text = `{`
		case 1:
			text = `[]`
		case 2:
			files = append(files, cmpFile{Name: name, Dir: true})
			continue
		case 3:
			text = `{"app":` + cmpQuote(cmpWord(r)) + `,"logs":"one"}`
		case 4:
			text = `{"app":` + cmpQuote(cmpWord(r)) + `,"path":"C:\\mgba"}`
		default:
			logs := []string{}
			for range r.IntN(4) {
				logs = append(logs, cmpLog(r))
			}
			text = `{"app":` + cmpQuote(cmpWord(r)) + `,"repo":"r","logs":[` + strings.Join(logs, ",") + `]}`
			if r.IntN(8) == 0 {
				text += " junk"
			}
		}
		files = append(files, cmpFile{Name: name, Text: text})
	}
	_ = i
	return files
}
