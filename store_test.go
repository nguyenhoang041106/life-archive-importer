package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// everything is each file below dir with its contents.
func everything(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			all[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		all[rel] = string(b)
		return nil
	})
	return all
}

func (v *vault) undo() *Undone {
	v.t.Helper()
	u, err := Undo(v.dir, v.o.Folder)
	if err != nil {
		v.t.Fatal(err)
	}
	return u
}

func TestUndoOfTheFirstImportLeavesNoTrace(t *testing.T) {
	v := newVault(t)
	write(t, v.dir, "wiki/Home.md", "mine\r\n")
	before := everything(t, v.dir)
	v.load(talk("a", "Guitar", "2026-01-01 01:00", long), talk("b", "Two", "2026-02-01 01:00", "hi", "yo"))
	want(t, len(everything(t, v.dir)) > len(before)+5, true)
	want(t, v.undo().Kept, []string(nil))
	want(t, everything(t, v.dir), before)
	if _, err := Undo(v.dir, v.o.Folder); !errors.Is(err, errNothingToUndo) {
		t.Error(err)
	}
}

func TestUndoGoesBackStepByStep(t *testing.T) {
	v := newVault(t)
	state := func() map[string]string {
		m := everything(t, v.dir)
		for k := range m {
			if strings.Contains(k, filepath.Join(recordDir, "undo")) {
				delete(m, k)
			}
		}
		return m
	}
	v.load(talk("a", "Guitar", "2026-01-01 01:00", long))
	one, topics := state(), v.o.Topics
	v.o.Topics = nil
	v.load(talk("a", "Guitar", "2026-01-01 01:00", long, "more"), talk("n", "New", "2026-03-01 01:00", long))
	two := state()
	want(t, len(two) == len(one), false)
	v.load(talk("n", "New", "2026-03-01 01:00", long, "x"))
	v.undo()
	want(t, state(), two)
	v.undo()
	want(t, state(), one)
	v.o.Topics = topics
	want(t, states(v.plan(talk("a", "Guitar", "2026-01-01 01:00", long))), []string{"same"})
}

func TestUndoKeepsWhatWasWrittenByHandSince(t *testing.T) {
	v := newVault(t)
	a, b := "Chats/2026-01/2026-01-01 A.md", "Chats/2026-01/2026-01-01 B.md"
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	v.load(talk("a", "A", "2026-01-01 01:00", long, "more"), talk("b", "B", "2026-01-01 01:00", long))
	v.edit(a, func(s string) string { return s + "added below\n" })
	v.edit(b, func(s string) string { return s + "added below\n" })
	u := v.undo()
	want(t, u.Kept, []string{b})
	has(t, v.read(a), "added below")
	hasNot(t, v.read(a), "more")
	has(t, v.read(b), "added below")
}

func TestAnImportThatFailsIsTakenBack(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	before := everything(t, v.dir)
	n := 0
	err := v.plan(talk("a", "A", "2026-01-01 01:00", long, "more"), talk("b", "B", "2026-01-01 01:00", long)).Import(func(string) error {
		if n++; n == 3 {
			return errors.New("disk full")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "disk full") || !strings.Contains(err.Error(), "as it was") {
		t.Error(err)
	}
	want(t, everything(t, v.dir), before)
}

func TestAnImportCutOffHalfWayCanBeUndone(t *testing.T) {
	for stop := 1; stop <= 5; stop++ {
		v := newVault(t)
		v.load(talk("a", "A", "2026-01-01 01:00", long))
		before := everything(t, v.dir)
		p := v.plan(talk("a", "A", "2026-01-01 01:00", long, "more"), talk("b", "B", "2026-01-01 01:00", long))
		func() { // as if the computer went off
			defer func() { recover() }()
			n := 0
			p.Import(func(string) error {
				if n++; n == stop {
					panic("power")
				}
				return nil
			})
			t.Fatalf("only %d steps", n)
		}()
		r, err := LastImport(v.dir, v.o.Folder)
		if err != nil || r == nil || r.Finished {
			t.Fatalf("%+v %v", r, err)
		}
		if err := v.plan(talk("b", "B", "2026-01-01 01:00", long)).Import(nil); err == nil {
			t.Error("imported on top of an unfinished import")
		}
		v.undo()
		want(t, everything(t, v.dir), before)
	}
}

func TestImportStopsWhenANoteChangedAfterThePreview(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	p := v.plan(talk("a", "A", "2026-01-01 01:00", long, "more"))
	v.edit("Chats/2026-01/2026-01-01 A.md", func(s string) string { return s + "typed just now" })
	before := everything(t, v.dir)
	if err := p.Import(nil); err == nil || !strings.Contains(err.Error(), "2026-01-01 A.md") {
		t.Error(err)
	}
	want(t, everything(t, v.dir), before)

	p = v.plan(talk("n", "New", "2026-01-02 01:00", long))
	write(t, v.dir, "Life archive/Chats/2026-01/2026-01-02 New.md", "somebody else's")
	if err := p.Import(nil); err == nil {
		t.Error("wrote over a file that was not in the preview")
	}
	want(t, v.read("Chats/2026-01/2026-01-02 New.md"), "somebody else's")
}

func TestImportStaysInsideItsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	v, out := newVault(t), t.TempDir()
	os.Symlink(out, filepath.Join(v.dir, "Life archive"))
	if err := v.plan(talk("a", "A", "2026-01-01 01:00", long)).Import(nil); err == nil {
		t.Error("followed a link out of the vault")
	}
	l, _ := os.ReadDir(out)
	want(t, len(l), 0)
	v = newVault(t)
	os.MkdirAll(filepath.Join(v.dir, "Life archive"), 0o755)
	os.Symlink(out, filepath.Join(v.dir, "Life archive", "Chats"))
	if err := v.plan(talk("a", "A", "2026-01-01 01:00", long)).Import(nil); err == nil {
		t.Error("followed a link out of the archive")
	}
	l, _ = os.ReadDir(out)
	want(t, len(l), 0)
}

func TestOnlyTheLastImportsCanBeUndone(t *testing.T) {
	v := newVault(t)
	text := []string{long}
	for range 8 {
		text = append(text, "more")
		v.load(talk("a", "A", "2026-01-01 01:00", text...))
	}
	l, _ := os.ReadDir(filepath.Join(v.dir, "Life archive", recordDir, "undo"))
	want(t, len(l), 5)
}

func zipNames(t *testing.T, p string) map[string]string {
	t.Helper()
	z, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	m := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		m[f.Name] = string(b)
	}
	return m
}

func TestBackupHoldsTheWholeVault(t *testing.T) {
	v, to := newVault(t), filepath.Join(t.TempDir(), "Backups")
	write(t, v.dir, "wiki/Điện.md", "mine")
	write(t, v.dir, ".obsidian/app.json", "{}")
	write(t, v.dir, ".git/config", "big")
	os.MkdirAll(filepath.Join(v.dir, "empty"), 0o755)
	p, left, err := Backup(v.dir, to, time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC), nil)
	if err != nil {
		t.Fatal(err)
	}
	want(t, left, []string(nil))
	want(t, filepath.Base(p), filepath.Base(v.dir)+" 2026-12-31 090000.zip")
	want(t, zipNames(t, p), map[string]string{"wiki/Điện.md": "mine", ".obsidian/app.json": "{}", "empty/": "", "wiki/": "", ".obsidian/": ""})
	if _, _, err := Backup(v.dir, filepath.Join(v.dir, "b"), time.Now(), nil); err == nil {
		t.Error("made a backup inside the vault")
	}
	want(t, len(everything(t, v.dir)), 8)
}

func TestTheArchiveAsAZip(t *testing.T) {
	v, to := newVault(t), filepath.Join(t.TempDir(), "a.zip")
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	if err := ZipArchive(v.dir, v.o.Folder, to); err != nil {
		t.Fatal(err)
	}
	m := zipNames(t, to)
	want(t, m["Life archive/Chats/2026-01/2026-01-01 A.md"], v.read("Chats/2026-01/2026-01-01 A.md"))
	want(t, m["Life archive/.importer/record.json"] != "", true)
	for n := range m {
		hasNot(t, n, "undo")
	}
	// Unpacked into a vault, the archive goes on where it was.
	w := newVault(t)
	for n, s := range m {
		if !strings.HasSuffix(n, "/") {
			write(t, w.dir, n, s)
		}
	}
	want(t, len(w.plan(talk("a", "A", "2026-01-01 01:00", long)).Changes), 0)
}
