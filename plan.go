package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	recordDir  = ".importer"
	recordFile = "record.json"
)

// Kept is what the archive remembers of one chat, enough to write its lines in
// the lists again when a later export no longer holds the chat.
type Kept struct {
	Key     string         `json:"-"`
	Service string         `json:"service"`
	Title   string         `json:"title"`
	Started time.Time      `json:"started"`
	Count   int            `json:"messages"`
	Months  map[string]int `json:"months"`
	Topics  []string       `json:"topics,omitempty"`
	Opening string         `json:"opening,omitempty"`
	Short   string         `json:"short,omitempty"` // the whole chat, when it stands in the month note
	Path    string         `json:"path,omitempty"`  // the note, inside the archive folder
}

func (k *Kept) months() []string {
	var l []string
	for m := range k.Months {
		l = append(l, m)
	}
	sort.Strings(l)
	return l
}

func (k *Kept) first() string { return k.months()[0] }

// Record is the memory of the archive, kept in a folder that Obsidian does not
// show.
type Record struct {
	Version int               `json:"version"`
	Zone    int               `json:"zone_minutes"` // set by the first import, so that times never shift
	Chats   map[string]*Kept  `json:"chats"`
	Lists   map[string]string `json:"lists"`              // paths of the month, topic and home notes
	LeftOut map[string]bool   `json:"left_out,omitempty"` // chats that were unticked

	// Only with private notes, from version 2 on.
	Talks  map[string]*Talk   `json:"talks,omitempty"`
	Photos map[string][]*Shot `json:"photos,omitempty"` // by month
}

type Options struct {
	Folder      string // of the archive, inside the vault
	Zone        int
	Short       int // chats below this many characters stay in the month note
	HideSecrets bool
	CopyPhotos  bool            // into the private folder, so that notes show them
	Replace     bool            // write over notes that were changed by hand
	Restore     bool            // bring back notes that were deleted
	Pick        map[string]bool // ticks that differ from the usual choice
	Topics      []topic
	ChatFormat  string
	ListFormat  string
	Memo        *Memo  // may be nil
	Day         string // names the record for undoing this import
}

// Row is one chat in the preview.
type Row struct {
	Key      string   `json:"key"`
	Service  string   `json:"service"`
	Title    string   `json:"title"`
	Day      string   `json:"day"`
	Last     string   `json:"last"`
	Messages int      `json:"messages"`
	State    string   `json:"state"`
	Take     bool     `json:"take"`
	Topics   []string `json:"topics"`
	Short    bool     `json:"short"`
	Secrets  int      `json:"secrets"`
	Unknown  string   `json:"unknown"`
	Commands bool     `json:"commands"` // its code holds commands for the Templater plugin
	Copy     string   `json:"copy"`     // title of the chat that this one repeats
}

// Change is one file to write or, when Remove is set, to take away.
type Change struct {
	Path   string // inside the archive folder
	Text   string
	Old    *string // what is there now; nil for a new file
	Remove bool
	From   *Photo // copied to Path instead of Text
}

type Plan struct {
	Root     string // the folder that holds the archive folder
	Folder   string
	Rows     []Row
	Changes  []Change
	Aside    []string // lists that were changed by hand and stay as they are
	Notes    int      // notes in the vault outside the archive
	Fuller   int      // months of messages of which the archive has more than the exports
	Copies   int      // photos that are copied
	CopySize int64
	Private  bool                // the archive has notes about other people
	talkOf   map[string]string   // see builder
	parts    map[string][]string // the keys of the notes of a conversation, newest first
	day      string
}

type builder struct {
	o          Options
	record     Record
	zone       *time.Location
	taken      map[string]string // note names in use, and where
	disk       map[string]string // paths of notes with a mark, by key
	text       map[string]string // their contents, by path
	other      map[string]string // note names outside the archive
	names      map[string]string // the note name of each key
	gone       map[string]bool   // notes that links must not point to
	months     []string
	topicNames map[string]string
	memo       map[*Chat]*work
	plan       *Plan

	// For private notes.
	files         map[string]int64  // copies of photos there are, in lower case
	newFiles      map[string]bool   // those among them that this plan adds
	copied        map[*Photo]string // the name of the copy
	match         map[*Chat]string  // key in the record
	talkOf        map[string]string // the same by the chat's key
	fresh         []freshTalk
	freshPhotos   map[string]*Row
	talks         []*Talk
	privateMonths []string
	privateTopics map[string]string
}

func topicKey(name string) string {
	return "topic:" + strings.ReplaceAll(sameName(fileName(name)), " ", "_")
}

// CleanFolder checks the name of the archive folder.
func CleanFolder(s string) (string, error) {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '\\' }) {
		p = strings.TrimSpace(p)
		if strings.HasPrefix(p, ".") || fileName(p) != p {
			return "", fmt.Errorf("%q cannot be used as a folder name", p)
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return "", errors.New("the archive needs a folder name")
	}
	return path.Join(out...), nil
}

// MakePlan works out every change an import would make, and makes none. Names
// used in the vault names are avoided as well as those in root.
func MakePlan(root, names string, chats []*Chat, o Options) (*Plan, error) {
	folder, err := CleanFolder(o.Folder)
	if err != nil {
		return nil, err
	}
	if o.ChatFormat == "" {
		o.ChatFormat = defaultChatFormat
	}
	if o.ListFormat == "" {
		o.ListFormat = defaultListFormat
	}
	b := &builder{o: o, taken: map[string]string{}, disk: map[string]string{}, text: map[string]string{}, other: map[string]string{},
		names: map[string]string{}, gone: map[string]bool{}, topicNames: map[string]string{},
		files: map[string]int64{}, newFiles: map[string]bool{}, copied: map[*Photo]string{}, freshPhotos: map[string]*Row{}, plan: &Plan{Root: root, Folder: folder, day: o.Day}}
	if err := b.look(root, folder, names != root); err != nil {
		return nil, err
	}
	if names != "" && names != root {
		if err := b.avoid(names); err != nil {
			return nil, err
		}
	}
	b.zone = time.FixedZone("", b.record.Zone*60)
	b.memo = o.Memo.prepare(b, chats)

	// Which chats come in, and what each looks like in the lists.
	taken := map[string]*work{}
	titles := map[string]string{}
	for _, c := range chats {
		titles[c.Key()] = c.Title
	}
	b.plan.Rows = make([]Row, len(chats))
	b.same(chats)
	seen := map[string]bool{}
	for _, c := range chats {
		for _, p := range c.Photos {
			seen[p.Path+"\n"+p.In] = true
			for _, s := range p.Also {
				seen[strings.Replace(s, " / ", "\n", 1)] = true
			}
		}
	}
	// Photos come first, because messages show the copies of them.
	for _, service := range []string{photos, messenger, posts} {
		for i, c := range chats {
			if c.Service != service {
				continue
			}
			w, row := b.memo[c], &b.plan.Rows[i]
			*row = Row{Key: c.Key(), Service: c.Service, Title: w.chat.Title, Day: b.day(c.Started), Last: b.day(c.Last), Messages: len(c.Messages),
				Unknown: counts(c.Unknown), Commands: w.commands, Secrets: w.secrets}
			if service == photos {
				b.takePhotos(c, row, seen)
			} else {
				b.takeTalk(c, w, row)
			}
		}
	}
	for i, c := range chats {
		if c.Private() {
			continue
		}
		key, w := c.Key(), b.memo[c]
		row := Row{Key: key, Service: c.Service, Day: b.day(c.Started), Last: b.day(c.Last), Messages: len(c.Messages), Unknown: counts(c.Unknown), Commands: w.commands, Copy: titles[c.Twin]}
		if o.HideSecrets {
			row.Secrets = w.secrets
			row.Copy, _ = noSecrets(row.Copy)
		}
		c = w.chat
		row.Title = c.Title
		old := b.record.Chats[key]
		known := old != nil || b.disk[key] != ""
		row.Take = known || c.Twin == "" && !b.record.LeftOut[key]
		if pick, ok := o.Pick[key]; ok {
			row.Take = pick
		}
		k := b.keep(w, old)
		row.Topics, row.Short = k.Topics, k.Short != ""
		switch {
		case row.Take:
			row.State = "new"
			if known {
				row.State = "same"
			}
			delete(b.record.LeftOut, key)
			b.record.Chats[key], taken[key] = k, w
		case known:
			row.State = "same"
		case c.Twin != "":
			row.State = "copy"
		default:
			row.State = "left out"
			b.record.LeftOut[key] = true
		}
		b.plan.Rows[i] = row
	}

	all := b.allKept()
	b.nameEverything(all)

	for i := range b.plan.Rows {
		row := &b.plan.Rows[i]
		c, k := taken[row.Key], b.record.Chats[row.Key]
		if c == nil || k == nil {
			continue
		}
		if k.Short != "" {
			continue // its state follows from the month note, below
		}
		if state := b.set(k.Key, k.Path, b.chatNote(c, k)); state != "" && row.State != "new" {
			row.State = state
		}
	}
	b.privateNotes()
	b.plan.Private, b.plan.talkOf, b.plan.parts = b.hasPrivate(), b.talkOf, map[string][]string{}
	for k, t := range b.record.Talks {
		months := t.months()
		slices.Reverse(months)
		for _, m := range months {
			b.plan.parts[k] = append(b.plan.parts[k], t.part(m))
		}
		if t.Parts[months[0]].Short != "" {
			b.plan.parts[k] = append([]string{t.hub()}, b.plan.parts[k]...)
		}
	}
	if len(all) > 0 || b.hasPrivate() {
		b.lists(all)
	}
	if err := b.keepRecord(); err != nil {
		return nil, err
	}
	sort.SliceStable(b.plan.Changes, func(i, j int) bool { return b.plan.Changes[i].Path < b.plan.Changes[j].Path })
	// The record goes last, so that an import that stops half way is noticed.
	sort.SliceStable(b.plan.Changes, func(i, j int) bool {
		return b.plan.Changes[i].Path != recordPath && b.plan.Changes[j].Path == recordPath
	})
	return b.plan, nil
}

const recordPath = recordDir + "/" + recordFile

// look reads the names of all notes, and the archive's own notes. A folder apart
// from the vault may hold other archives, whose names do not matter.
func (b *builder) look(root, folder string, apart bool) error {
	b.record = Record{Version: 1, Zone: b.o.Zone}
	own := filepath.Join(root, filepath.FromSlash(folder))
	raw, err := os.ReadFile(filepath.Join(own, recordDir, recordFile))
	if err == nil {
		if err := json.Unmarshal(raw, &b.record); err != nil {
			return fmt.Errorf("the record of earlier imports is damaged (%s). Undo the last import or put the file back from a backup", filepath.Join(own, recordDir, recordFile))
		}
		if b.record.Version != 1 && b.record.Version != 2 {
			return errors.New("this archive was made by a newer version of the program")
		}
		b.text[recordPath] = string(raw)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if b.record.Chats == nil {
		b.record.Chats = map[string]*Kept{}
	}
	if b.record.Lists == nil {
		b.record.Lists = map[string]string{}
	}
	if b.record.LeftOut == nil {
		b.record.LeftOut = map[string]bool{}
	}
	for key, k := range b.record.Chats {
		if k == nil || len(k.Months) == 0 {
			delete(b.record.Chats, key)
			continue
		}
		k.Key = key
	}
	if b.record.Talks == nil {
		b.record.Talks = map[string]*Talk{}
	}
	if b.record.Photos == nil {
		b.record.Photos = map[string][]*Shot{}
	}
	for key, t := range b.record.Talks {
		if t == nil || len(t.Parts) == 0 {
			delete(b.record.Talks, key)
			continue
		}
		t.Key = key
	}
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	copies := filepath.Join(own, privateDir, "Photos")
	if err := filepath.WalkDir(copies, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || d.IsDir() || strings.EqualFold(filepath.Ext(p), ".md") {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(own, p)
		b.files[strings.ToLower(filepath.ToSlash(rel))] = info.Size()
		return err
	}); err != nil {
		return err
	}
	return walkNotes(root, func(p, rel string) error {
		name := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
		if _, seen := b.taken[sameName(name)]; !seen {
			b.taken[sameName(name)] = rel
		}
		inside, ok := within(rel, folder, runtime.GOOS == "windows")
		if !ok {
			b.other[sameName(name)] = rel
			b.plan.Notes++
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		b.text[inside] = string(raw)
		if parts, ok := takeApart(string(raw)); ok {
			// A copy of a note must not be taken for the note itself.
			if have, twice := b.disk[parts.key]; !twice || b.known(parts.key) == inside && have != inside {
				b.disk[parts.key] = inside
			}
		}
		return nil
	}, func(dir string) bool {
		return apart && !samePath(dir, own, runtime.GOOS == "windows") && isArchive(dir)
	})
}

// within is the part of a path below the folder. On Windows "life archive" and
// "Life archive" are one folder.
func within(rel, folder string, fold bool) (string, bool) {
	n := strings.Count(folder, "/") + 1
	parts := strings.SplitN(rel, "/", n+1)
	if len(parts) <= n || !samePath(strings.Join(parts[:n], "/"), folder, fold) {
		return "", false
	}
	return parts[n], true
}

func samePath(a, b string, fold bool) bool { return a == b || fold && strings.EqualFold(a, b) }

func isArchive(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, recordDir, recordFile))
	return err == nil
}

// known is the path that the record holds for a key.
func (b *builder) known(key string) string {
	if k := b.record.Chats[key]; k != nil {
		return k.Path
	}
	return b.record.Lists[key]
}

func (b *builder) avoid(vault string) error {
	return walkNotes(vault, func(p, rel string) error {
		name := sameName(strings.TrimSuffix(path.Base(rel), path.Ext(rel)))
		if _, seen := b.taken[name]; !seen {
			b.taken[name] = rel
		}
		b.plan.Notes++
		return nil
	}, isArchive)
}

// walkNotes visits the markdown files that Obsidian would show, but none in the
// folders to skip.
func walkNotes(root string, visit func(p, rel string) error, skip func(dir string) bool) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || skip(p) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".md") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		return visit(p, filepath.ToSlash(rel))
	})
}

func (b *builder) keep(w *work, old *Kept) *Kept {
	c := w.chat
	k := &Kept{Key: c.Key(), Service: c.Service, Title: c.Title, Started: c.Started, Count: len(c.Messages), Topics: w.topics,
		Months: map[string]int{b.month(c.Started): 0}, Path: b.disk[c.Key()]}
	if old != nil && k.Path == "" {
		k.Path = old.Path
	}
	for _, m := range c.Messages {
		if !m.At.IsZero() && !m.At.Before(c.Started) {
			k.Months[b.month(m.At)]++
		} else {
			k.Months[b.month(c.Started)]++
		}
	}
	if k.Path == "" && w.short != "" {
		k.Short = w.short
	} else {
		k.Opening = firstWords(c.Messages[0].Text, 120)
	}
	return k
}

func (b *builder) allKept() []*Kept {
	var all []*Kept
	for _, k := range b.record.Chats {
		all = append(all, k)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].Started.Equal(all[j].Started) {
			return all[i].Started.Before(all[j].Started)
		}
		return all[i].Key < all[j].Key
	})
	return all
}

// freeName finds a note name that nothing in the vault uses.
func (b *builder) freeName(want string) string {
	name := want
	for n := 2; b.taken[sameName(name)] != ""; n++ {
		name = fmt.Sprintf("%s (%d)", want, n)
	}
	return name
}

// place settles where the note of a key is, or will be, and what links call it.
func (b *builder) place(key, dir, want string) string {
	p := b.disk[key]
	if p == "" {
		p = b.known(key)
	}
	if p == "" {
		name := b.freeName(want)
		p = path.Join(dir, name+".md")
		b.taken[sameName(name)] = p
		b.names[key] = name
		return p
	}
	name := strings.TrimSuffix(path.Base(p), path.Ext(p))
	b.names[key] = name
	_, here := b.text[p]
	if _, moved := b.other[sameName(name)]; !here && !moved && !b.o.Restore {
		b.gone[key] = true
	}
	return p
}

func (b *builder) name(key string) string { return b.names[key] }

func (b *builder) link(key, shown string) string {
	name := b.names[key]
	if k := b.record.Chats[key]; k != nil && k.Short != "" || b.gone[key] || name == "" {
		return inline(firstOf(shown, name))
	}
	if shown = fileName(firstOf(shown, name)); shown == name {
		return "[[" + name + "]]"
	}
	return "[[" + name + "|" + shown + "]]"
}

func (b *builder) nameEverything(all []*Kept) {
	months := map[string]bool{}
	for _, k := range all {
		for m := range k.Months {
			months[m] = true
		}
		for _, t := range k.Topics {
			if key := topicKey(t); b.topicNames[key] == "" {
				b.topicNames[key] = fileName(t)
			}
		}
	}
	for m := range months {
		b.months = append(b.months, m)
	}
	sort.Strings(b.months)
	lists := map[string]string{}
	set := func(key, dir, name string) { lists[key] = b.place(key, dir, name) }
	if len(all) > 0 || b.hasPrivate() {
		set("home:", "", "Life archive home")
	}
	for _, m := range b.months {
		set("month:"+m, "Months", "Archive "+m)
	}
	var topics []string
	for key := range b.topicNames {
		topics = append(topics, key)
	}
	sort.Strings(topics)
	for _, key := range topics {
		set(key, "Topics", "Archive topic "+b.topicNames[key])
	}
	for _, k := range all {
		if k.Short != "" {
			continue
		}
		when := b.day(k.Started)
		if when == "" {
			when = "Undated"
		}
		k.Path = b.place(k.Key, "Chats/"+k.first(), when+" "+fileName(k.Title))
	}
	b.namePrivate(set)
	// A list that no chat belongs to any more is taken away, unless it was
	// changed by hand or holds notes of the reader's own.
	for key, p := range b.record.Lists {
		if lists[key] != "" {
			continue
		}
		if at := b.disk[key]; at != "" {
			p = at
		}
		if have, ok := b.text[p]; ok {
			parts, _ := takeApart(have)
			if parts.touched || strings.TrimSpace(parts.own) != "" {
				lists[key] = p
				continue
			}
			b.plan.Changes = append(b.plan.Changes, Change{Path: p, Old: &have, Remove: true})
		}
	}
	b.record.Lists = lists
}

// set plans the text of one note and tells what that means for it.
func (b *builder) set(key, p, body string) string {
	have, here := b.text[p]
	if !here {
		if _, moved := b.other[sameName(b.names[key])]; moved && b.known(key) != "" {
			return "moved"
		}
		if b.gone[key] {
			return "deleted"
		}
		b.plan.Changes = append(b.plan.Changes, Change{Path: p, Text: withMark(key, body, "")})
		return "new"
	}
	old, marked := takeApart(have)
	if marked && old.body == body {
		return "same"
	}
	if (!marked || old.touched) && !b.o.Replace {
		return "edited"
	}
	text := withMark(key, body, old.own)
	if strings.Contains(have, "\r\n") {
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	}
	b.plan.Changes = append(b.plan.Changes, Change{Path: p, Text: text, Old: &have})
	return "changed"
}

func (b *builder) lists(all []*Kept) {
	aside := func(key, state string) {
		if state == "edited" {
			b.plan.Aside = append(b.plan.Aside, b.names[key])
		}
	}
	for _, m := range b.months {
		key := "month:" + m
		aside(key, b.set(key, b.record.Lists[key], b.monthNote(m, all)))
	}
	for key := range b.topicNames {
		aside(key, b.set(key, b.record.Lists[key], b.topicNote(key, all)))
	}
	aside("home:", b.set("home:", b.record.Lists["home:"], b.homeNote(all)))
	sort.Strings(b.plan.Aside)
}

func (b *builder) keepRecord() error {
	b.record.Version = 1
	if b.hasPrivate() {
		b.record.Version = 2
	}
	raw, err := json.MarshalIndent(b.record, "", " ")
	if err != nil {
		return err
	}
	have, here := b.text[recordPath]
	if here && have == string(raw) || !here && len(b.record.Chats) == 0 && !b.hasPrivate() {
		return nil
	}
	c := Change{Path: recordPath, Text: string(raw)}
	if here {
		c.Old = &have
	}
	b.plan.Changes = append(b.plan.Changes, c)
	return nil
}

// notesOf tells the keys of the notes that hold the text of a chat, the one to
// show first in front.
func (p *Plan) notesOf(c *Chat) []string {
	switch {
	case c == nil:
		return nil
	case c.Service == photos:
		return []string{"photos:" + c.ID}
	case c.Private():
		return p.parts[p.talkOf[c.Key()]]
	}
	return []string{c.Key()}
}
