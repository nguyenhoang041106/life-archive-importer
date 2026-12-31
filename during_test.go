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

// importing carries out the plan and calls act just before the program gets to
// the note called name.
func importing(p *Plan, name string, act func()) error {
	return p.Import(func(at string) error {
		if at == name {
			act()
		}
		return nil
	})
}

func TestANoteSavedWhileTheImportRunsIsNotOverwritten(t *testing.T) {
	a, b := "Chats/2026-01/2026-01-01 A.md", "Chats/2026-01/2026-01-01 B.md"
	for _, how := range []func(string) string{
		func(s string) string { return s + "typed just now\n" },
		func(s string) string { return strings.Replace(s, "# B", "# My B", 1) },
		func(s string) string { return strings.ReplaceAll(s+"typed just now\n", "\n", "\r\n") },
	} {
		v := newVault(t)
		v.load(talk("a", "A", "2026-01-01 01:00", long), talk("b", "B", "2026-01-01 01:00", long))
		var before map[string]string
		p := v.plan(talk("a", "A", "2026-01-01 01:00", long, "more"), talk("b", "B", "2026-01-01 01:00", long, "more"))
		first := v.read(a)
		err := importing(p, b, func() {
			if v.read(a) == first {
				t.Fatal("nothing was written yet")
			}
			v.edit(b, how)
			before = everything(t, filepath.Join(v.dir, "Life archive", "Chats"))
		})
		if err == nil || !strings.Contains(err.Error(), "2026-01-01 B.md") {
			t.Fatal(err)
		}
		before["2026-01/2026-01-01 A.md"] = first
		want(t, everything(t, filepath.Join(v.dir, "Life archive", "Chats")), before)
		if _, err := os.Stat(filepath.Join(v.dir, "Life archive", undoDir, "run-2")); err == nil {
			t.Error("the import was not taken back whole")
		}
	}
}

func TestANoteSavedWhileTheImportRunsIsNotRemoved(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "Guitar", "2026-01-01 01:00", long))
	v.o.Topics = nil
	name := "Topics/Archive topic Music.md"
	if err := importing(v.plan(talk("a", "Guitar", "2026-01-01 01:00", long)), name, func() {
		v.edit(name, func(s string) string { return s + "typed just now\n" })
	}); err == nil {
		t.Error("removed a note that had just been saved")
	}
	has(t, v.read(name), "typed just now")
}

func TestAFileThatAppearsWhileTheImportRunsStays(t *testing.T) {
	v := newVault(t)
	name := "Chats/2026-01/2026-01-01 A.md"
	if err := importing(v.plan(talk("a", "A", "2026-01-01 01:00", long)), name, func() {
		write(t, v.dir, "Life archive/"+name, "somebody else's")
	}); err == nil {
		t.Error("wrote over a file that was not in the preview")
	}
	want(t, v.files(), []string{name})
	want(t, v.read(name), "somebody else's")
}

func TestAPictureThatAppearsWhileTheImportRunsStays(t *testing.T) {
	v := newVault(t)
	v.o.CopyPhotos = true
	pics := t.TempDir()
	write(t, pics, "IMG_20260102_101010.jpg", "one")
	write(t, pics, "IMG_20260103_101010.jpg", "two")
	f, err := Scan(Where{Exports: t.TempDir(), Photos: pics, Zone: time.UTC}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := v.plan(f.Chats...)
	var copies []string
	for _, c := range p.Changes {
		if c.From != nil {
			copies = append(copies, c.Path)
		}
	}
	want(t, len(copies), 2)
	if err := importing(p, copies[1], func() { write(t, v.dir, "Life archive/"+copies[1], "somebody else's") }); err == nil {
		t.Error("wrote over a file that was not in the preview")
	}
	want(t, v.files(), []string{copies[1]})
	want(t, v.read(copies[1]), "somebody else's")
}

// slow is a source during which something happens.
type slow struct {
	io.Reader
	act func()
}

func (s *slow) Read(b []byte) (int, error) {
	n, err := s.Reader.Read(b)
	if err == io.EOF && s.act != nil {
		s.act()
		s.act = nil
	}
	return n, err
}

func TestTheLastLookIsRightBeforeTheFileIsReplaced(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.md", "old")
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	old := "old"
	err = putFrom(r, "a.md", &slow{strings.NewReader("new"), func() { write(t, dir, "a.md", "mine") }}, false, still(r, "a.md", &old))
	var changed *changedError
	if !errors.As(err, &changed) {
		t.Error(err)
	}
	want(t, everything(t, dir), map[string]string{"./": "", "a.md": "mine"})
}

func TestAnUndoCutOffAtItsVeryEndCanBeStartedAgain(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	before := everything(t, v.dir)
	v.load(talk("a", "A", "2026-01-01 01:00", long, "more"))
	journal := filepath.Join(v.dir, "Life archive", undoDir, "run-2", "journal.json")
	b, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	v.undo()
	// The notes are as they were, but only a part of the undo record is gone.
	write(t, filepath.Dir(journal), "journal.json", strings.Replace(string(b), `"finished":true`, `"finished":false`, 1))
	v.undo()
	want(t, everything(t, v.dir), before)
}

func TestTheCopyToShareLeavesOutPrivateNotesThatWereMoved(t *testing.T) {
	v := newVault(t)
	write(t, v.dir, "Life archive/Chats/My own.md", "mine")
	v.load(talk("a", "A", "2026-01-01 01:00", long), chatted("7", "Lan Phạm", "2026-01-03 08:15 You: "+long))
	moved := 0
	for _, n := range v.files() {
		if strings.HasPrefix(n, "Private/") {
			moved++
			from, to := filepath.Join(v.dir, "Life archive", n), filepath.Join(v.dir, "Life archive", "Chats", filepath.Base(n))
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
	}
	want(t, moved > 3, true)
	to := filepath.Join(t.TempDir(), "s.zip")
	if err := ZipToShare(v.dir, "Life archive", to); err != nil {
		t.Fatal(err)
	}
	m := zipNames(t, to)
	want(t, m["Life archive/Chats/My own.md"], "mine")
	want(t, m["Life archive/Chats/2026-01/2026-01-01 A.md"] != "", true)
	for n, s := range m {
		hasNot(t, n+s, "Lan")
		hasNot(t, n, "Private")
	}
}

func TestBackupFollowsLinksToFilesAndNamesWhatItLeavesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	v, out := newVault(t), t.TempDir()
	write(t, v.dir, "a.md", "a")
	write(t, out, "far.md", "far")
	write(t, out, "folder/x.md", "x")
	os.Symlink(filepath.Join(out, "far.md"), filepath.Join(v.dir, "link.md"))
	os.Symlink(filepath.Join(out, "folder"), filepath.Join(v.dir, "linked folder"))
	os.Symlink(filepath.Join(out, "nothing"), filepath.Join(v.dir, "broken.md"))
	p, left, err := Backup(v.dir, t.TempDir(), time.Now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want(t, zipNames(t, p), map[string]string{"a.md": "a", "link.md": "far"})
	want(t, left, []string{"broken.md", "linked folder"})
}

func TestNoUnfinishedFileGoesIntoAZip(t *testing.T) {
	v, to := newVault(t), filepath.Join(t.TempDir(), "a.zip")
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	write(t, v.dir, "Life archive/Chats/"+unfinished, "half")
	if err := ZipArchive(v.dir, v.o.Folder, to); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(to)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		hasNot(t, f.Name, unfinished)
	}
}

func TestWithin(t *testing.T) {
	for _, x := range []struct {
		rel, folder string
		fold        bool
		out         string
		ok          bool
	}{
		{"Life archive/a/B.md", "Life archive", false, "a/B.md", true},
		{"life archive/a/B.md", "Life archive", false, "", false},
		{"life archive/a/B.md", "Life archive", true, "a/B.md", true},
		{"ĐIỆN/a.md", "Điện", true, "a.md", true},
		{"Life archives/a.md", "Life archive", true, "", false},
		{"Life archive.md", "Life archive", true, "", false},
	} {
		out, ok := within(x.rel, x.folder, x.fold)
		want(t, out, x.out)
		want(t, ok, x.ok)
	}
}

// An editor may have opened the note before the import replaced it, and write a
// moment later. Its words then go to the old file, which has no name any more.
func TestWordsWrittenToTheReplacedFileAreNotLost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file is not replaced there")
	}
	a, b := "Chats/2026-01/2026-01-01 A.md", "Chats/2026-01/2026-01-01 B.md"
	topic := "Topics/Archive topic Music.md"
	for _, name := range []string{a, topic} {
		v := newVault(t)
		v.load(talk("a", "A", "2026-01-01 01:00", long), talk("b", "B", "2026-01-01 01:00", long), talk("g", "Guitar", "2026-01-01 01:00", long))
		before := everything(t, v.dir)
		v.o.Topics = nil // takes the note of the topic away
		p := v.plan(talk("a", "A", "2026-01-01 01:00", long, "more"), talk("b", "B", "2026-01-01 01:00", long, "more"), talk("g", "Guitar", "2026-01-01 01:00", long))
		f, err := os.OpenFile(filepath.Join(v.dir, "Life archive", name), os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := importing(p, recordPath, func() { f.WriteString("typed just now\n") }); err == nil || !strings.Contains(err.Error(), filepath.Base(name)) {
			t.Error(err)
		}
		f.WriteString("and more\n")
		f.Close()
		before["Life archive/"+name] += "typed just now\nand more\n"
		want(t, everything(t, v.dir), before)
		want(t, v.read(b), before["Life archive/"+b])
	}
}

func TestAnImportThatWentWellKeepsNoSecondNameOfAFile(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	v.load(talk("a", "A", "2026-01-01 01:00", long, "more"))
	for n := range everything(t, v.dir) {
		hasNot(t, n, held)
	}
}

func TestAFileThatCannotBeWrittenIsNamed(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", long))
	before := everything(t, v.dir)
	p := v.plan(talk("a", "A", "2026-01-01 01:00", long), talk("b", "B", "2026-02-01 01:00", long))
	new := "Chats/2026-02/2026-02-01 B.md"
	err := importing(p, new, func() { write(t, v.dir, "Life archive/Chats/2026-02", "a file where the folder should be") })
	if err == nil {
		t.Fatal("no error")
	}
	has(t, err.Error(), new+" cannot be written (", "Another program may have it open", "Everything is as it was before the import")
	os.Remove(filepath.Join(v.dir, "Life archive/Chats/2026-02"))
	want(t, everything(t, v.dir), before)
}
