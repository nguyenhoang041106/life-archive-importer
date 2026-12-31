package main

import (
	"archive/zip"
	"bufio"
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

// File is one export file, as shown in the preview.
type File struct {
	Name    string `json:"name"`
	Service string `json:"service"`
	Chats   int    `json:"chats"`
	Problem string `json:"problem"`
}

// Found is everything read from the exports folder.
type Found struct {
	Files         []File
	Chats         []*Chat        // oldest first, each chat once
	Repeats       int            // older or equal copies of a chat
	Empty         int            // chats without a message
	NotUnderstood int            // entries that are no chat of a known kind
	NotUsed       map[string]int // files left aside, by reason
	Copies        int            // photos that are exact copies of another
	Me            string         // the owner's name on Facebook
	fb            facebook
}

// Where tells what to read.
type Where struct {
	Exports string
	Photos  string // a folder with photos; may be empty
	Zone    *time.Location
	Me      string // names on Facebook, when the exports do not tell; commas between them
}

type entry struct {
	name string
	open func() (io.ReadCloser, error)
	root string // the ZIP or the folder that the export came in
}

// Scan reads every export below dir. A part that cannot be read is reported and
// never stops the rest.
func Scan(q Where, step func(string)) (*Found, error) {
	dir := q.Exports
	if step == nil {
		step = func(string) {}
	}
	if s, err := os.Stat(dir); err != nil || !s.IsDir() {
		return nil, fmt.Errorf("there is no folder %s", dir)
	}
	f := &Found{NotUsed: map[string]int{}}
	var entries []entry
	var pictures []*Photo
	exports := map[string]*export{}
	if q.Zone == nil {
		q.Zone = time.UTC
	}
	var zips []*zip.ReadCloser
	defer func() {
		for _, z := range zips {
			z.Close()
		}
	}()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		name := filepath.ToSlash(rel)
		if err != nil {
			f.Files = append(f.Files, File{Name: name, Problem: "This cannot be opened: " + reason(err)})
			return nil
		}
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || strings.Count(name, "/") > 12) {
				return fs.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, recordDir, recordFile)); err == nil {
				return fs.SkipDir // notes written by this program
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(name), ".zip") {
			z, err := zip.OpenReader(p)
			if err != nil {
				f.Files = append(f.Files, File{Name: name, Problem: "This ZIP cannot be opened. It may not have finished downloading: " + reason(err)})
				return nil
			}
			zips = append(zips, z)
			for _, m := range z.File {
				if m.FileInfo().IsDir() {
				} else if picture(m.Name) {
					pictures = append(pictures, &Photo{Name: path.Base(m.Name), Path: p, In: m.Name, Size: int64(m.UncompressedSize64), root: name, full: name + "/" + m.Name, open: m.Open})
				} else {
					f.sort(&entries, exports, name, name+" / "+m.Name, m.Open)
				}
			}
			return nil
		}
		root, _, below := strings.Cut(name, "/")
		if !below {
			root = ""
		}
		if picture(d.Name()) {
			if info, err := d.Info(); err == nil {
				pictures = append(pictures, &Photo{Name: d.Name(), Path: p, Size: info.Size(), root: root, full: name, open: func() (io.ReadCloser, error) { return os.Open(p) }})
			}
			return nil
		}
		f.sort(&entries, exports, root, name, func() (io.ReadCloser, error) { return os.Open(p) })
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Chats name their project only by its id, so the projects come first.
	projects := map[string]string{}
	sort.SliceStable(entries, func(i, j int) bool { return isProjects(entries[i].name) && !isProjects(entries[j].name) })
	byKey, order := map[string]*Chat{}, []string{}
	for _, e := range entries {
		step(e.name)
		f.read(e, projects, func(c *Chat) {
			old := byKey[c.Key()]
			if c.ID == "" {
				c.ID = c.words()[:16]
				old = byKey[c.Key()]
			}
			if old == nil {
				order = append(order, c.Key())
			} else {
				f.Repeats++
				if !newer(c, old) {
					return
				}
				if c.Project == "" {
					c.Project = old.Project
				}
			}
			byKey[c.Key()] = c
		})
	}
	for _, k := range order {
		f.Chats = append(f.Chats, byKey[k])
	}
	f.judge(exports)
	sort.SliceStable(f.Files, func(i, j int) bool { return f.Files[i].Name < f.Files[j].Name })
	talks, me := f.fb.talks(q.Me)
	f.Me = me
	for _, c := range talks {
		if len(c.Messages) == 0 {
			f.Empty++
			continue
		}
		c.settle()
		f.Chats = append(f.Chats, c)
	}
	var usable []*Photo
	for _, p := range pictures {
		low := strings.ToLower(p.full)
		p.social = facebookFile.MatchString(low)
		switch {
		case strings.Contains(low, "/stickers_used/"):
			f.NotUsed["other Facebook files"]++
		case exports[p.root] != nil && exports[p.root].chats:
			f.NotUsed["pictures and other files"]++
		case p.Size > 0:
			usable = append(usable, p)
		}
	}
	if q.Photos != "" {
		if usable, err = f.more(q.Photos, usable); err != nil {
			return nil, err
		}
	}
	f.photos(usable, q.Zone, step)
	sort.SliceStable(f.Chats, func(i, j int) bool { return f.Chats[i].Started.Before(f.Chats[j].Started) })
	twins := map[string]string{}
	for _, c := range f.Chats {
		if c.Private() || c.Size() < 200 {
			continue // two short greetings are not a copy
		}
		if first, ok := twins[c.words()]; ok {
			c.Twin = first
		} else {
			twins[c.words()] = c.Key()
		}
	}
	return f, nil
}

func newer(a, b *Chat) bool {
	if !a.Last.Equal(b.Last) {
		return a.Last.After(b.Last)
	}
	if len(a.Messages) != len(b.Messages) {
		return len(a.Messages) > len(b.Messages)
	}
	return a.Size() > b.Size()
}

func reason(err error) string {
	var p *fs.PathError
	if errors.As(err, &p) {
		err = p.Err
	}
	return strings.TrimPrefix(err.Error(), "zip: ")
}

func isProjects(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, "projects.json") || strings.Contains(name, "projects/") || strings.Contains(name, "projects-")
}

func picture(name string) bool {
	return (isPicture(name) || isVideo(name)) && !strings.HasPrefix(path.Base(name), ".") && !strings.HasPrefix(name, "__MACOSX")
}

// export is what the names of its files tell about one ZIP or folder.
type export struct{ facebook, messages, pages, chats bool }

var (
	facebookFile = regexp.MustCompile(`(?:^|[/ ])(?:your_facebook_activity|personal_information/profile_information|messages/(?:inbox|archived_threads|e2ee_cutover|message_requests|filtered_threads))/`)
	pageOfTalk   = regexp.MustCompile(`/messages/[^/]+/[^/]+/message_\d+\.html$`)
	usedFacebook = regexp.MustCompile(`/message_\d+\.json$|/profile_information\.json$|/album/[^/]+\.json$|/posts/[^/]*\.json$`)
)

// judge says when a Facebook export cannot be used.
func (f *Found) judge(exports map[string]*export) {
	var roots []string
	for r := range exports {
		roots = append(roots, r)
	}
	sort.Strings(roots)
	some := len(f.fb.pieces) > 0 // a large export comes in several ZIPs, and only some hold messages
	for _, r := range roots {
		some = some || exports[r].messages
	}
	for _, r := range roots {
		x, name := exports[r], firstOf(r, "the folder")
		switch {
		case x.pages && !x.messages:
			f.Files = append(f.Files, File{Name: name, Problem: "This Facebook export is in HTML. Ask Facebook for it again and choose the format JSON."})
		case x.facebook && !some:
			f.Files = append(f.Files, File{Name: name, Problem: "This Facebook export holds no messages. If you wanted them, ask Facebook again and tick Messages. Encrypted chats come from Messenger's own settings."})
		}
	}
}

// sort decides by name which files are worth reading.
func (f *Found) sort(entries *[]entry, exports map[string]*export, root, name string, open func() (io.ReadCloser, error)) {
	low := strings.ToLower(name)
	base := low[strings.LastIndex(low, "/")+1:]
	base = strings.TrimSpace(base)
	x := exports[root]
	if x == nil {
		x = &export{}
		exports[root] = x
	}
	x.chats = x.chats || strings.HasPrefix(base, "conversations") || base == "chat.html"
	fb := facebookFile.MatchString(low)
	if fb {
		x.facebook = true
		x.messages = x.messages || threadFile.MatchString(low)
		x.pages = x.pages || pageOfTalk.MatchString(low)
	}
	switch {
	case fb && !usedFacebook.MatchString(low):
		if !pageOfTalk.MatchString(low) {
			f.NotUsed["other Facebook files"]++
		}
	case strings.HasPrefix(base, "."), strings.HasPrefix(low, "__macosx"):
	case strings.HasSuffix(base, ".zip"):
		f.Files = append(f.Files, File{Name: name, Problem: "This is a ZIP inside a ZIP. Take it out and put it next to the others."})
	case !strings.HasSuffix(base, ".json"):
		f.NotUsed["pictures and other files"]++
	default:
		switch strings.TrimSuffix(base, ".json") {
		case "users", "user", "user_settings", "login_history", "message_feedback", "model_comparisons", "shared_conversations", "export_manifest", "shopping", "sora":
			f.NotUsed["account and settings files"]++
			return
		case "memories":
			f.NotUsed["Claude memory files"]++
			return
		}
		if strings.Contains(low, "memories/") {
			f.NotUsed["Claude memory files"]++
			return
		}
		*entries = append(*entries, entry{name, open, root})
	}
}

func (f *Found) read(e entry, projects map[string]string, add func(*Chat)) {
	file := File{Name: e.name}
	quiet := true // whether the file has nothing worth a line in the preview
	used := false // by the reader for Facebook, whose files are too many to list
	social := facebookFile.MatchString(strings.ToLower(e.name))
	defer func() {
		if !quiet || file.Problem != "" {
			f.Files = append(f.Files, file)
		} else if !used {
			f.NotUsed["other data files"]++
		}
	}()
	r, err := e.open()
	if err != nil {
		file.Problem = "This cannot be opened: " + reason(err)
		return
	}
	defer r.Close()
	b := bufio.NewReaderSize(r, 1<<20)
	if s, _ := b.Peek(3); string(s) == "\ufeff" {
		b.Discard(3)
	}
	first := byte(0)
	for {
		c, err := b.ReadByte()
		if err == io.EOF {
			file.Problem = "This file is empty."
			return
		}
		if err != nil {
			file.Problem = "This cannot be read: " + reason(err)
			return
		}
		if c > ' ' {
			first = c
			b.UnreadByte()
			break
		}
	}
	seen := 0
	one := func(raw json.RawMessage) {
		seen++
		v, err := parse(raw)
		o := asObj(v)
		if err != nil || o == nil {
			f.NotUnderstood++
			return
		}
		var c *Chat
		switch {
		case o["chat_messages"] != nil:
			c, err = readClaude(o, projects)
		case o["mapping"] != nil:
			c, err = readChatGPT(o)
		case o.list("messages") != nil && o["participants"] != nil:
			f.fb.talk(o, e.name)
			used = true
			return
		case social:
			f.fb.any(o, e.name)
			used = true
			return
		case o["prompt_template"] != nil || isProjects(e.name):
			if n := o.str("name"); n != "" {
				projects[o.str("uuid")] = strings.Join(strings.Fields(clean(n)), " ")
			}
			return
		case o["data_files"] != nil:
			file.Problem = "This holds only download links, not your chats. Download the ZIP files it names instead. The links stop working after a day."
			return
		default:
			if seen > 1 || first == '[' {
				f.NotUnderstood++
			}
			return
		}
		quiet = false
		if file.Service == "" {
			file.Service = c.Service
		}
		if err != nil {
			f.Empty++
			return
		}
		file.Chats++
		c.File = e.name
		add(c)
	}
	d := json.NewDecoder(b)
	switch first {
	case '{':
		var raw json.RawMessage
		if err = d.Decode(&raw); err == nil {
			var in struct{ Conversations []json.RawMessage }
			if json.Unmarshal(raw, &in) == nil && len(in.Conversations) > 0 {
				for _, c := range in.Conversations {
					one(c)
				}
			} else {
				one(raw)
			}
		}
	case '[':
		d.Token()
		for d.More() {
			var raw json.RawMessage
			if err = d.Decode(&raw); err != nil {
				break
			}
			one(raw)
		}
		if err == nil {
			_, err = d.Token()
		}
	default:
		file.Problem = "This is not JSON."
		return
	}
	if err != nil {
		file.Problem = fmt.Sprintf("The file is damaged after chat %d, perhaps because the download stopped. The chats before that were read.", seen)
		if seen == 0 {
			file.Problem = "This is not JSON, or it is damaged from the start."
		}
	}
}
