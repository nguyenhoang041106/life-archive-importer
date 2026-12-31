package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// theSamples are the JSON files of the made-up exports, by export and name.
func theSamples(t *testing.T) map[string]string {
	all := map[string]string{}
	zips, _ := filepath.Glob("samples/*.zip")
	for _, p := range zips {
		z, err := zip.OpenReader(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range z.File {
			if strings.HasSuffix(f.Name, ".json") {
				r, _ := f.Open()
				b, _ := io.ReadAll(r)
				r.Close()
				all[strings.TrimSuffix(filepath.Base(p), ".zip")+"/"+f.Name] = string(b)
			}
		}
		z.Close()
	}
	if len(all) < 8 {
		t.Fatal("the samples are gone")
	}
	return all
}

// odd values that a field may suddenly hold.
var odd = []any{nil, true, false, json.Number("0"), json.Number("-1"), json.Number("1e400"), json.Number("99999999999999999999"), json.Number("1.5"), "", " ", "\n\n",
	"[[Planted]]", "![[Planted]]", "#planted", "../../../planted", `..\..\planted`, "C:\\planted", "CON", "nul.txt", "a/b:c*d?\"<>|", "<script>alert(1)</script>", "<% tp.file %>",
	"---\ntags: [planted]\n---", "%% planted", "```\n[[Planted]]", "\x00\x01\x1b", "\u202e\u200b", "\ue200entity\ue202[1]\ue201", "2026-13-45", "0001-01-01T00:00:00Z",
	strings.Repeat("ế", 400), strings.Repeat("[", 300), "👩‍👩‍👧", "<!-- life-archive: x -->", []any{}, []any{nil}, []any{"a", json.Number("2"), []any{}}, map[string]any{}, map[string]any{"type": "new", "text": "x"}}

// spoil changes n places in a JSON value.
func spoil(r *rand.Rand, v any, n int) any {
	type place struct {
		m map[string]any
		l []any
		k string
		i int
	}
	var all []place
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, k := range sortedKeys(v) {
				all = append(all, place{m: v, k: k})
				walk(v[k])
			}
		case []any:
			for i := range v {
				all = append(all, place{l: v, i: i})
				walk(v[i])
			}
		}
	}
	walk(v)
	for ; n > 0 && len(all) > 0; n-- {
		p := all[r.Intn(len(all))]
		with := odd[r.Intn(len(odd))]
		switch {
		case p.m == nil:
			p.l[p.i] = with
		case r.Intn(4) == 0:
			delete(p.m, p.k)
		case r.Intn(6) == 0:
			p.m[p.k+"_new"] = with
		default:
			p.m[p.k] = with
		}
	}
	return v
}

var (
	anyLink  = regexp.MustCompile(`(^|[^\\])\[\[([^\]|\\]*)`)
	badNames = regexp.MustCompile(`(?i)[<>:"|?*\\\x00-\x1f]|[. ](/|$)|(^|/)(con|nul|aux|prn|com\d|lpt\d)(\.|/|$)`)
)

// TestSpoiledExports reads exports in which values are gone, odd or hostile, and
// files that are cut off or damaged. LAI_ROUNDS and LAI_SEED ask for more.
func TestSpoiledExports(t *testing.T) {
	rounds, _ := strconv.Atoi(os.Getenv("LAI_ROUNDS"))
	seed, _ := strconv.ParseInt(os.Getenv("LAI_SEED"), 10, 64)
	if rounds == 0 {
		rounds = 60
	}
	samples := theSamples(t)
	names := sortedKeys(samples)
	for i := 0; i < rounds && !t.Failed(); i++ {
		r := rand.New(rand.NewSource(seed + int64(i)))
		exports := t.TempDir()
		for _, n := range names {
			s := samples[n]
			switch r.Intn(5) {
			case 0: // damaged bytes
				b := []byte(s)
				for k := r.Intn(4); k >= 0; k-- {
					switch at := r.Intn(len(b)); r.Intn(3) {
					case 0:
						b[at] = byte(r.Intn(256))
					case 1:
						b = b[:at+1]
					case 2:
						b = append(b[:at], b[min(len(b)-1, at+r.Intn(200)):]...)
					}
				}
				s = string(b)
			case 1:
			default:
				d := json.NewDecoder(strings.NewReader(s))
				d.UseNumber()
				var v any
				if d.Decode(&v) != nil {
					t.Fatal(n)
				}
				b, _ := json.Marshal(spoil(r, v, 1<<r.Intn(7)))
				s = string(b)
			}
			write(t, exports, n, s)
		}
		v := newVault(t)
		write(t, v.dir, "Mine.md", "mine")
		before := everything(t, v.dir)
		start := time.Now()
		f, err := Scan(Where{Exports: exports, Zone: time.FixedZone("", ha*60)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range f.Chats {
			c.Ask = false
		}
		p := v.load(f.Chats...)
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("round %d took %v", i, d)
		}
		there := map[string]bool{}
		for _, n := range v.files() {
			there[strings.TrimSuffix(path.Base(n), ".md")] = true
			if badNames.MatchString(n) || len(path.Base(n)) > 200 {
				t.Errorf("round %d: the name %q", i, n)
			}
		}
		for _, n := range v.files() {
			if !strings.HasSuffix(n, ".md") || n == "Mine.md" {
				continue
			}
			s := v.read(n)
			if !utf8.ValidString(s) || strings.ContainsAny(s, "\x00\x01\x1b") {
				t.Errorf("round %d: %s holds bytes that are no text", i, n)
			}
			for _, m := range anyLink.FindAllStringSubmatch(noCode(s), -1) {
				if !there[path.Base(m[2])] {
					t.Errorf("round %d: %s links to %q", i, n, m[2])
				}
			}
		}
		if p = v.plan(f.Chats...); len(p.Changes) > 0 {
			t.Errorf("round %d: the second import changes %d files, such as %s", i, len(p.Changes), p.Changes[0].Path)
		}
		v.undo()
		if got := everything(t, v.dir); fmt.Sprint(got) != fmt.Sprint(before) {
			t.Errorf("round %d: undo left something", i)
		}
	}
}

// noCode takes code blocks and code in a line out.
func noCode(s string) string {
	var out []string
	marks := ""
	for _, l := range strings.Split(s, "\n") {
		in := strings.TrimLeft(l, "> \t")
		if m := fenceOpen.FindStringSubmatch(in); marks == "" && m != nil {
			marks = m[1]
		} else if marks != "" {
			if strings.HasPrefix(in, marks) {
				marks = ""
			}
		} else {
			out = append(out, regexp.MustCompile("`[^`]*`").ReplaceAllString(l, ""))
		}
	}
	return strings.Join(out, "\n")
}

// A ZIP of which the download stopped, or with damaged bytes, is reported and
// never stops the rest.
func TestSpoiledZips(t *testing.T) {
	good, err := os.ReadFile("samples/claude export December.zip")
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewSource(3))
	for i := 0; i < 60; i++ {
		b := bytes.Clone(good)
		if i%2 == 0 {
			b = b[:r.Intn(len(b))]
		} else {
			for k := 0; k < 5; k++ {
				b[r.Intn(len(b))] ^= byte(1 + r.Intn(255))
			}
		}
		dir := t.TempDir()
		write(t, dir, "a.zip", string(b))
		write(t, dir, "conversations.json", "["+cchat("x", "Good", "2026-01-01", "hello", "yes")+"]")
		f := scan(t, dir)
		if !strings.Contains(strings.Join(titles(f), "\n"), "Good") {
			t.Fatal(i, titles(f))
		}
		if i%2 == 0 && len(f.Files) < 2 {
			t.Errorf("%d: nothing is said about the ZIP", i)
		}
	}
}
