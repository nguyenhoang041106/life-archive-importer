package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const messenger, posts = "Messenger", "Facebook"

// Facebook writes each byte of a character as a character of its own. mend puts
// them together again and leaves text alone that is right already.
func mend(s string) string {
	b, high := make([]byte, 0, len(s)), false
	for _, r := range s {
		if r > 0xff {
			return s
		}
		high = high || r >= 0x80
		b = append(b, byte(r))
	}
	if !high || !utf8.Valid(b) {
		return s
	}
	return string(b)
}

func mendAll(v any) any {
	switch v := v.(type) {
	case string:
		return mend(v)
	case []any:
		for i := range v {
			v[i] = mendAll(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = mendAll(v[k])
		}
	}
	return v
}

// piece is one file of a conversation. A long conversation has many.
type piece struct {
	file, id, box, title string
	people               []string
	group, encrypted     bool
	messages             []Message
}

// facebook collects what lies spread over many files, and over several exports.
type facebook struct {
	names  []string // the owner's name, from the profile
	pieces []*piece
	posts  []*piece
	facts  map[string]obj // what an export says about a picture, by its address
	albums map[string]string
}

var threadFile = regexp.MustCompile(`(?:^|/)messages/([^/]+)/([^/]+)/message_\d+\.json$`)

var threadNumber = regexp.MustCompile(`^\d+$`)

func (b *facebook) talk(o obj, file string) {
	o = asObj(mendAll(map[string]any(o)))
	p := &piece{file: file, title: strings.TrimSpace(o.str("title", "threadName"))}
	if m := threadFile.FindStringSubmatch(file); m != nil {
		p.box, p.id = m[1], m[2]
		if i := strings.LastIndex(p.id, "_"); i >= 0 && i < len(p.id)-1 {
			p.id = p.id[i+1:]
		}
	}
	for _, v := range o.list("participants") {
		name, ok := v.(string)
		p.encrypted = p.encrypted || ok
		if !ok {
			name = asObj(v).str("name")
		}
		p.people = append(p.people, person(name))
	}
	if o["threadName"] != nil {
		p.encrypted = true
		if i := strings.LastIndex(p.title, "_"); i > 0 && threadNumber.MatchString(p.title[i+1:]) {
			p.title = p.title[:i]
		}
	}
	p.group = o["joinable_mode"] != nil || strings.HasPrefix(o.str("thread_type"), "RegularGroup")
	for _, v := range o.list("messages") {
		if m := asObj(v); m != nil {
			p.messages = append(p.messages, b.message(m))
		}
	}
	if n := len(p.messages); n > 1 && p.messages[0].ms >= p.messages[n-1].ms {
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			p.messages[i], p.messages[j] = p.messages[j], p.messages[i]
		}
	}
	b.pieces = append(b.pieces, p)
}

func person(name string) string {
	if name = strings.Join(strings.Fields(clean(name)), " "); name == "" {
		return "Facebook user"
	}
	return name
}

// Fields of a message that are used, or that say nothing a reader misses.
var messageFields = map[string]bool{"sender_name": true, "senderName": true, "timestamp_ms": true, "timestamp": true, "content": true, "text": true,
	"type": true, "photos": true, "videos": true, "gifs": true, "audio_files": true, "files": true, "media": true, "sticker": true, "share": true,
	"reactions": true, "call_duration": true, "is_unsent": true, "isUnsent": true, "is_geoblocked_for_viewer": true, "is_taken_down": true,
	"bumped_message_metadata": true, "is_unsent_image_by_messenger_kid_parent": true}

func (b *facebook) message(o obj) Message {
	m := Message{Who: person(o.str("sender_name", "senderName")), At: o.when("timestamp_ms", "timestamp"), Text: strings.TrimSpace(o.str("content", "text"))}
	m.ms, _ = strconv.ParseInt(o.str("timestamp_ms", "timestamp"), 10, 64)
	add := func(kind string, v obj) {
		uri := v.str("uri")
		if uri == "" {
			return
		}
		name := path.Base(strings.SplitN(uri, "?", 2)[0])
		if kind == "" {
			switch {
			case isVideo(name):
				kind = "video"
			case isPicture(name):
				kind = "photo"
			default:
				kind = "file"
			}
		}
		if kind == "sticker" {
			m.Files = append(m.Files, kind)
		} else {
			m.Files = append(m.Files, kind+" "+name)
		}
		m.uris = append(m.uris, uri)
		b.fact(uri, v, "")
	}
	for _, x := range [][2]string{{"photos", "photo"}, {"videos", "video"}, {"gifs", "GIF"}, {"audio_files", "voice message"}, {"files", "file"}, {"media", ""}} {
		for _, v := range o.list(x[0]) {
			add(x[1], asObj(v))
		}
	}
	add("sticker", o.obj("sticker"))
	share := o.obj("share")
	if s := share.str("link"); s != "" {
		m.Links = append(m.Links, s)
	}
	if s := strings.TrimSpace(share.str("share_text")); s != "" && s != m.Text {
		m.Small = append(m.Small, "Shared: "+s)
	}
	if n, err := strconv.Atoi(o.str("call_duration")); err == nil && n > 0 {
		m.Small = append(m.Small, "lasted "+howLong(n))
	}
	if o.yes("is_unsent") || o.yes("isUnsent") {
		m.Small = append(m.Small, "message taken back")
	}
	for _, v := range o.list("reactions") {
		r := asObj(v)
		if s := r.str("reaction"); s != "" {
			m.reactions = append(m.reactions, [2]string{s, person(r.str("actor"))})
		}
	}
	var rest []string
	for k := range o {
		if !messageFields[k] && says(o[k]) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		m.strange = append(m.strange, "field "+k)
		s, ok := o[k].(string)
		if !ok {
			raw, _ := json.Marshal(o[k])
			s = string(raw)
		}
		m.Small = append(m.Small, k+": "+cut(clean(s), 300))
	}
	return m
}

func howLong(seconds int) string {
	switch {
	case seconds >= 3600:
		return fmt.Sprintf("%d h %d min", seconds/3600, seconds/60%60)
	case seconds >= 60:
		return fmt.Sprintf("%d min %d s", seconds/60, seconds%60)
	}
	return fmt.Sprintf("%d s", seconds)
}

// says tells whether a value holds anything.
func says(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return strings.TrimSpace(v) != ""
	case json.Number:
		return v.String() != "0"
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

// fact keeps what an export says about a picture.
func (b *facebook) fact(uri string, o obj, album string) {
	if b.facts == nil {
		b.facts, b.albums = map[string]obj{}, map[string]string{}
	}
	uri = strings.ToLower(uri)
	if have := b.facts[uri]; have == nil || len(o) > len(have) {
		b.facts[uri] = o
	}
	if album != "" {
		b.albums[uri] = album
	}
}

// pictures looks for descriptions of pictures anywhere in a value.
func (b *facebook) pictures(v any, album string) {
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			b.pictures(x, album)
		}
	case map[string]any:
		o := obj(v)
		if u := o.str("uri"); u != "" {
			b.fact(u, o, album)
		}
		if o["photos"] != nil && album == "" {
			album = o.str("name")
		}
		for _, x := range v {
			b.pictures(x, album)
		}
	}
}

// any reads the other files of an export: the profile, albums and posts.
func (b *facebook) any(o obj, file string) {
	o = asObj(mendAll(map[string]any(o)))
	for _, k := range []string{"profile_v2", "profile"} {
		if n := o.obj(k).obj("name").str("full_name"); n != "" {
			b.names = append(b.names, n)
			return
		}
	}
	if o["timestamp"] != nil && (o["data"] != nil || o["attachments"] != nil) {
		b.post(o, file)
		return
	}
	b.pictures(map[string]any(o), "")
}

func (b *facebook) post(o obj, file string) {
	b.pictures(map[string]any(o), "")
	m := Message{Who: "You", At: o.when("timestamp")}
	m.ms = m.At.UnixMilli()
	for _, v := range o.list("data") {
		if s := strings.TrimSpace(asObj(v).str("post")); s != "" {
			m.Text = strings.TrimSpace(m.Text + "\n\n" + s)
		}
	}
	for _, a := range o.list("attachments") {
		for _, v := range asObj(a).list("data") {
			d := asObj(v)
			if u := d.obj("external_context").str("url"); u != "" {
				m.Links = append(m.Links, u)
			}
			if s := d.obj("place").str("name"); s != "" {
				m.Small = append(m.Small, "Place: "+s)
			}
			if s := strings.TrimSpace(d.str("text")); s != "" {
				m.Small = append(m.Small, s)
			}
			if u := d.obj("media").str("uri"); u != "" {
				kind := "photo "
				if isVideo(u) {
					kind = "video "
				}
				m.Files, m.uris = append(m.Files, kind+path.Base(u)), append(m.uris, u)
			}
		}
	}
	if m.Text == "" && len(m.Links) == 0 && len(m.Files) == 0 && len(m.Small) == 0 {
		return
	}
	if s := o.str("title"); s != "" {
		m.Small = append([]string{s}, m.Small...)
	}
	if n := len(b.posts); n == 0 || b.posts[n-1].file != file {
		b.posts = append(b.posts, &piece{file: file})
	}
	p := b.posts[len(b.posts)-1]
	p.messages = append(p.messages, m)
}

// owner finds the name that the exports belong to: the profile's own, or else
// the one that is in more conversations than any other. It never guesses
// between two.
func (b *facebook) owner(given string) map[string]bool {
	me := map[string]bool{}
	names := b.names
	if strings.TrimSpace(given) != "" {
		names = strings.Split(given, ",")
	}
	for _, n := range names {
		if n = fold(person(n)); n != "facebook user" {
			me[n] = true
		}
	}
	if len(me) > 0 {
		return me
	}
	votes, seen := map[string]int{}, map[string]bool{}
	for _, p := range b.pieces {
		if at := path.Dir(p.file) + p.title; seen[at] {
			continue
		} else {
			seen[at] = true
		}
		for _, n := range p.people {
			votes[fold(n)]++
			// A conversation of two is called after the other person.
			if len(p.people) == 2 && p.people[0] != p.people[1] && p.title != n && (p.title == p.people[0] || p.title == p.people[1]) {
				votes[fold(n)]++
			}
		}
	}
	best, second, name := 0, 0, ""
	for n, v := range votes {
		if v > best {
			best, second, name = v, best, n
		} else if v > second {
			second = v
		}
	}
	if best > second && name != "facebook user" {
		me[name] = true
	}
	return me
}

// talks joins the pieces into conversations. name is the owner as the exports
// write it.
func (b *facebook) talks(given string) (all []*Chat, name string) {
	me := b.owner(given)
	type one struct {
		pieces   []*piece
		ids      []string
		others   []string
		group    bool
		anchored bool // part of the usual inbox, where a number stands for one person
	}
	key := func(names []string) string {
		l := make([]string, len(names))
		for i, n := range names {
			l[i] = fold(n)
		}
		sort.Strings(l)
		return strings.Join(l, "\n")
	}
	byID := map[string]*one{}
	var list []*one
	for _, p := range b.pieces {
		o := byID[p.id]
		if o == nil || p.id == "" {
			o = &one{}
			list = append(list, o)
			if p.id != "" {
				byID[p.id], o.ids = o, []string{p.id}
			}
		}
		o.pieces = append(o.pieces, p)
		o.anchored = o.anchored || p.id != "" && p.box != "e2ee_cutover"
		o.group = o.group || p.group
	}
	for _, o := range list {
		seen := map[string]bool{}
		for _, p := range o.pieces {
			for _, n := range p.people {
				if me[fold(n)] {
					name = n
				} else if !seen[n] {
					seen[n] = true
					o.others = append(o.others, n)
				}
			}
		}
		o.group = o.group || len(o.others) > 2 || len(o.others) == 2 && len(me) > 0
	}
	// Encrypted chats have no number, or another one. They belong to the usual
	// conversation with the same people when there is exactly one.
	home := map[string][]*one{}
	where := func(o *one) string {
		if o.group {
			return "group\n" + fold(o.pieces[0].title) + "\n" + key(o.others)
		}
		return "one\n" + key(o.others)
	}
	var done []*one
	for _, o := range list {
		if o.anchored {
			home[where(o)] = append(home[where(o)], o)
			done = append(done, o)
		}
	}
	loose := map[string]*one{}
	for _, o := range list {
		if o.anchored {
			continue
		}
		k := where(o)
		to := loose[k]
		if len(home[k]) == 1 {
			to = home[k][0]
		}
		if to == nil {
			loose[k] = o
			done = append(done, o)
			continue
		}
		to.pieces, to.ids = append(to.pieces, o.pieces...), append(to.ids, o.ids...)
	}
	for _, o := range done {
		c := &Chat{Service: messenger, IDs: o.ids, Group: o.group, Ask: true}
		if len(o.ids) > 0 {
			c.ID = o.ids[0]
		} else {
			h := sha256.Sum256([]byte(where(o)))
			c.ID = "n" + hex.EncodeToString(h[:10])
		}
		c.People = o.others
		newest := int64(-1)
		for _, p := range o.pieces {
			if n := len(p.messages); n > 0 && p.messages[n-1].ms > newest {
				newest, c.File = p.messages[n-1].ms, p.file
				if p.title != "" {
					c.Title = p.title
				}
			}
			c.Ask = c.Ask && (p.box == "message_requests" || p.box == "filtered_threads")
		}
		switch {
		case !o.group && len(o.others) == 1:
			c.Title = o.others[0]
		case c.Title == "":
			c.Title = cut(strings.Join(o.others, ", "), 60)
		}
		c.Messages = join(o.pieces, c)
		for i := range c.Messages {
			m := &c.Messages[i]
			if me[fold(m.Who)] {
				m.Who = "You"
			}
			var l []string
			for _, r := range m.reactions {
				if me[fold(r[1])] {
					r[1] = "You"
				}
				l = append(l, r[0]+" "+r[1])
			}
			if len(l) > 0 {
				m.Small = append(m.Small, strings.Join(l, ", "))
			}
		}
		all = append(all, c)
	}
	if len(b.posts) > 0 {
		c := &Chat{Service: posts, ID: "posts", Title: "Facebook posts", File: b.posts[0].file}
		c.Messages = join(b.posts, c)
		all = append(all, c)
	}
	return all, name
}

// join puts messages in order. The same message in two files is kept once, but
// one that a single file holds twice was sent twice.
func join(pieces []*piece, c *Chat) []Message {
	type same struct {
		who  string
		ms   int64
		text string
	}
	most := map[same]int{}
	var all []Message
	for _, p := range pieces {
		here := map[same]int{}
		for _, m := range p.messages {
			k := same{m.Who, m.ms, m.Text}
			if m.Text == "" {
				k.text = fmt.Sprint(len(m.Files), "\n", len(m.Small) > 0)
			}
			if here[k]++; here[k] <= most[k] {
				continue
			}
			most[k] = here[k]
			if m.Text == "" && len(m.Files) == 0 && len(m.Small) == 0 && len(m.Links) == 0 {
				c.left("messages without content")
				continue
			}
			for _, s := range m.strange {
				c.unknown(s)
			}
			all = append(all, m)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].ms < all[j].ms })
	return all
}
