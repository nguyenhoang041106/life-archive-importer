package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const undoDir = recordDir + "/undo"

const keepUndo = 5

const unfinished = ".writing.tmp"

// held is the end of a second name that a file keeps while an import replaces or
// removes it. What an editor writes to the old file at that moment is not lost.
const held = ".held"

// part is the end of the name of a ZIP that is being written.
const part = ".part"

var errHalfWay = errors.New("the last import stopped half way. Undo it first, then make the preview again")

var errNothingToUndo = errors.New("there is no import to undo")

// journal is written before an import changes anything. With the copies next to
// it, it is enough to take the import back at any point.
type journal struct {
	Finished bool   `json:"finished"`
	Files    []step `json:"files"`
}

type step struct {
	Path   string `json:"path"`
	Old    string `json:"old,omitempty"` // name of the copy of what was there
	OldSum string `json:"old_sum,omitempty"`
	Sum    string `json:"sum,omitempty"`   // of what the import writes; empty when it removes
	Photo  bool   `json:"photo,omitempty"` // a copy of a photo; its sum is known once the import is done
}

// Import is one import that can be undone.
type Import struct {
	Name     string
	Finished bool
	Notes    int
}

type Undone struct {
	Removed, Restored int
	Kept              []string // notes that were changed since and stay
}

// sum does not see line ends, which Git and Obsidian Sync may change.
func sum(s string) string {
	h := sha256.Sum256([]byte(strings.ReplaceAll(s, "\r\n", "\n")))
	return hex.EncodeToString(h[:])
}

// openArchive gives access to the archive folder and to nothing outside it, not
// even through links.
func openArchive(root, folder string, create bool) (*os.Root, error) {
	folder, err := CleanFolder(folder)
	if err != nil {
		return nil, err
	}
	own := filepath.Join(root, filepath.FromSlash(folder))
	if create {
		if err := os.MkdirAll(own, 0o755); err != nil {
			return nil, err
		}
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	got, err := filepath.EvalSymlinks(own)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(got, filepath.Join(real, filepath.FromSlash(folder))) {
		return nil, fmt.Errorf("the folder %s is a link to another place, so nothing was written", folder)
	}
	return os.OpenRoot(own)
}

// changedError says that somebody saved, removed or added a file at the moment
// in which the program was going to write it.
type changedError struct{ name string }

func (e *changedError) Error() string { return e.name + " was changed at the same moment" }

// still makes a check that a file holds what is expected, or that there is none
// when old is nil.
func still(r *os.Root, name string, old *string) func() error {
	return func() error {
		if old == nil {
			if _, err := r.Lstat(name); err == nil {
				return &changedError{name}
			} else if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		}
		now, here, err := get(r, name)
		if err != nil {
			return err
		}
		if !here || now != *old {
			return &changedError{name}
		}
		return nil
	}
}

// patiently does something to a file after a last check. Obsidian, a virus
// scanner or a sync program may hold the file for a moment, so it tries again.
func patiently(ready, do func() error) error {
	for try := 0; ; try++ {
		err := ready()
		if err == nil {
			err = do()
		}
		var changed *changedError
		if err == nil || try == 5 || errors.As(err, &changed) {
			return err
		}
		time.Sleep(time.Duration(20<<try) * time.Millisecond)
	}
}

func always() error { return nil }

// put writes a file whole or not at all, if the check is fine right before.
func put(r *os.Root, name, text string, sync bool, ready func() error) error {
	return putFrom(r, name, strings.NewReader(text), sync, ready)
}

func putFrom(r *os.Root, name string, from io.Reader, sync bool, ready func() error) error {
	if err := r.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	tmp := path.Join(path.Dir(name), unfinished)
	f, err := r.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, from)
	if err == nil && sync {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = patiently(ready, func() error { return r.Rename(tmp, name) })
	}
	if err != nil {
		r.Remove(tmp)
	}
	return err
}

func get(r *os.Root, name string) (string, bool, error) {
	b, err := r.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(b), err == nil, err
}

func imports(r *os.Root) ([]string, error) {
	d, err := r.Open(undoDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer d.Close()
	l, err := d.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range l {
		// A folder without a journal comes from an import that never got to its
		// first change.
		if _, err := r.Stat(path.Join(undoDir, e.Name(), "journal.json")); err != nil {
			if err := r.RemoveAll(path.Join(undoDir, e.Name())); err != nil {
				return nil, err
			}
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names, nil
}

func readJournal(r *os.Root, name string) (*journal, error) {
	var j journal
	b, err := r.ReadFile(path.Join(undoDir, name, "journal.json"))
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	if err != nil {
		return nil, fmt.Errorf("the undo record of the last import cannot be read (%w). To go on without undo, delete the folder %s in the archive folder", err, path.Join(undoDir, name))
	}
	return &j, nil
}

func writeJournal(r *os.Root, name string, j *journal) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return put(r, path.Join(undoDir, name, "journal.json"), string(b), true, always)
}

// LastImport tells what Undo would take back. It is nil when there is nothing.
func LastImport(root, folder string) (*Import, error) {
	r, err := openArchive(root, folder, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer r.Close()
	names, err := imports(r)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	name := names[len(names)-1]
	j, err := readJournal(r, name)
	if err != nil {
		return nil, err
	}
	n := 0
	for _, s := range j.Files {
		if s.Path != recordPath {
			n++
		}
	}
	return &Import{name, j.Finished, n}, nil
}

// Import carries out the plan. When a step fails, everything is put back.
func (p *Plan) Import(each func(string) error) error {
	if each == nil {
		each = func(string) error { return nil }
	}
	if len(p.Changes) == 0 {
		return nil
	}
	if last, err := LastImport(p.Root, p.Folder); err != nil {
		return err
	} else if last != nil && !last.Finished {
		return errHalfWay
	}
	r, err := openArchive(p.Root, p.Folder, true)
	if err != nil {
		return err
	}
	err = p.begin(r, each)
	r.Close()
	tidy(p.Root, p.Folder)
	return err
}

func (p *Plan) begin(r *os.Root, each func(string) error) error {
	for _, c := range p.Changes {
		if c.From != nil {
			if _, err := r.Lstat(c.Path); !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s was added after the preview was made. Nothing was written. Make the preview again", c.Path)
			}
			continue
		}
		now, here, err := get(r, c.Path)
		if err != nil {
			return err
		}
		if here != (c.Old != nil) || here && now != *c.Old {
			return fmt.Errorf("%s changed after the preview was made. Nothing was written. Make the preview again", c.Path)
		}
	}
	names, err := imports(r)
	if err != nil {
		return err
	}
	name := firstOf(p.day, "import")
	for n := 2; ; n++ {
		if _, err := r.Stat(path.Join(undoDir, name)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		name = fmt.Sprintf("%s-%d", firstOf(p.day, "import"), n)
	}
	j := &journal{}
	for i, c := range p.Changes {
		s := step{Path: c.Path, Photo: c.From != nil}
		if !c.Remove && !s.Photo {
			s.Sum = sum(c.Text)
		}
		if c.Old != nil {
			s.Old, s.OldSum = fmt.Sprintf("%05d.txt", i), sum(*c.Old)
			if err := put(r, path.Join(undoDir, name, s.Old), *c.Old, false, always); err != nil {
				r.RemoveAll(path.Join(undoDir, name))
				return err
			}
		}
		j.Files = append(j.Files, s)
	}
	if err := writeJournal(r, name, j); err != nil {
		r.RemoveAll(path.Join(undoDir, name))
		return err
	}
	at := 0
	err = func() error {
		for i, c := range p.Changes {
			at = i
			if err := each(c.Path); err != nil {
				return err
			}
			// Somebody may have saved the note since the first look at it.
			ready := still(r, c.Path, c.Old)
			if c.Old != nil {
				r.Link(c.Path, path.Join(undoDir, name, j.Files[i].Old+held)) // not every disk can do this
			}
			var err error
			switch {
			case c.From != nil:
				j.Files[i].Sum, err = copyPhoto(r, c, ready)
			case c.Remove:
				err = patiently(ready, func() error { return r.Remove(c.Path) })
			default:
				err = put(r, c.Path, c.Text, c.Path == recordPath, ready)
			}
			if err != nil {
				return inPlainWords(c.Path, err)
			}
		}
		at = len(p.Changes)
		for i, c := range p.Changes {
			if c.Old == nil {
				continue
			}
			if late, here, err := get(r, path.Join(undoDir, name, j.Files[i].Old+held)); err == nil && here && late != *c.Old {
				return &changedError{c.Path}
			}
		}
		for _, s := range j.Files {
			if s.Old != "" {
				r.Remove(path.Join(undoDir, name, s.Old+held))
			}
		}
		j.Finished = true
		return writeJournal(r, name, j)
	}()
	if err != nil {
		// The step that failed left its file alone, and so did those after it.
		j.Files, j.Finished = j.Files[:at], false
		u, e := takeBack(r, name, j)
		if e != nil {
			return fmt.Errorf("the import failed (%w) and could not be taken back yet (%v). Use Undo", err, e)
		}
		after := "Everything is as it was before the import"
		if len(u.Kept) > 0 {
			after += ", apart from what was changed meanwhile: " + strings.Join(u.Kept, ", ")
		}
		var changed *changedError
		if errors.As(err, &changed) {
			return fmt.Errorf("%s was changed while the import ran, so the import stopped. %s. Your change is safe. Make the preview again", changed.name, after)
		}
		return fmt.Errorf("the import failed: %w. %s", err, after)
	}
	for ; len(names) >= keepUndo; names = names[1:] {
		forget(r, names[0])
	}
	return nil
}

// inPlainWords says what an error of the disk means for the reader.
func inPlainWords(name string, err error) error {
	why := err
	switch e := err.(type) {
	case *fs.PathError:
		why = e.Err
	case *os.LinkError:
		why = e.Err
	default:
		return err
	}
	return fmt.Errorf("%s cannot be written (%w). Another program may have it open, or the disk may be full", name, why)
}

// forget removes what is needed to undo an import, the journal first. Without it
// the rest counts for nothing, so this may be cut off anywhere.
func forget(r *os.Root, name string) error {
	if err := r.Remove(path.Join(undoDir, name, "journal.json")); err != nil {
		return err
	}
	return r.RemoveAll(path.Join(undoDir, name))
}

// copyPhoto returns the check sum of the bytes it wrote.
func copyPhoto(r *os.Root, c Change, ready func() error) (string, error) {
	in, err := c.From.Open()
	if err != nil {
		return "", fmt.Errorf("the photo %s cannot be read: %w", c.From.place(), err)
	}
	defer in.Close()
	h := sha256.New()
	if err := putFrom(r, c.Path, io.TeeReader(in, h), false, ready); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func undoPhoto(r *os.Root, s step, u *Undone) error {
	f, err := r.Open(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return err
	}
	if s.Sum != "" && hex.EncodeToString(h.Sum(nil)) != s.Sum {
		u.Kept = append(u.Kept, s.Path)
		return nil
	}
	u.Removed++
	return r.Remove(s.Path)
}

// Undo takes back the last import, finished or not. Text written by hand since
// then is kept.
func Undo(root, folder string) (*Undone, error) {
	r, err := openArchive(root, folder, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNothingToUndo
	}
	if err != nil {
		return nil, err
	}
	u, err := undo(r)
	r.Close()
	if err == nil {
		tidy(root, folder)
	}
	return u, err
}

func undo(r *os.Root) (*Undone, error) {
	names, err := imports(r)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errNothingToUndo
	}
	name := names[len(names)-1]
	j, err := readJournal(r, name)
	if err != nil {
		return nil, err
	}
	// From now on the import counts as unfinished, so that an undo that is cut
	// off can be started again.
	if j.Finished {
		j.Finished = false
		if err := writeJournal(r, name, j); err != nil {
			return nil, err
		}
	}
	return takeBack(r, name, j)
}

func takeBack(r *os.Root, name string, j *journal) (*Undone, error) {
	u := &Undone{}
	for _, s := range j.Files {
		r.Remove(path.Join(path.Dir(s.Path), unfinished))
		if s.Photo {
			if err := undoPhoto(r, s, u); err != nil {
				return nil, err
			}
			continue
		}
		var err error
		var changed *changedError
		for range 10 {
			// A note that is saved at this very moment is looked at once more.
			if err = undoNote(r, name, s, u); !errors.As(err, &changed) {
				break
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return u, forget(r, name)
}

func undoNote(r *os.Root, name string, s step, u *Undone) error {
	now, here, err := get(r, s.Path)
	if err != nil {
		return err
	}
	if here && s.OldSum != "" && sum(now) == s.OldSum || !here && s.Old == "" {
		return nil // this step was never reached, or is undone already
	}
	old := ""
	if s.Old != "" {
		b, err := r.ReadFile(path.Join(undoDir, name, s.Old))
		if err != nil {
			return err
		}
		old = string(b)
	}
	if here && s.Path != recordPath && sum(now) != s.Sum {
		// Changed by hand. Notes below the mark can be carried over.
		a, ok := takeApart(now)
		b, was := takeApart(old)
		if s.Old == "" || !ok || !was || a.touched {
			u.Kept = append(u.Kept, s.Path)
			return nil
		}
		if old = withMark(b.key, b.body, a.own); sum(old) == sum(now) {
			return nil
		}
	}
	have := &now
	if !here {
		have = nil
	}
	ready := still(r, s.Path, have)
	if first := path.Join(undoDir, name, s.Old+held); s.Old != "" && (!here || sum(now) == s.Sum) {
		if _, err := r.Lstat(first); err == nil { // the old file itself, with what was written to it since
			u.Restored++
			return patiently(ready, func() error { return r.Rename(first, s.Path) })
		}
	}
	if s.Old == "" {
		if err := patiently(ready, func() error { return r.Remove(s.Path) }); err != nil {
			return err
		}
		u.Removed++
		return nil
	}
	if err := put(r, s.Path, old, s.Path == recordPath, ready); err != nil {
		return err
	}
	u.Restored++
	return nil
}

// tidy removes folders of the archive that are left empty, and the archive
// folder itself when nothing is in it.
func tidy(root, folder string) {
	own := filepath.Join(root, filepath.FromSlash(folder))
	var dirs []string
	for _, d := range []string{"Chats", "Months", "Topics", privateDir, recordDir} {
		filepath.WalkDir(filepath.Join(own, d), func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.IsDir() {
				dirs = append(dirs, p)
			}
			return nil
		})
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		os.Remove(dirs[i]) // fails on a folder with anything in it
	}
	os.Remove(own)
}

func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Backup copies the vault into a ZIP below to and reads the ZIP once more to be
// sure of it. Git's own folder is left out. It names what it could not copy, such
// as links to other folders.
func Backup(vault, to string, now time.Time, each func(string)) (string, []string, error) {
	if inside(vault, to) {
		return "", nil, errors.New("the backup cannot be kept inside the vault itself. Move this program out of the vault")
	}
	name := filepath.Join(to, filepath.Base(vault)+" "+now.Format("2006-01-02 150405")+".zip")
	left, err := zipFolder(vault, name, "", func(rel string) bool { return rel == ".git" }, each, nil)
	return name, left, err
}

// ZipArchive packs the archive folder, without the copies kept for undo.
func ZipArchive(root, folder, to string) error {
	_, err := zipFolder(filepath.Join(root, filepath.FromSlash(folder)), to, path.Base(folder)+"/", func(rel string) bool {
		return rel == undoDir || path.Base(rel) == unfinished
	}, nil, nil)
	return err
}

// ZipToShare packs the archive without the private folder and without the
// record, which knows its names too.
func ZipToShare(root, folder, to string) error {
	_, err := zipFolder(filepath.Join(root, filepath.FromSlash(folder)), to, path.Base(folder)+"/", func(rel string) bool {
		return strings.EqualFold(rel, privateDir) || rel == recordDir || path.Base(rel) == unfinished
	}, nil, func(text []byte) ([]byte, bool) {
		// A private note may have been moved to another folder.
		if p, ok := takeApart(string(text)); ok && !openKey.MatchString(p.key) {
			return nil, false
		}
		return privateLine.ReplaceAll(text, nil), true
	})
	return err
}

// The keys of the notes that say nothing private.
var openKey = regexp.MustCompile(`^(home|month|topic|Claude|ChatGPT):`)

// The line in a home or month note that leads into the private area.
var privateLine = regexp.MustCompile(`(?m)^Private area: \[\[[^\]\n]*\]\]\r?\n(\r?\n)?`)

func zipFolder(dir, to, prefix string, skip func(string) bool, each func(string), note func([]byte) ([]byte, bool)) (left []string, err error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return nil, err
	}
	tmp := to + part
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	defer func() {
		f.Close()
		if err != nil {
			os.Remove(tmp)
		}
	}()
	z := zip.NewWriter(f)
	files := 0
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skip(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !d.IsDir() && !info.Mode().IsRegular() {
			// A link to a file, or a file that OneDrive keeps in its own way.
			if info, err = os.Stat(p); err != nil || !info.Mode().IsRegular() {
				left = append(left, rel)
				return nil
			}
		}
		var in io.Reader
		if !d.IsDir() {
			if each != nil {
				each(rel)
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			defer f.Close()
			in = f
			if note != nil && strings.EqualFold(path.Ext(rel), ".md") {
				text, err := io.ReadAll(f)
				if err != nil {
					return err
				}
				text, ok := note(text)
				if !ok {
					return nil
				}
				in = bytes.NewReader(text)
			}
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name, h.Method = prefix+rel, zip.Deflate
		if d.IsDir() {
			h.Name, h.Method = h.Name+"/", zip.Store
		}
		w, err := z.CreateHeader(h)
		if err != nil || d.IsDir() {
			return err
		}
		files++
		_, err = io.Copy(w, in)
		return err
	})
	if err == nil {
		err = z.Close()
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = readZip(tmp, files)
	}
	if err != nil {
		return nil, err
	}
	return left, os.Rename(tmp, to)
}

// readZip reads every file of a ZIP, which checks its contents too.
func readZip(name string, files int) error {
	z, err := zip.OpenReader(name)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, m := range z.File {
		if m.FileInfo().IsDir() {
			continue
		}
		r, err := m.Open()
		if err == nil {
			_, err = io.Copy(io.Discard, r)
			r.Close()
		}
		if err != nil {
			return fmt.Errorf("the ZIP does not read back correctly: %w", err)
		}
		files--
	}
	if files != 0 {
		return errors.New("the ZIP does not hold every file")
	}
	return nil
}
