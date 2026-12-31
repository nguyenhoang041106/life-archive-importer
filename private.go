package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Everything that comes from other people is kept below this folder, and only
// there. Notes outside it say that a private note exists, and nothing more.
const privateDir = "Private"

// Talk is what the archive remembers of one conversation, enough to write every
// list again when a later export no longer holds it.
type Talk struct {
	Key     string           `json:"-"`
	Service string           `json:"service"`
	Name    string           `json:"name"`
	IDs     []string         `json:"ids,omitempty"`
	People  []string         `json:"people,omitempty"`
	Group   bool             `json:"group,omitempty"`
	Left    string           `json:"left,omitempty"`
	Parts   map[string]*Part `json:"parts"` // by month
}

// Part is one month of a conversation.
type Part struct {
	Count  int            `json:"count"`
	Mine   int            `json:"mine,omitempty"`
	First  time.Time      `json:"first"`
	Last   time.Time      `json:"last"`
	Days   map[string]int `json:"days,omitempty"`
	Topics []string       `json:"topics,omitempty"`
	Short  string         `json:"short,omitempty"` // the whole month, when it stands in the person's note
}

// Shot is what the archive remembers of one photo or video.
type Shot struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Time    string   `json:"time,omitempty"` // on the clock at home; only the day when no more is known
	Path    string   `json:"path"`
	In      string   `json:"in,omitempty"`
	How     string   `json:"how,omitempty"`
	Album   string   `json:"album,omitempty"`
	Caption string   `json:"caption,omitempty"`
	Talk    string   `json:"talk,omitempty"`
	Also    []string `json:"also,omitempty"`
	Copy    string   `json:"copy,omitempty"` // name of the copy in the archive
}

func sortedKeys[V any](m map[string]V) []string {
	l := make([]string, 0, len(m))
	for k := range m {
		l = append(l, k)
	}
	sort.Strings(l)
	return l
}

func (t *Talk) months() []string { return sortedKeys(t.Parts) }

func (t *Talk) count() (all, mine int) {
	for _, p := range t.Parts {
		all, mine = all+p.Count, mine+p.Mine
	}
	return
}

func (t *Talk) span() (first, last time.Time) {
	for _, p := range t.Parts {
		if !p.First.IsZero() && (first.IsZero() || p.First.Before(first)) {
			first = p.First
		}
		if p.Last.After(last) {
			last = p.Last
		}
	}
	return
}

func (t *Talk) hub() string          { return "talk:" + t.Key }
func (t *Talk) part(m string) string { return "part:" + t.Key + ":" + m }
func (t *Talk) folder() string {
	switch {
	case t.Service == posts:
		return privateDir
	case t.Group:
		return privateDir + "/Groups"
	}
	return privateDir + "/People"
}

// covers tells whether p can take the place of o without losing anything.
func (p *Part) covers(o *Part) bool {
	return p.Count >= o.Count && !p.First.After(o.First) && !p.Last.Before(o.Last)
}

// partWork is the slow part of a month of messages. Pictures and day headings
// are filled in later, because they depend on what else is in the archive.
type partWork struct {
	Part
	text  string
	small bool
	pics  []*Photo
}

const (
	dayMark   = "\x02" // stands before a day heading
	picMark   = "\x01" // around the number of a picture
	embedMark = "\x03" // the same, where its copy can be shown
)

func (b *builder) parts(c *Chat) map[string]*partWork {
	by := map[string][]Message{}
	for _, m := range c.Messages {
		k := b.month(m.At)
		by[k] = append(by[k], m)
	}
	out := map[string]*partWork{}
	for k, l := range by {
		w := &partWork{Part: Part{Count: len(l), First: l[0].At, Last: l[len(l)-1].At, Days: map[string]int{}}}
		w.Topics = privateTopics(l, b.o.Topics)
		size := 0
		for _, m := range l {
			if m.Who == "You" {
				w.Mine++
			}
			if d := b.day(m.At); d != "" {
				w.Days[d]++
			}
			size += len([]rune(m.Text))
			for _, s := range m.Small {
				size += len([]rune(s))
			}
			size += 40 * len(m.Files)
		}
		w.small = size < b.o.Short
		w.text = strings.ReplaceAll(b.talkText(l, w), "%% life-archive", "%% life archive")
		out[k] = w
	}
	return out
}

func (b *builder) talkText(l []Message, w *partWork) string {
	var out []string
	day := ""
	for _, m := range l {
		if d := b.day(m.At); d != day {
			day = d
			out = append(out, dayMark+d)
		}
		head := "**" + inline(m.Who) + ":**"
		if !m.At.IsZero() {
			head = b.local(m.At).Format("15:04") + " " + head
		}
		small := ""
		if len(m.Small) > 0 {
			var s []string
			for _, x := range m.Small {
				s = append(s, inline(x))
			}
			small = "(" + strings.Join(s, "; ") + ")"
		}
		text := strings.Trim(safe(m.Text, 3), " \n")
		var after []string
		if text != "" {
			gap := " "
			if blockStart.MatchString(text) {
				gap = "\n\n"
			}
			head += gap + text
			if small != "" && gap == " " && !strings.Contains(text, "\n") {
				head += " " + small
				small = ""
			}
		}
		if len(m.Files) > 0 {
			var names []string
			embeds := ""
			for i, f := range m.Files {
				s := inline(cut(f, 160))
				if i < len(m.Pics) && m.Pics[i] != nil {
					n := strconv.Itoa(len(w.pics))
					w.pics = append(w.pics, m.Pics[i])
					s = picMark + n + " " + s + picMark
					embeds += embedMark + n + embedMark
				}
				names = append(names, s)
			}
			after = append(after, strings.Join(names, ", ")+embeds)
		}
		var links []string
		for _, s := range m.Links {
			if plainAddress.MatchString(s) && !strings.Contains(s, "%%") && !strings.Contains(s, "[[") {
				links = append(links, "<"+s+">")
			} else {
				links = append(links, inline(s))
			}
		}
		if len(links) > 0 {
			after = append(after, "Link: "+strings.Join(links, " "))
		}
		if small != "" {
			after = append(after, small)
		}
		for i, s := range after {
			if text == "" && i == 0 {
				head += " " + s
			} else {
				head += "\n\n" + s
			}
		}
		out = append(out, head)
	}
	return strings.Join(out, "\n\n")
}

var picPlace = regexp.MustCompile("\x01(\\d+) ([^\x01]*)\x01|\x03(\\d+)\x03")

// finish fills in the pictures and the day headings.
func (b *builder) finish(w *partWork, heading string) string {
	s := strings.ReplaceAll(w.text, dayMark, heading)
	if len(w.pics) == 0 {
		return s
	}
	return picPlace.ReplaceAllStringFunc(s, func(x string) string {
		m := picPlace.FindStringSubmatch(x)
		n, _ := strconv.Atoi(firstOf(m[1], m[3]))
		p := w.pics[n]
		copied := b.copied[p]
		switch {
		case m[3] != "" && copied != "" && shows(copied):
			return "\n\n![[" + copied + "|300]]"
		case m[3] != "":
			return ""
		case copied != "" && shows(copied):
			return m[2]
		case copied != "":
			return "[[" + copied + "]]"
		}
		return linked(m[2], p.Path, p.In)
	})
}

// shows tells whether Obsidian can show the picture.
func shows(name string) bool {
	switch ending(name) {
	case "heic", "heif", "tif", "tiff":
		return false
	}
	return true
}

// linked is a link to a file outside the vault. A file in a ZIP has none.
func linked(shown, p, in string) string {
	if in != "" {
		return shown + " in " + inline(path.Base(strings.ReplaceAll(p, `\`, "/")))
	}
	return "[" + shown + "](" + address(p) + ")"
}

func address(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	var out strings.Builder
	switch {
	case strings.HasPrefix(p, "//"):
		out.WriteString("file:")
	case strings.HasPrefix(p, "/"):
		out.WriteString("file://")
	default:
		out.WriteString("file:///")
	}
	for i := range len(p) {
		if c := p[i]; c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~/:", c) >= 0 {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "%%%02X", c)
		}
	}
	return out.String()
}

// privateTopics asks for more than the rules for chats do, because small talk
// touches on everything.
func privateTopics(l []Message, rules []topic) []string {
	var said strings.Builder
	for _, m := range l {
		if m.Text != "" && said.Len() < 200000 {
			said.WriteString(cut(m.Text, 4000) + "\n")
		}
	}
	text := tokens(said.String())
	type score struct {
		name string
		n    int
	}
	var all []score
	for _, t := range rules {
		words, n := 0, 0
		for _, w := range t.words {
			if h := hits(text, w); h > 0 {
				words, n = words+1, n+h
			}
		}
		if words >= 2 && n >= 5 {
			all = append(all, score{t.Name, n})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].n > all[j].n })
	var out []string
	for _, s := range all[:min(3, len(all))] {
		out = append(out, s.name)
	}
	return out
}

// same finds the conversation of the archive that each new one belongs to: by a
// number both have, or by the names when one of them has no number and no other
// conversation fits.
func (b *builder) same(chats []*Chat) {
	b.match = map[*Chat]string{}
	number := map[string]string{}
	people := map[string][]string{}
	names := func(group bool, title string, l []string) string {
		l = slices.Clone(l)
		for i := range l {
			l[i] = fold(l[i])
		}
		sort.Strings(l)
		if group {
			l = append(l, "group", fold(title))
		}
		return strings.Join(l, "\n")
	}
	for _, key := range sortedKeys(b.record.Talks) {
		t := b.record.Talks[key]
		for _, id := range t.IDs {
			number[t.Service+":"+id] = key
		}
		if t.Service == messenger {
			n := names(t.Group, t.Name, t.People)
			people[n] = append(people[n], key)
		}
	}
	here := map[string]int{}
	used := map[string]bool{}
	for _, c := range chats {
		if c.Service != messenger {
			continue
		}
		here[names(c.Group, c.Title, c.People)]++
		for _, id := range c.IDs {
			if key := number[c.Service+":"+id]; key != "" && !used[key] && b.match[c] == "" {
				b.match[c], used[key] = key, true
			}
		}
		if key := c.Key(); b.match[c] == "" && b.record.Talks[key] != nil && !used[key] {
			b.match[c], used[key] = key, true
		}
	}
	for _, c := range chats {
		if c.Service != messenger || b.match[c] != "" {
			continue
		}
		n := names(c.Group, c.Title, c.People)
		if l := people[n]; len(l) == 1 && here[n] == 1 && !used[l[0]] && (len(c.IDs) == 0 || len(b.record.Talks[l[0]].IDs) == 0) {
			b.match[c], used[l[0]] = l[0], true
		}
	}
	for _, c := range chats {
		if c.Private() && b.match[c] == "" {
			b.match[c] = c.Key()
		}
	}
	b.talkOf = map[string]string{}
	for c, key := range b.match {
		b.talkOf[c.Key()] = key
	}
}

func (b *builder) outKeys(c *Chat) []string {
	out := []string{c.Key()}
	for _, id := range c.IDs {
		if k := c.Service + ":" + id; plainID(id) && k != out[0] {
			out = append(out, k)
		}
	}
	return out
}

// choose settles whether a private chat comes in, and says what it is if not.
func (b *builder) choose(c *Chat, row *Row, known bool) bool {
	keys := b.outKeys(c)
	out := slices.ContainsFunc(keys, func(k string) bool { return b.record.LeftOut[k] })
	row.Take = known || !c.Ask && !out
	if pick, ok := b.o.Pick[c.Key()]; ok {
		row.Take = pick
	}
	switch {
	case row.Take || known:
		row.State = "same"
		if !known {
			row.State = "new"
		}
	case c.Ask:
		row.State = "request"
	default:
		row.State = "left out"
		b.record.LeftOut[c.Key()] = true
	}
	if row.Take {
		for _, k := range keys {
			delete(b.record.LeftOut, k)
		}
	}
	return row.Take
}

// takeTalk brings a conversation into the record. What the archive already has
// is replaced only by something fuller.
func (b *builder) takeTalk(c *Chat, w *work, row *Row) {
	key := b.match[c]
	old := b.record.Talks[key]
	if !b.choose(c, row, old != nil || b.disk["talk:"+key] != "") {
		return
	}
	c = w.chat
	t := &Talk{Key: key, Service: c.Service, Name: c.Title, IDs: slices.Clone(c.IDs), People: c.People, Group: c.Group, Left: leftOut(c), Parts: map[string]*Part{}}
	if old != nil {
		for _, id := range old.IDs {
			if !slices.Contains(t.IDs, id) {
				t.IDs = append(t.IDs, id)
			}
		}
		for m, p := range old.Parts {
			t.Parts[m] = p
		}
	}
	for m, p := range w.parts {
		o := t.Parts[m]
		if o != nil && !p.covers(o) {
			b.plan.Fuller++
			continue
		}
		n := p.Part
		if p.small && b.disk[t.part(m)] == "" && b.record.Lists[t.part(m)] == "" {
			n.Short = b.finish(p, "#### ")
			if o != nil && o.Short != n.Short {
				row.State = "changed"
			}
		}
		if o == nil && row.State == "same" {
			row.State = "changed"
		}
		t.Parts[m] = &n
	}
	b.record.Talks[key] = t
	b.fresh = append(b.fresh, freshTalk{t, c, w, row})
}

type freshTalk struct {
	t   *Talk
	c   *Chat
	w   *work
	row *Row
}

func shotID(name string, size int64, at string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\n%d\n%s", strings.ToLower(name), size, at)))
	return hex.EncodeToString(h[:8])
}

// takePhotos adds a month of photos to the list that the archive has of it.
func (b *builder) takePhotos(c *Chat, row *Row, seen map[string]bool) {
	month := c.ID
	old := b.record.Photos[month]
	if !b.choose(c, row, old != nil || b.disk["photos:"+month] != "") {
		return
	}
	before := map[string]*Shot{}
	for _, s := range old {
		before[s.ID] = s
	}
	used := map[string]bool{}
	var all []*Shot
	for _, p := range c.Photos {
		s := &Shot{Name: p.Name, Path: p.Path, In: p.In, How: p.How, Album: p.Album, Caption: p.Caption, Talk: b.talkOf[p.Talk], Also: p.Also}
		if b.o.HideSecrets {
			s.Album, _ = noSecrets(s.Album)
			s.Caption, _ = noSecrets(s.Caption)
		}
		if !p.At.IsZero() {
			s.Time = p.local(b.zone).Format("2006-01-02 15:04:05")
			if p.DayOnly {
				s.Time = s.Time[:10]
			}
		}
		s.ID = shotID(p.Name, p.Size, s.Time)
		for n, id := 2, s.ID; used[s.ID]; n++ {
			s.ID = fmt.Sprintf("%s-%d", id, n)
		}
		used[s.ID] = true
		if o := before[s.ID]; o != nil {
			s.Copy = o.Copy
			s.Talk = firstOf(s.Talk, o.Talk)
		}
		b.copyPhoto(p, s, month)
		all = append(all, s)
	}
	for _, s := range old {
		if !used[s.ID] && !seen[s.Path+"\n"+s.In] {
			all = append(all, s)
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Time != all[j].Time {
			return all[i].Time < all[j].Time
		}
		return all[i].Name < all[j].Name
	})
	b.record.Photos[month] = all
	b.freshPhotos[month] = row
}

// copyPhoto plans the copy of a picture, when copies are wanted, and notes under
// which name the archive has one.
func (b *builder) copyPhoto(p *Photo, s *Shot, month string) {
	dir := privateDir + "/Photos/" + month + "/"
	have := func(name string) (int64, bool) {
		n, ok := b.files[strings.ToLower(dir+name)]
		return n, ok
	}
	if s.Copy == "" {
		if !b.o.CopyPhotos || !isPicture(p.Name) {
			return
		}
		when := "undated"
		if len(s.Time) > 10 {
			when = s.Time[:11] + strings.ReplaceAll(s.Time[11:], ":", "")
		} else if s.Time != "" {
			when = s.Time
		}
		dot := strings.LastIndexByte(p.Name, '.')
		stem := when + " " + fileName(p.Name[:dot])
		s.Copy = stem + p.Name[dot:]
		for n := 2; ; n++ {
			size, there := have(s.Copy)
			if !there || size == p.Size && !b.newFiles[strings.ToLower(dir+s.Copy)] {
				break
			}
			s.Copy = fmt.Sprintf("%s (%d)%s", stem, n, p.Name[dot:])
		}
		if _, there := have(s.Copy); !there {
			b.addCopy(p, dir+s.Copy)
		}
	} else if _, there := have(s.Copy); !there {
		if !b.o.Restore || !b.o.CopyPhotos {
			return // the reader deleted it
		}
		b.addCopy(p, dir+s.Copy)
	}
	b.copied[p] = s.Copy
}

func (b *builder) addCopy(p *Photo, to string) {
	b.files[strings.ToLower(to)], b.newFiles[strings.ToLower(to)] = p.Size, true
	b.plan.Changes = append(b.plan.Changes, Change{Path: to, From: p})
	b.plan.Copies++
	b.plan.CopySize += p.Size
}

func (b *builder) allTalks() []*Talk {
	var all []*Talk
	for _, k := range sortedKeys(b.record.Talks) {
		all = append(all, b.record.Talks[k])
	}
	sort.SliceStable(all, func(i, j int) bool {
		x, _ := all[i].span()
		y, _ := all[j].span()
		return x.Before(y)
	})
	return all
}

func (b *builder) hasPrivate() bool { return len(b.record.Talks)+len(b.record.Photos) > 0 }

func privateTopicKey(name string) string { return "p" + topicKey(name) }

// namePrivate settles the names of all private notes.
func (b *builder) namePrivate(set func(key, dir, name string)) {
	if !b.hasPrivate() {
		return
	}
	b.talks = b.allTalks()
	set("phome:", privateDir, "Private home")
	months, topics := map[string]bool{}, map[string]string{}
	for m := range b.record.Photos {
		months[m] = true
	}
	for _, t := range b.talks {
		for m, p := range t.Parts {
			months[m] = true
			for _, name := range p.Topics {
				if k := privateTopicKey(name); topics[k] == "" {
					topics[k] = name
				}
			}
		}
	}
	b.privateMonths, b.privateTopics = sortedKeys(months), topics
	for _, m := range b.privateMonths {
		set("pmonth:"+m, privateDir+"/Months", "Private "+m)
	}
	for _, m := range sortedKeys(b.record.Photos) {
		set("photos:"+m, privateDir+"/Photos", "Photos "+m)
	}
	for _, k := range sortedKeys(topics) {
		set(k, privateDir+"/Topics", "Private topic "+fileName(topics[k]))
	}
	for _, t := range b.talks {
		name := fileName(t.Name)
		if b.taken[sameName(name)] != "" {
			name += " (" + t.Service + ")"
		}
		set(t.hub(), t.folder(), name)
		name = b.name(t.hub())
		for _, m := range t.months() {
			if t.Parts[m].Short == "" {
				set(t.part(m), privateDir+"/Messages/"+name, m+" "+name)
			}
		}
	}
}

// partLink leads to where the messages of a month stand.
func (b *builder) partLink(t *Talk, m, shown string) string {
	if t.Parts[m].Short != "" {
		return b.link(t.hub(), shown)
	}
	return b.link(t.part(m), shown)
}

func worse(a, b string) string {
	order := []string{"same", "moved", "changed", "deleted", "edited"}
	if slices.Index(order, b) > slices.Index(order, a) {
		return b
	}
	return a
}

// privateNotes plans every private note.
func (b *builder) privateNotes() {
	if !b.hasPrivate() {
		return
	}
	list := func(key, body string) string {
		state := b.set(key, b.record.Lists[key], strings.ReplaceAll(body, "%% life-archive", "%% life archive"))
		if state == "edited" {
			b.plan.Aside = append(b.plan.Aside, b.names[key])
		}
		return state
	}
	for _, f := range b.fresh {
		for _, m := range sortedKeys(f.w.parts) {
			p := f.t.Parts[m]
			if p.Short != "" || p.Count != f.w.parts[m].Count {
				continue // it stands in the person's note, or the archive has more
			}
			state := b.set(f.t.part(m), b.record.Lists[f.t.part(m)], b.partNote(f, m))
			if state == "new" {
				state = "changed"
			}
			if f.row.State != "new" {
				f.row.State = worse(f.row.State, state)
			}
		}
	}
	direct := map[string][]*Talk{}
	for _, t := range b.talks {
		if !t.Group && t.Service == messenger {
			direct[t.Name] = append(direct[t.Name], t)
		}
	}
	for _, t := range b.talks {
		list(t.hub(), b.hubNote(t, direct))
	}
	for i, m := range b.privateMonths {
		list("pmonth:"+m, b.privateMonth(i))
	}
	for _, k := range sortedKeys(b.privateTopics) {
		list(k, b.privateTopic(k))
	}
	for _, m := range sortedKeys(b.record.Photos) {
		state := list("photos:"+m, b.photoNote(m))
		if row := b.freshPhotos[m]; row != nil && row.State != "new" {
			row.State = worse(row.State, state)
		}
	}
	list("phome:", b.privateHome())
}

func (b *builder) partNote(f freshTalk, m string) string {
	w, months := f.w.parts[m], f.t.months()
	related := b.link(f.t.hub(), "") + ", " + b.link("pmonth:"+m, "")
	for _, x := range w.Topics {
		related += ", " + b.link(privateTopicKey(x), "")
	}
	i := slices.Index(months, m)
	if i > 0 {
		if p := months[i-1]; f.t.Parts[p].Short == "" {
			related += ". Before: " + b.partLink(f.t, p, "")
		}
	}
	if i+1 < len(months) {
		if p := months[i+1]; f.t.Parts[p].Short == "" {
			related += ". Next: " + b.partLink(f.t, p, "")
		}
	}
	clock := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return b.local(t).Format("2006-01-02T15:04")
	}
	s := fill(strings.ReplaceAll(b.o.ChatFormat, ", chat {{id}}", ""), map[string]string{
		"title": inline(f.t.Name + ", " + m), "service": f.t.Service, "started": clock(w.First), "last": clock(w.Last),
		"count": strconv.Itoa(w.Count), "related": related, "messages": b.finish(w, "## "), "file": inline(f.c.File),
	})
	return strings.ReplaceAll(s, "%% life-archive", "%% life archive")
}

func (b *builder) when(first, last time.Time) string {
	a, z := b.day(first), b.day(last)
	switch {
	case a == "":
		return ""
	case a == z:
		return ", on " + a
	}
	return ", from " + a + " to " + z
}

// byYear lists months under their years.
func byYear(months []string, show func(m, short string) string) string {
	var out strings.Builder
	year := ""
	for i, m := range months {
		y, short, _ := strings.Cut(m, "-")
		switch {
		case i == 0 || y != year:
			year = y
			if i > 0 {
				out.WriteString("\n")
			}
			out.WriteString("- ")
			if m != undated {
				out.WriteString(y + ": ")
			}
		default:
			out.WriteString(", ")
		}
		out.WriteString(show(m, firstOf(short, m)))
	}
	return out.String()
}

func (b *builder) hubNote(t *Talk, direct map[string][]*Talk) string {
	all, mine := t.count()
	kind, body := "person", plural(all, "message")+" on "+t.Service+b.when(t.span())+"."
	if t.Service == posts {
		kind, body = "posts", plural(all, "post")+" of yours"+b.when(t.span())+"."
	} else if mine > 0 {
		body += fmt.Sprintf(" You wrote %d of them.", mine)
	}
	if t.Group {
		kind = "group"
		var l []string
		for _, n := range t.People {
			if d := direct[n]; len(d) == 1 {
				l = append(l, b.link(d[0].hub(), n))
			} else {
				l = append(l, inline(n))
			}
		}
		if len(l) > 0 {
			body += "\n\nMembers: " + strings.Join(l, ", ")
		}
	} else if len(direct[t.Name]) == 1 && t.Service == messenger {
		var l []string
		for _, g := range b.talks {
			if g.Group && slices.Contains(g.People, t.Name) {
				l = append(l, b.link(g.hub(), g.Name))
			}
		}
		if len(l) > 0 {
			body += "\n\nGroups with this person: " + strings.Join(l, ", ")
		}
	}
	body += "\n\n## Months\n\n" + byYear(t.months(), func(m, short string) string {
		if t.Parts[m].Short == "" {
			short = b.link(t.part(m), short)
		}
		return fmt.Sprintf("%s (%d)", short, t.Parts[m].Count)
	})
	first := true
	for _, m := range t.months() {
		if s := t.Parts[m].Short; s != "" {
			if first {
				body += "\n\n## Short months"
				first = false
			}
			body += "\n\n### " + m + "\n\n" + s
		}
	}
	if t.Left != "" {
		body += "\n\n" + t.Left
	}
	return b.listNote(kind, t.Name, b.link("phome:", ""), body)
}

func (b *builder) privateMonth(i int) string {
	m := b.privateMonths[i]
	var here []*Talk
	n := 0
	days := map[string][]*Talk{}
	for _, t := range b.talks {
		if p := t.Parts[m]; p != nil {
			here = append(here, t)
			n += p.Count
			for d := range p.Days {
				days[d] = append(days[d], t)
			}
		}
	}
	most := func(l []*Talk, count func(*Part) int) {
		sort.SliceStable(l, func(i, j int) bool { return count(l[i].Parts[m]) > count(l[j].Parts[m]) })
	}
	most(here, func(p *Part) int { return p.Count })
	var body []string
	if n > 0 {
		body = append(body, plural(n, "message")+" in "+plural(len(here), "conversation")+".")
	}
	if l := b.record.Photos[m]; len(l) > 0 {
		body = append(body, fmt.Sprintf("Photos: %s (%d)", b.link("photos:"+m, ""), len(l)))
	}
	if n > 0 {
		var l []string
		for _, t := range here {
			l = append(l, "- "+b.partLink(t, m, t.Name)+" · "+plural(t.Parts[m].Count, "message"))
		}
		body = append(body, "## Conversations", strings.Join(l, "\n"))
		l = nil
		for _, d := range sortedKeys(days) {
			most(days[d], func(p *Part) int { return p.Days[d] })
			var who []string
			for i, t := range days[d] {
				if i == 12 {
					who = append(who, fmt.Sprintf("and %d more", len(days[d])-i))
					break
				}
				who = append(who, fmt.Sprintf("%s (%d)", inline(t.Name), t.Parts[m].Days[d]))
			}
			l = append(l, "- "+d+": "+strings.Join(who, ", "))
		}
		if len(l) > 0 {
			body = append(body, "## Days", strings.Join(l, "\n"))
		}
	}
	related := b.link("phome:", "")
	if m != undated {
		if i > 0 {
			related += ". Before: " + b.link("pmonth:"+b.privateMonths[i-1], "")
		}
		if i+1 < len(b.privateMonths) && b.privateMonths[i+1] != undated {
			related += ". Next: " + b.link("pmonth:"+b.privateMonths[i+1], "")
		}
	}
	return b.listNote("private month", b.name("pmonth:"+m), related, strings.Join(body, "\n\n"))
}

func (b *builder) privateTopic(key string) string {
	type at struct {
		t *Talk
		m string
	}
	var l []at
	for _, t := range b.talks {
		for m, p := range t.Parts {
			if slices.ContainsFunc(p.Topics, func(s string) bool { return privateTopicKey(s) == key }) {
				l = append(l, at{t, m})
			}
		}
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].m != l[j].m {
			return l[i].m > l[j].m
		}
		return b.name(l[i].t.hub()) < b.name(l[j].t.hub())
	})
	var out []string
	for _, x := range l {
		if x.t.Parts[x.m].Short != "" {
			out = append(out, "- "+x.m+" "+b.link(x.t.hub(), x.t.Name))
		} else {
			out = append(out, "- "+b.link(x.t.part(x.m), ""))
		}
	}
	return b.listNote("private topic", b.name(key), b.link("phome:", ""), "Months of messages that touch on this, newest first.\n\n"+strings.Join(out, "\n"))
}

func (b *builder) photoNote(m string) string {
	var out []string
	pictures, videos, day := 0, 0, ""
	for _, s := range b.record.Photos[m] {
		if isVideo(s.Name) {
			videos++
		} else {
			pictures++
		}
		clock := ""
		if len(s.Time) >= 10 {
			if d := s.Time[:10]; d != day {
				day = d
				out = append(out, "\n## "+d+"\n")
			}
			if len(s.Time) > 10 {
				clock = s.Time[11:16] + " "
			}
		}
		about, below := linked(inline(s.Name), s.Path, s.In), ""
		if s.Copy != "" {
			if _, here := b.files[strings.ToLower(privateDir+"/Photos/"+m+"/"+s.Copy)]; here {
				if about = "[[" + s.Copy + "]]"; shows(s.Copy) {
					about, below = inline(s.Name), "\n  ![["+s.Copy+"|400]]"
				}
			}
		}
		for _, x := range []string{s.Album, s.Caption} {
			if x != "" {
				about += " · " + inline(x)
			}
		}
		if t := b.record.Talks[s.Talk]; t != nil {
			about += " · " + firstOf(s.How, "sent") + ", with " + b.link(t.hub(), t.Name)
		} else if s.How != "" {
			about += " · " + s.How
		}
		if n := len(s.Also); n > 0 {
			word := "copies"
			if n == 1 {
				word = "copy"
			}
			about += fmt.Sprintf(" · %d exact %s: %s", n, word, inline(strings.Join(s.Also, "; ")))
		}
		out = append(out, "- "+clock+about+below)
	}
	var n []string
	if pictures > 0 {
		n = append(n, plural(pictures, "photo"))
	}
	if videos > 0 {
		n = append(n, plural(videos, "video"))
	}
	return b.listNote("photos", b.name("photos:"+m), b.link("phome:", "")+", "+b.link("pmonth:"+m, ""), strings.Join(n, " and ")+".\n\n"+strings.TrimLeft(strings.Join(out, "\n"), "\n"))
}

func (b *builder) privateHome() string {
	var n []string
	var people, groups, other []*Talk
	messages, inMonth := 0, map[string]int{}
	for _, t := range b.talks {
		all, _ := t.count()
		for m, p := range t.Parts {
			inMonth[m] += p.Count
		}
		switch {
		case t.Service == posts:
			other = append(other, t)
			continue
		case t.Group:
			groups = append(groups, t)
		default:
			people = append(people, t)
		}
		messages += all
	}
	if messages > 0 {
		n = append(n, plural(messages, "message"))
	}
	if len(people) == 1 {
		n = append(n, "1 person")
	} else if len(people) > 1 {
		n = append(n, fmt.Sprintf("%d people", len(people)))
	}
	if len(groups) > 0 {
		n = append(n, plural(len(groups), "group"))
	}
	shots := 0
	for _, l := range b.record.Photos {
		shots += len(l)
	}
	if shots > 0 {
		n = append(n, plural(shots, "photo")+" and videos")
	}
	if shots == 1 {
		n[len(n)-1] = "1 photo or video"
	}
	var body []string
	if len(n) > 0 {
		body = append(body, strings.Join(n, ", ")+". Times are "+zoneName(b.record.Zone)+".")
	}
	section := func(title string, l []*Talk) {
		if len(l) == 0 {
			return
		}
		sort.SliceStable(l, func(i, j int) bool {
			_, x := l[i].span()
			_, y := l[j].span()
			return x.After(y)
		})
		var out []string
		for _, t := range l {
			all, _ := t.count()
			first, last := t.span()
			s := "- " + b.link(t.hub(), t.Name) + " · " + plural(all, map[bool]string{true: "post", false: "message"}[t.Service == posts])
			if b.day(first) != b.day(last) {
				s += ", the last on " + b.day(last)
			} else {
				s += b.when(first, last)
			}
			out = append(out, s)
		}
		body = append(body, "## "+title, strings.Join(out, "\n"))
	}
	section("People", people)
	section("Groups", groups)
	section("Your own", other)
	back := func(l []string) []string { l = slices.Clone(l); slices.Reverse(l); return l }
	body = append(body, "## Months", byYear(back(b.privateMonths), func(m, _ string) string {
		s := b.link("pmonth:"+m, m)
		if inMonth[m] > 0 {
			s += fmt.Sprintf(" (%d)", inMonth[m])
		}
		return s
	}))
	if len(b.privateTopics) > 0 {
		var l []string
		for _, k := range sortedKeys(b.privateTopics) {
			l = append(l, "- "+b.link(k, b.privateTopics[k]))
		}
		body = append(body, "## Topics", strings.Join(l, "\n"))
	}
	if shots > 0 {
		body = append(body, "## Photos", byYear(back(sortedKeys(b.record.Photos)), func(m, _ string) string {
			return fmt.Sprintf("%s (%d)", b.link("photos:"+m, m), len(b.record.Photos[m]))
		}))
	}
	return b.listNote("private home", b.name("phome:"), b.link("home:", ""), strings.Join(body, "\n\n"))
}
