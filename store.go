package main

import (
	"archive/zip"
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

// put writes a file whole or not at all.
func put(r *os.Root, name, text string, sync bool) error {
	return putFrom(r, name, strings.NewReader(text), sync)
}

func putFrom(r *os.Root, name string, from io.Reader, sync bool) error {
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
		// Obsidian, a virus scanner or a sync program may hold the file for a moment.
		for try := 0; ; try++ {
			if err = r.Rename(tmp, name); err == nil || try == 5 {
				break
			}
			time.Sleep(time.Duration(20<<try) * time.Millisecond)
		}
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
		return nil, fmt.Errorf("the undo record of the last import cannot be read: %w", err)
	}
	return &j, nil
}

func writeJournal(r *os.Root, name string, j *journal) error {
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return put(r, path.Join(undoDir, name, "journal.json"), string(b), true)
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
		return errors.New("the last import stopped half way. Undo it first")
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
			if err := put(r, path.Join(undoDir, name, s.Old), *c.Old, false); err != nil {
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
	err = func() error {
		for i, c := range p.Changes {
			if err := each(c.Path); err != nil {
				return err
			}
			if c.From != nil {
				var err error
				if j.Files[i].Sum, err = copyPhoto(r, c); err != nil {
					return err
				}
			} else if c.Remove {
				if err := r.Remove(c.Path); err != nil {
					return err
				}
			} else if err := put(r, c.Path, c.Text, c.Path == recordPath); err != nil {
				return err
			}
		}
		j.Finished = true
		return writeJournal(r, name, j)
	}()
	if err != nil {
		if _, e := undo(r); e != nil {
			return fmt.Errorf("the import failed (%w) and could not be taken back yet (%v). Use Undo", err, e)
		}
		return fmt.Errorf("the import failed: %w. Everything is as it was before", err)
	}
	for ; len(names) >= keepUndo; names = names[1:] {
		r.RemoveAll(path.Join(undoDir, names[0]))
	}
	return nil
}

// copyPhoto returns the check sum of the bytes it wrote.
func copyPhoto(r *os.Root, c Change) (string, error) {
	in, err := c.From.Open()
	if err != nil {
		return "", fmt.Errorf("the photo %s cannot be read: %w", c.From.place(), err)
	}
	defer in.Close()
	h := sha256.New()
	if err := putFrom(r, c.Path, io.TeeReader(in, h), false); err != nil {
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
	u := &Undone{}
	for _, s := range j.Files {
		r.Remove(path.Join(path.Dir(s.Path), unfinished))
		if s.Photo {
			if err := undoPhoto(r, s, u); err != nil {
				return nil, err
			}
			continue
		}
		now, here, err := get(r, s.Path)
		if err != nil {
			return nil, err
		}
		old := ""
		if s.Old != "" {
			b, err := r.ReadFile(path.Join(undoDir, name, s.Old))
			if err != nil {
				return nil, err
			}
			old = string(b)
		}
		switch {
		case here && s.OldSum != "" && sum(now) == s.OldSum, !here && s.Old == "":
			continue // this step was never reached, or is undone already
		case here && s.Path != recordPath && sum(now) != s.Sum:
			// Changed by hand. Notes below the mark can be carried over.
			a, ok := takeApart(now)
			b, was := takeApart(old)
			if s.Old == "" || !ok || !was || a.touched {
				u.Kept = append(u.Kept, s.Path)
				continue
			}
			old = withMark(b.key, b.body, a.own)
		}
		if s.Old == "" {
			if err := r.Remove(s.Path); err != nil {
				return nil, err
			}
			u.Removed++
		} else {
			if err := put(r, s.Path, old, s.Path == recordPath); err != nil {
				return nil, err
			}
			u.Restored++
		}
	}
	return u, r.RemoveAll(path.Join(undoDir, name))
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
// sure of it. Git's own folder is left out.
func Backup(vault, to string, now time.Time, each func(string)) (string, error) {
	if inside(vault, to) {
		return "", errors.New("the backup cannot be kept inside the vault itself. Move this program out of the vault")
	}
	name := filepath.Join(to, filepath.Base(vault)+" "+now.Format("2006-01-02 150405")+".zip")
	return name, zipFolder(vault, name, "", func(rel string) bool { return rel == ".git" }, each, nil)
}

// ZipArchive packs the archive folder, without the copies kept for undo.
func ZipArchive(root, folder, to string) error {
	return zipFolder(filepath.Join(root, filepath.FromSlash(folder)), to, path.Base(folder)+"/", func(rel string) bool { return rel == undoDir }, nil, nil)
}

// ZipToShare packs the archive without the private folder and without the
// record, which knows its names too.
func ZipToShare(root, folder, to string) error {
	return zipFolder(filepath.Join(root, filepath.FromSlash(folder)), to, path.Base(folder)+"/", func(rel string) bool {
		return strings.EqualFold(rel, privateDir) || rel == recordDir
	}, nil, privateLine)
}

// The line in a home or month note that leads into the private area.
var privateLine = regexp.MustCompile(`(?m)^Private area: \[\[[^\]\n]*\]\]\r?\n(\r?\n)?`)

func zipFolder(dir, to, prefix string, skip func(string) bool, each func(string), without *regexp.Regexp) (err error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	tmp := to + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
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
			return nil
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
		if each != nil {
			each(rel)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		files++
		if without != nil && strings.HasSuffix(rel, ".md") {
			text, err := io.ReadAll(in)
			if err == nil {
				_, err = w.Write(without.ReplaceAll(text, nil))
			}
			return err
		}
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
		return err
	}
	return os.Rename(tmp, to)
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
