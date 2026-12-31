package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"golang.org/x/text/unicode/norm"
)

const version = "1.0.0"

const (
	exportsDir  = "Put exports here"
	examplesDir = "Made-up examples"
	outputDir   = "Output"
	settingsDir = "Settings"
	backupsDir  = "Backups"
)

// Settings are the choices kept from one run to the next.
type Settings struct {
	Exports     string // empty in the file when it is the usual folder
	Mode        string // zip: a folder of its own and a ZIP; vault: straight into the vault
	Vault       string
	Folder      string
	Short       int
	HideSecrets bool
	Photos      string // a folder with photos; they stay where they are
	CopyPhotos  bool   // but copies go into the private folder
	Me          string // the user's names on Facebook, when the exports do not tell
}

// Ask is what the page sends for a new plan.
type Ask struct {
	Settings
	Replace, Restore bool
	Pick             map[string]bool
}

type State struct {
	Version, Base, Output, Examples string
	Settings                        Settings
	Guide                           bool
	Last                            *Import
	Suggest                         string // a vault found in the usual place
}

type Preview struct {
	Number            int
	Files             []File
	Rows              []Row
	Repeats, Empty    int
	NotUnderstood     int
	NotUsed           map[string]int
	New, Changed      int // notes
	Removed           int
	Aside             []string
	VaultNotes        int
	Target            string
	Example, InsideOf bool // InsideOf: the exports lie inside the vault
	Me                string
	NoName            bool // there are messages, but nobody knows whose
	Twins             int  // photos that are exact copies of another
	Fuller            int  // months of messages of which the archive has more
	Copies            int  // photos to copy
	CopySize          int64
}

type Done struct {
	Notes, Copies       int
	Private             bool // the archive has a private area
	Again               bool // the archive was there before
	Folder, Zip, Backup string
	LeftOut             []string // what the backup does not hold
}

type Hit struct {
	Key   string
	Found []string // text around the first match, with the matches at the odd places
}

type Shown struct {
	Title, Path, Note string
	More              int            // other notes that this chat has
	Total             int            // of all messages
	Messages          []ShownMessage // a page of them
	Docs              []string
}

type ShownMessage struct {
	Who, At, HTML       string
	Files, Small, Links []string
	Pics                []bool // which of the files can be shown
}

// App holds what the page works with. Only one request uses it at a time.
type App struct {
	mu     sync.Mutex
	base   string // where settings, output and backups are kept
	now    func() time.Time
	show   func(string) error
	kept   Settings
	found  *Found
	ask    Ask
	plan   *Plan
	root   string // the folder that holds the archive folder
	number int
	last   [2]string // root and folder of the import made last
	zip    string
	share  string
	folded map[string][]string
	memo   *Memo

	stepMu sync.Mutex
	step   string
}

// NewApp uses base, or other when base cannot be written.
func NewApp(base, other string) (*App, error) {
	a := &App{now: time.Now, show: showFolder}
	var err error
	for _, dir := range []string{base, other} {
		if dir == "" {
			continue
		}
		if err = prepare(dir); err == nil {
			a.base = dir
			break
		}
	}
	if a.base == "" {
		return nil, fmt.Errorf("no folder for settings and output can be written: %w", err)
	}
	a.kept = a.load()
	// A ZIP that was cut off is of no use to anybody.
	for _, dir := range []string{outputDir, filepath.Join(outputDir, "Example"), backupsDir} {
		l, _ := filepath.Glob(filepath.Join(a.path(dir), "*.zip"+part))
		for _, p := range l {
			if d, err := os.Stat(p); err == nil && a.now().Sub(d.ModTime()) > 24*time.Hour {
				os.Remove(p)
			}
		}
	}
	return a, nil
}

// prepare makes the folders and the settings files, and keeps those there are.
func prepare(dir string) error {
	for _, d := range []string{exportsDir, settingsDir} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			return err
		}
	}
	for name, text := range map[string]string{"topics.txt": defaultTopics, "chat note.md": defaultChatFormat, "list note.md": defaultListFormat} {
		p := filepath.Join(dir, settingsDir, name)
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) path(parts ...string) string {
	return filepath.Join(append([]string{a.base}, parts...)...)
}

func (a *App) load() Settings {
	s := Settings{Mode: "zip", Folder: "Life archive", Short: 600, HideSecrets: true}
	if b, err := os.ReadFile(a.path(settingsDir, "settings.json")); err == nil {
		json.Unmarshal(b, &s)
	}
	if s.Mode != "vault" {
		s.Mode = "zip"
	}
	if s.Exports == "" {
		s.Exports = a.path(exportsDir)
	}
	return s
}

func (a *App) save(s Settings) error {
	a.kept = s
	if s.Exports == a.path(exportsDir) {
		s.Exports = "" // so that the program folder can be moved
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(a.path(settingsDir, "settings.json"), b, 0o644)
}

func (a *App) say(s string) {
	a.stepMu.Lock()
	a.step = s
	a.stepMu.Unlock()
}

// Step tells what a long request is doing. It does not wait for that request.
func (a *App) Step() string {
	a.stepMu.Lock()
	defer a.stepMu.Unlock()
	return a.step
}

func (a *App) State() (State, error) {
	s := State{Version: version, Base: a.base, Output: a.path(outputDir), Settings: a.kept}
	if d, err := os.Stat(a.path(examplesDir)); err == nil && d.IsDir() {
		s.Examples = a.path(examplesDir)
	}
	s.Guide = a.guide() != ""
	if home, err := os.UserHomeDir(); err == nil {
		dir := filepath.Join(home, "Documents", "Second Brain")
		if d, err := os.Stat(dir); err == nil && d.IsDir() {
			s.Suggest = dir
		}
	}
	// A record that cannot be read is reported when it is needed.
	s.Last, _ = LastImport(a.target(a.kept))
	return s, nil
}

// guide is the guide that lies next to the program, if it is there.
func (a *App) guide() string {
	dirs := []string{a.base}
	if exe, err := os.Executable(); err == nil {
		dirs = append(dirs, filepath.Dir(exe))
	}
	for _, dir := range dirs {
		if d, err := os.Stat(filepath.Join(dir, "Guide.html")); err == nil && d.Mode().IsRegular() {
			return filepath.Join(dir, "Guide.html")
		}
	}
	return ""
}

// target is where an import with these settings goes.
func (a *App) target(s Settings) (root, folder string) {
	switch {
	case s.Exports == a.path(examplesDir):
		return a.path(outputDir, "Example"), s.Folder
	case s.Mode == "vault":
		return s.Vault, s.Folder
	}
	return a.path(outputDir), s.Folder
}

// typed reads a path as Windows copies it, with quotes around it.
func typed(s string) string {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`))
	if s == "" {
		return ""
	}
	if abs, err := filepath.Abs(s); err == nil {
		return abs
	}
	return s
}

// Look reads the exports and makes the first plan.
func (a *App) Look(q Ask) (*Preview, error) {
	defer a.say("")
	a.found, a.plan, a.folded, a.memo = nil, nil, nil, &Memo{}
	q, err := a.check(q)
	if err != nil {
		return nil, err
	}
	w := Where{Exports: q.Exports, Zone: a.zone()}
	if q.Exports != a.path(examplesDir) {
		w.Photos, w.Me = q.Photos, q.Me
	}
	found, err := Scan(w, func(s string) { a.say("Reading " + s) })
	if err != nil {
		return nil, err
	}
	a.found = found
	if q.Exports != a.path(examplesDir) {
		if err := a.save(q.Settings); err != nil {
			return nil, err
		}
	}
	root, folder := a.target(q.Settings)
	if last, err := LastImport(root, folder); err != nil {
		return nil, err
	} else if last != nil && !last.Finished {
		if q.Exports != a.path(examplesDir) {
			return nil, errHalfWay
		}
		if _, err := Undo(root, folder); err != nil { // the examples can always be made again
			return nil, err
		}
	}
	return a.Plan(q)
}

func (a *App) zone() *time.Location {
	_, seconds := a.now().Zone()
	return time.FixedZone("", seconds)
}

func (a *App) check(q Ask) (Ask, error) {
	q.Exports, q.Vault, q.Photos = typed(q.Exports), typed(q.Vault), typed(q.Photos)
	if q.Exports == "" {
		q.Exports = a.path(exportsDir)
	}
	folder, err := CleanFolder(q.Folder)
	if err != nil {
		return q, err
	}
	q.Folder = folder
	if q.Vault != "" {
		if d, err := os.Stat(q.Vault); err != nil || !d.IsDir() {
			return q, fmt.Errorf("there is no vault folder %s", q.Vault)
		}
	}
	if q.Photos != "" {
		if d, err := os.Stat(q.Photos); err != nil || !d.IsDir() {
			return q, fmt.Errorf("there is no folder with photos %s", q.Photos)
		}
	}
	if q.Mode == "vault" {
		if q.Vault == "" {
			return q, errors.New("choose the vault folder first, or let the program write to its own folder")
		}
		if inside(q.Vault, a.base) {
			return q, errors.New("this program lies inside the vault, and so would the backup. Move the program out of the vault first")
		}
	}
	return q, nil
}

// Plan works out the changes for the exports read last.
func (a *App) Plan(q Ask) (*Preview, error) {
	a.plan = nil
	if a.found == nil {
		return nil, errors.New("read the exports first")
	}
	q, err := a.check(q)
	if err != nil {
		return nil, err
	}
	a.say("Working out the notes")
	defer a.say("")
	_, seconds := a.now().Zone()
	o := Options{Folder: q.Folder, Zone: seconds / 60, Short: q.Short, HideSecrets: q.HideSecrets, CopyPhotos: q.CopyPhotos,
		Replace: q.Replace, Restore: q.Restore, Pick: q.Pick, Memo: a.memo, Day: a.now().Format("2006-01-02 150405")}
	for name, use := range map[string]func(string) error{
		"topics.txt":   func(s string) error { o.Topics = readTopics(s); return nil },
		"chat note.md": func(s string) error { o.ChatFormat = s; return needs(s, "{{messages}}") },
		"list note.md": func(s string) error { o.ListFormat = s; return needs(s, "{{body}}") },
	} {
		b, err := os.ReadFile(a.path(settingsDir, name))
		if err == nil {
			err = use(string(b))
		}
		if err != nil {
			return nil, fmt.Errorf("the settings file %s cannot be used: %w. Delete it to get the usual one back", name, err)
		}
	}
	root, _ := a.target(q.Settings)
	names := q.Vault
	if q.Exports == a.path(examplesDir) {
		names = ""
	}
	plan, err := MakePlan(root, names, a.found.Chats, o)
	if err != nil {
		return nil, err
	}
	a.plan, a.ask, a.root = plan, q, root
	a.number++
	f := a.found
	v := &Preview{Number: a.number, Files: f.Files, Rows: plan.Rows, Repeats: f.Repeats, Empty: f.Empty,
		NotUnderstood: f.NotUnderstood, NotUsed: f.NotUsed, Aside: plan.Aside, VaultNotes: plan.Notes,
		Target: filepath.Join(root, filepath.FromSlash(plan.Folder)), Example: q.Exports == a.path(examplesDir),
		InsideOf: q.Vault != "" && inside(q.Vault, q.Exports), Me: f.Me, Twins: f.Copies,
		Fuller: plan.Fuller, Copies: plan.Copies, CopySize: plan.CopySize}
	for _, c := range f.Chats {
		v.NoName = v.NoName || c.Service == messenger && f.Me == ""
	}
	for _, c := range plan.Changes {
		switch {
		case c.Path == recordPath || c.From != nil:
		case c.Remove:
			v.Removed++
		case c.Old == nil:
			v.New++
		default:
			v.Changed++
		}
	}
	return v, nil
}

func needs(format, slot string) error {
	if !strings.Contains(format, slot) {
		return fmt.Errorf("it has no %s in it", slot)
	}
	return nil
}

var errOldPreview = errors.New("the preview is not the newest one. Look at it again before you write")

// Import writes what the preview with this number showed.
func (a *App) Import(number int) (*Done, error) {
	if a.plan == nil || number != a.number {
		return nil, errOldPreview
	}
	p := a.plan
	if len(p.Changes) == 0 {
		return nil, errors.New("there is nothing to write")
	}
	defer a.say("")
	d := &Done{Copies: p.Copies, Private: p.Private, Folder: filepath.Join(p.Root, filepath.FromSlash(p.Folder))}
	own := a.root != a.ask.Vault
	if !own {
		var err error
		if d.Backup, d.LeftOut, err = Backup(a.ask.Vault, a.path(backupsDir), a.now(), func(s string) { a.say("Backing up " + s) }); err != nil {
			return nil, fmt.Errorf("no backup could be made, so nothing was written: %w", err)
		}
	}
	a.plan = nil
	if err := p.Import(func(s string) error { a.say("Writing " + s); return nil }); err != nil {
		return nil, err
	}
	a.last = [2]string{p.Root, p.Folder}
	for _, c := range p.Changes {
		switch {
		case c.Path == recordPath:
			d.Again = c.Old != nil
		case c.From == nil:
			d.Notes++
		}
	}
	if own {
		a.say("Making the ZIP")
		d.Zip = a.freeZip(p.Root, filepath.Base(filepath.FromSlash(p.Folder)))
		if err := ZipArchive(p.Root, p.Folder, d.Zip); err != nil {
			return nil, fmt.Errorf("the notes are in %s, but the ZIP could not be made: %w", d.Folder, err)
		}
		a.zip = d.Zip
	}
	return d, nil
}

// Share makes a ZIP of the archive written last without its private area.
func (a *App) Share() (string, error) {
	if a.last[0] == "" {
		return "", errors.New("write the notes first")
	}
	defer a.say("")
	a.say("Making the ZIP")
	dir := a.path(outputDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	to := a.freeZip(dir, filepath.Base(filepath.FromSlash(a.last[1]))+" to share")
	if err := ZipToShare(a.last[0], a.last[1], to); err != nil {
		return "", err
	}
	a.share = to
	return to, nil
}

func (a *App) freeZip(dir, name string) string {
	name = filepath.Join(dir, name+" "+a.now().Format("2006-01-02 1504"))
	free := name + ".zip"
	for n := 2; ; n++ {
		if _, err := os.Stat(free); err != nil {
			return free
		}
		free = fmt.Sprintf("%s (%d).zip", name, n)
	}
}

// Undo takes back the import made last by this window, or the last one at the
// place that the settings name.
func (a *App) Undo(latest bool) (*Undone, error) {
	a.plan = nil
	root, folder := a.target(a.kept)
	if latest && a.last[0] != "" {
		root, folder = a.last[0], a.last[1]
	}
	return Undo(root, folder)
}

// Show opens one of the program's own places in the file manager.
func (a *App) Show(what string) error {
	switch what {
	case "exports":
		return a.show(a.path(exportsDir))
	case "settings":
		return a.show(a.path(settingsDir))
	case "guide":
		if p := a.guide(); p != "" {
			return a.show(p)
		}
	case "zip":
		if a.zip != "" {
			return a.show(a.zip)
		}
	case "share":
		if a.share != "" {
			return a.show(a.share)
		}
	case "output":
		if a.last[0] != "" {
			return a.show(filepath.Join(a.last[0], filepath.FromSlash(a.last[1])))
		}
	}
	return errors.New("there is no such place")
}

func (a *App) chat(key string) *Chat {
	if a.found != nil {
		for _, c := range a.found.Chats {
			if c.Key() == key {
				return c
			}
		}
	}
	return nil
}

func (a *App) texts(c *Chat) []string {
	out := []string{c.Title}
	for _, m := range c.Messages {
		if c.Private() { // each message is looked at as a whole
			out = append(out, strings.TrimSpace(m.Text+" "+strings.Join(slices.Concat(m.Files, m.Small, m.Links), " ")))
			continue
		}
		out = append(out, m.Text)
		out = append(out, m.Files...)
		for _, e := range m.Extra {
			out = append(out, e.Name, e.Text)
		}
	}
	for _, d := range c.Docs {
		out = append(out, d.Title, d.Text)
	}
	return out
}

// Search finds the chats that hold every word, with or without accents. In
// messages between people, which go on for years, one message has to hold them
// all, apart from those in the name.
func (a *App) Search(q string) []Hit {
	words := strings.Fields(plain(q))
	hits := []Hit{}
	if a.found == nil || len(words) == 0 {
		return hits
	}
	if a.folded == nil {
		a.folded = map[string][]string{}
		for _, c := range a.found.Chats {
			for _, t := range a.texts(c) {
				a.folded[c.Key()] = append(a.folded[c.Key()], plain(t))
			}
		}
	}
	for _, c := range a.found.Chats {
		all := a.folded[c.Key()]
		best, most, missing := 0, 0, false
		in := make([]int, len(all))
		for _, w := range words {
			any := false
			for i, t := range all {
				if strings.Contains(t, w) {
					in[i]++
					any = true
				}
			}
			missing = missing || !any
		}
		if c.Private() && !missing {
			missing = true
			for i, t := range all {
				in[i] = 0
				whole := true
				for _, w := range words {
					here := strings.Contains(t, w)
					if here {
						in[i]++
					}
					whole = whole && (here || strings.Contains(all[0], w))
				}
				if !whole {
					in[i] = 0
				}
				missing = missing && !whole
			}
		}
		if missing {
			continue
		}
		for i, n := range in {
			// The title is on the list anyway, so text comes first.
			if n > most || n == most && best == 0 && n > 0 {
				best, most = i, n
			}
		}
		h := Hit{Key: c.Key()}
		if best > 0 {
			t := a.texts(c)[best]
			if a.ask.HideSecrets {
				t, _ = noSecrets(t)
			}
			h.Found = around(t, words)
		}
		hits = append(hits, h)
	}
	return hits
}

// around cuts the text near the first match and marks each match.
func around(s string, words []string) []string {
	runes := []rune(strings.Join(strings.Fields(norm.NFC.String(s)), " "))
	var folded strings.Builder
	var from []int // the rune that each byte of the folded text comes from
	for i, r := range runes {
		f := plain(string(r))
		if r == ' ' {
			f = " "
		}
		folded.WriteString(f)
		for range len(f) {
			from = append(from, i)
		}
	}
	low := folded.String()
	marked := make([]bool, len(runes))
	first := -1
	for _, w := range words {
		for at := 0; ; {
			i := strings.Index(low[at:], w)
			if i < 0 {
				break
			}
			i += at
			if first < 0 || from[i] < first {
				first = from[i]
			}
			for j := from[i]; j <= from[i+len(w)-1]; j++ {
				marked[j] = true
			}
			at = i + len(w)
		}
	}
	start, end := max(first-60, 0), min(max(first, 0)+140, len(runes))
	out := []string{""}
	if start > 0 {
		out[0] = "…"
	}
	for i := start; i < end; i++ {
		if marked[i] != (len(out)%2 == 0) {
			out = append(out, "")
		}
		out[len(out)-1] += string(runes[i])
	}
	if end < len(runes) {
		if len(out)%2 == 0 {
			out = append(out, "")
		}
		out[len(out)-1] += "…"
	}
	return out
}

// The page's own rules forbid scripts and foreign pictures as well.
var toHTML = goldmark.New(goldmark.WithExtensions(extension.GFM))

// So many messages go to the page at once.
const pageOfMessages = 60

// read is the chat as the notes have it, without secrets if they are hidden.
func (a *App) read(key string) (*Chat, error) {
	c := a.chat(key)
	if c == nil || a.plan == nil {
		return nil, errors.New("this chat is not in the preview any more")
	}
	if w := a.memo.done[c]; w != nil {
		return w.chat, nil
	}
	if a.ask.HideSecrets {
		c, _ = c.withoutSecrets()
	}
	return c, nil
}

// Chat shows a part of one chat, and the note it will become.
func (a *App) Chat(key string, from int) (*Shown, error) {
	c, err := a.read(key)
	if err != nil {
		return nil, err
	}
	if from < 0 || from > len(c.Messages) {
		return nil, errors.New("there is no such message")
	}
	s := &Shown{Title: c.Title, Messages: []ShownMessage{}, Total: len(c.Messages)}
	zone := a.zone()
	for i, m := range c.Messages[from:min(from+pageOfMessages, len(c.Messages))] {
		var html bytes.Buffer
		if err := toHTML.Convert([]byte(safe(m.Text, 0)), &html); err != nil {
			return nil, err
		}
		x := ShownMessage{Who: m.Who, HTML: html.String(), Files: m.Files, Small: m.Small, Links: m.Links}
		if !m.At.IsZero() {
			x.At = m.At.In(zone).Format("2006-01-02 15:04")
			if c.Service == photos && m.Pics[0].DayOnly {
				x.At = x.At[:10]
			}
		}
		for n := range m.Files {
			x.Pics = append(x.Pics, a.photo(c, from+i, n) != nil)
		}
		s.Messages = append(s.Messages, x)
	}
	if from > 0 {
		return s, nil
	}
	for _, d := range c.Docs {
		s.Docs = append(s.Docs, d.Title)
	}
	where := a.plan.notesOf(a.chat(key))
	for _, r := range a.plan.Rows {
		if r.Key == key && r.Short && len(r.Day) > 7 {
			where = []string{"month:" + r.Day[:7]}
		}
	}
	changes := map[string]Change{}
	for _, p := range a.plan.Changes {
		if t, ok := takeApart(p.Text); ok && !p.Remove {
			changes[t.key] = p
		}
	}
	for _, k := range where {
		if p, ok := changes[k]; ok {
			if s.Path == "" {
				s.Path, s.Note = p.Path, p.Text
			} else {
				s.More++
			}
		}
	}
	return s, nil
}

// photo is the picture behind a file of a message, if a browser can show it.
func (a *App) photo(c *Chat, message, file int) *Photo {
	if message < 0 || message >= len(c.Messages) || file < 0 || file >= len(c.Messages[message].Pics) {
		return nil
	}
	p := c.Messages[message].Pics[file]
	if p == nil || pictureType(p.Name) == "" || p.Size > 40<<20 {
		return nil
	}
	return p
}

func pictureType(name string) string {
	return map[string]string{"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp"}[ending(name)]
}

// Photo opens a picture that the preview shows.
func (a *App) Photo(key string, message, file int) (io.ReadCloser, string, error) {
	c, err := a.read(key)
	if err != nil {
		return nil, "", err
	}
	p := a.photo(c, message, file)
	if p == nil {
		return nil, "", errors.New("there is no such picture")
	}
	r, err := p.Open()
	return r, pictureType(p.Name), err
}
