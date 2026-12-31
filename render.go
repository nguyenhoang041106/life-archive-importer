package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed "settings/chat note.md"
var defaultChatFormat string

//go:embed "settings/list note.md"
var defaultListFormat string

var slot = regexp.MustCompile(`\{\{(\w+)\}\}`)

// fill puts values into a note format. A line whose values are all empty is
// left out. Values are never searched for further slots.
func fill(format string, values map[string]string) string {
	var out []string
	front := false
	for i, line := range strings.Split(strings.TrimSpace(clean(format)), "\n") {
		if strings.TrimSpace(line) == "---" && (i == 0 || front) {
			front = i == 0
			out = append(out, "---")
			continue
		}
		if m := slot.FindAllStringSubmatch(line, -1); len(m) > 0 {
			empty := true
			for _, s := range m {
				empty = empty && values[s[1]] == ""
			}
			if empty {
				continue
			}
		} else if line == "" && len(out) > 0 && out[len(out)-1] == "" {
			continue
		}
		out = append(out, slot.ReplaceAllStringFunc(line, func(s string) string {
			v := values[s[2:len(s)-2]]
			if front {
				return yamlValue(v)
			}
			return v
		}))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

var yamlPlain = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z ]*|\d+|\d{4}-\d\d-\d\d(?:T\d\d:\d\d)?|https://[A-Za-z0-9./_-]+)$`)

func yamlValue(s string) string {
	if s == "" || yamlPlain.MatchString(s) {
		return s
	}
	return strconv.Quote(strings.Join(strings.Fields(s), " "))
}

// A note ends with a mark. Above it stands what this program wrote, with a check
// that tells whether somebody changed it since. Below it is the reader's own.
var markLine = regexp.MustCompile(`(?m)^%% life-archive ([^\s%]+) ([0-9a-f]{12})\.[^\n]*%%[ \t]*$`)

var linkTargets = regexp.MustCompile(`\[\[[^\]\n]*\]\]`)

// check ignores where links point, because Obsidian changes them by itself when
// a note is renamed.
func check(body string) string {
	h := sha256.Sum256([]byte(linkTargets.ReplaceAllString(body, "[[]]")))
	return hex.EncodeToString(h[:6])
}

func withMark(key, body, own string) string {
	return body + "\n\n%% life-archive " + key + " " + check(body) + ". Later imports replace the text above this line. Write your own notes below it. %%\n" + own
}

type parts struct {
	key, body, own string
	touched        bool // the text above the mark was changed by hand
}

func takeApart(text string) (parts, bool) {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	var p parts
	all := markLine.FindAllStringSubmatchIndex(text, -1)
	for _, m := range all {
		p = parts{key: text[m[2]:m[3]], body: strings.TrimRight(text[:m[0]], "\n"), own: strings.TrimPrefix(text[m[1]:], "\n")}
		if check(p.body) == text[m[4]:m[5]] {
			return p, true
		}
	}
	p.touched = true
	return p, len(all) > 0
}

func (b *builder) local(t time.Time) time.Time { return t.In(b.zone) }

func (b *builder) day(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return b.local(t).Format("2006-01-02")
}

func (b *builder) month(t time.Time) string {
	if t.IsZero() {
		return undated
	}
	return b.local(t).Format("2006-01")
}

const undated = "undated"

const tooLong = 50000

func shorten(s string) (string, string) {
	r := []rune(s)
	if len(r) <= tooLong {
		return s, ""
	}
	return string(r[:tooLong]), fmt.Sprintf("*Only the first %d of %d characters are kept here. The rest is in the export file.*", tooLong, len(r))
}

var plainAddress = regexp.MustCompile("^https?://[^\\s<>\"`]+$")

// messages writes the turns of a chat. Short chats stand inside a month note and
// get no headings of their own.
// blockStart fits text that begins with a list, code, a table or the like, which
// would break when it follows a name on the same line.
var blockStart = regexp.MustCompile("^(?:[-+>|#`~]|\\d+[.)]|\\*\\s)")

func (b *builder) messages(c *Chat, short bool) string {
	var out []string
	day := ""
	for _, m := range c.Messages {
		if short {
			text, gap := strings.Trim(safe(m.Text, 4), " \n"), " "
			if blockStart.MatchString(text) {
				gap = "\n\n"
			}
			out = append(out, "**"+inline(m.Who)+":**"+gap+text)
		} else {
			head := "### " + inline(m.Who)
			if !m.At.IsZero() {
				if d := b.day(m.At); d != day {
					day = d
					head += " · " + d + " " + b.local(m.At).Format("15:04")
				} else {
					head += " · " + b.local(m.At).Format("15:04")
				}
			}
			out = append(out, head)
			if m.Text != "" {
				out = append(out, strings.TrimRight(safe(m.Text, 3), " \n"))
			}
		}
		if len(m.Files) > 0 {
			var l []string
			for _, f := range m.Files {
				l = append(l, inline(cut(f, 160)))
			}
			out = append(out, "Attached: "+strings.Join(l, ", "))
		}
		for _, p := range m.Extra {
			text, rest := shorten(p.Text)
			box := "[!quote]- " + inline(cut(p.Name, 160)) + "\n" + fenced(text, "")
			if rest != "" {
				box += "\n" + rest
			}
			out = append(out, "> "+strings.ReplaceAll(box, "\n", "\n> "))
		}
		var l []string
		for _, s := range m.Links {
			if len(l) < 20 && plainAddress.MatchString(s) && !strings.Contains(s, "%%") && !strings.Contains(s, "[[") {
				l = append(l, "<"+s+">")
			}
		}
		if len(l) > 0 {
			out = append(out, "Sources: "+strings.Join(l, " "))
		}
	}
	return strings.Join(out, "\n\n")
}

func documents(c *Chat) string {
	if len(c.Docs) == 0 {
		return ""
	}
	out := []string{"## Documents"}
	for _, d := range c.Docs {
		out = append(out, "### "+inline(d.Title))
		if d.Remark != "" {
			out = append(out, "*"+d.Remark+"*")
		}
		text, rest := shorten(d.Text)
		if d.Lang == "markdown" {
			out = append(out, safe(text, 4))
		} else {
			out = append(out, fenced(text, d.Lang))
		}
		if rest != "" {
			out = append(out, rest)
		}
	}
	return strings.Join(out, "\n\n")
}

func leftOut(c *Chat) string {
	all := map[string]int{}
	for k, n := range c.Left {
		all[k] = n
	}
	s := counts(all)
	if c.Other > 0 {
		if s != "" {
			s += ", "
		}
		s += fmt.Sprintf("messages of earlier versions (%d)", c.Other)
	}
	if s != "" {
		s = "Left out here: " + s + "."
	}
	if len(c.Unknown) > 0 {
		s = strings.TrimSpace(s + " Not understood: " + inline(counts(c.Unknown)) + ".")
	}
	return s
}

func (b *builder) chatNote(w *work, k *Kept) string {
	c := w.chat
	var related []string
	for _, m := range k.months() {
		related = append(related, b.link("month:"+m, ""))
	}
	for _, t := range k.Topics {
		related = append(related, b.link(topicKey(t), ""))
	}
	clock := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return b.local(t).Format("2006-01-02T15:04")
	}
	s := fill(b.o.ChatFormat, map[string]string{
		"title": inline(c.Title), "service": c.Service, "started": clock(c.Started), "last": clock(c.Last),
		"count": strconv.Itoa(len(c.Messages)), "original": c.Original(), "project": inline(c.Project),
		"related": strings.Join(related, ", "), "messages": w.messages, "documents": w.documents,
		"left": leftOut(c), "file": inline(c.File), "id": inline(cut(c.ID, 80)),
	})
	return strings.ReplaceAll(s, "%% life-archive", "%% life archive")
}

func (b *builder) listNote(kind, title, related, body string) string {
	return fill(b.o.ListFormat, map[string]string{"kind": kind, "title": inline(title), "related": related, "body": body})
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

func (b *builder) monthNote(m string, all []*Kept) string {
	var days, on, short []string
	n, day := 0, ""
	for _, k := range all {
		if _, in := k.Months[m]; !in {
			continue
		}
		n++
		if k.first() != m {
			on = append(on, "- "+b.link(k.Key, k.Title)+" · "+k.Service+" · from "+b.day(k.Started))
			continue
		}
		if d := b.day(k.Started); d != day {
			day = d
			days = append(days, "\n## "+d+"\n")
		}
		line := "- "
		if !k.Started.IsZero() {
			line += b.local(k.Started).Format("15:04") + " "
		}
		line += b.link(k.Key, k.Title) + " · " + k.Service + " · " + plural(k.Count, "message")
		if k.Short != "" {
			line += ", below"
			head := inline(k.Title) + " · " + k.Service
			if !k.Started.IsZero() {
				head = b.local(k.Started).Format("2006-01-02 15:04") + " " + head
			}
			short = append(short, "### "+head+"\n\n"+k.Short)
		} else if k.Opening != "" {
			line += ". " + inline(k.Opening)
		}
		days = append(days, line)
	}
	body := plural(n, "chat") + "." + b.privateArea("pmonth:"+m) + "\n"
	if len(on) > 0 {
		body += "\n## Went on this month\n\n" + strings.Join(on, "\n") + "\n"
	}
	body += strings.Join(days, "\n")
	if len(short) > 0 {
		body += "\n\n## Short chats\n\n" + strings.Join(short, "\n\n")
	}
	related := b.link("home:", "")
	if i := sort.SearchStrings(b.months, m); m != undated {
		if i > 0 {
			related += ". Before: " + b.link("month:"+b.months[i-1], "")
		}
		if i+1 < len(b.months) && b.months[i+1] != undated {
			related += ". Next: " + b.link("month:"+b.months[i+1], "")
		}
	}
	return b.listNote("month", b.name("month:"+m), related, body)
}

// privateArea leads to a private note, if there is one, and says nothing of it.
func (b *builder) privateArea(key string) string {
	if b.names[key] == "" {
		return ""
	}
	return "\n\nPrivate area: " + b.link(key, "")
}

func (b *builder) topicNote(key string, all []*Kept) string {
	var out []string
	for i := len(all) - 1; i >= 0; i-- {
		k := all[i]
		for _, t := range k.Topics {
			if topicKey(t) != key {
				continue
			}
			line := "- " + strings.TrimSpace(b.day(k.Started)+" "+b.link(k.Key, k.Title))
			if k.Short != "" {
				line += ", in " + b.link("month:"+k.first(), "")
			}
			out = append(out, line+" · "+k.Service)
			break
		}
	}
	return b.listNote("topic", b.name(key), b.link("home:", ""), plural(len(out), "chat")+", newest first.\n\n"+strings.Join(out, "\n"))
}

func (b *builder) homeNote(all []*Kept) string {
	inMonth, inTopic, service := map[string]int{}, map[string]int{}, map[string]int{}
	for _, k := range all {
		service[k.Service]++
		inMonth[k.first()] += 0
		for m := range k.Months {
			inMonth[m]++
		}
		seen := map[string]bool{}
		for _, t := range k.Topics {
			if !seen[topicKey(t)] {
				seen[topicKey(t)] = true
				inTopic[topicKey(t)]++
			}
		}
	}
	if len(all) == 0 {
		return b.listNote("home", b.name("home:"), "", strings.TrimSpace(b.privateArea("phome:")))
	}
	body := plural(len(all), "chat") + ": " + counts(service) + ". Times are " + zoneName(b.record.Zone) + "." + b.privateArea("phome:") + "\n\n## Months\n"
	year := ""
	for i := len(b.months) - 1; i >= 0; i-- {
		m := b.months[i]
		y, _, _ := strings.Cut(m, "-")
		if y != year {
			year = y
			body += "\n- "
			if m != undated {
				body += y + ": "
			}
		} else {
			body += ", "
		}
		body += b.link("month:"+m, m) + fmt.Sprintf(" (%d)", inMonth[m])
	}
	if len(inTopic) > 0 {
		var keys []string
		for k := range inTopic {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if inTopic[keys[i]] != inTopic[keys[j]] {
				return inTopic[keys[i]] > inTopic[keys[j]]
			}
			return keys[i] < keys[j]
		})
		body += "\n\n## Topics\n\n"
		for i, k := range keys {
			if i > 0 {
				body += "\n"
			}
			body += "- " + b.link(k, b.topicNames[k]) + fmt.Sprintf(" (%d)", inTopic[k])
		}
	}
	return b.listNote("home", b.name("home:"), "", body)
}

func zoneName(minutes int) string {
	sign := '+'
	if minutes < 0 {
		sign, minutes = '-', -minutes
	}
	return fmt.Sprintf("UTC%c%02d:%02d", sign, minutes/60, minutes%60)
}
