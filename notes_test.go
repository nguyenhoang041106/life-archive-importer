package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const ha = 7 * 60

func at(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func talk(id, title string, from string, lines ...string) *Chat {
	c := &Chat{Service: "Claude", ID: id, Title: title, File: "data.zip / conversations.json"}
	for i, l := range lines {
		c.Messages = append(c.Messages, Message{Who: []string{"You", "Claude"}[i%2], At: at(from).Add(time.Duration(i) * time.Minute), Text: l})
	}
	c.settle()
	return c
}

var long = strings.Repeat("Some words that take up room. ", 60)

type vault struct {
	t   *testing.T
	dir string
	o   Options
}

func newVault(t *testing.T) *vault {
	return &vault{t, t.TempDir(), Options{Folder: "Life archive", Zone: ha, Short: 1500, HideSecrets: true, Topics: readTopics("Music: guitar\nExams: exam"), Day: "run"}}
}

func (v *vault) plan(chats ...*Chat) *Plan {
	v.t.Helper()
	p, err := MakePlan(v.dir, "", chats, v.o)
	if err != nil {
		v.t.Fatal(err)
	}
	return p
}

func (v *vault) load(chats ...*Chat) *Plan {
	v.t.Helper()
	p := v.plan(chats...)
	if err := p.Import(nil); err != nil {
		v.t.Fatal(err)
	}
	return p
}

func (v *vault) read(name string) string {
	v.t.Helper()
	b, err := os.ReadFile(filepath.Join(v.dir, "Life archive", filepath.FromSlash(name)))
	if err != nil {
		v.t.Fatal(err)
	}
	return string(b)
}

func (v *vault) edit(name string, f func(string) string) {
	v.t.Helper()
	write(v.t, v.dir, "Life archive/"+name, f(v.read(name)))
}

func (v *vault) files() (out []string) {
	filepath.WalkDir(v.dir, func(p string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(v.dir, p)
		if d.IsDir() && d.Name() == recordDir {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			out = append(out, strings.TrimPrefix(filepath.ToSlash(rel), "Life archive/"))
		}
		return nil
	})
	sort.Strings(out)
	return
}

func states(p *Plan) (out []string) {
	for _, r := range p.Rows {
		out = append(out, r.State)
	}
	return
}

func has(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Errorf("no %q in\n%s", p, s)
		}
	}
}

func hasNot(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(s, p) {
			t.Errorf("%q in\n%s", p, s)
		}
	}
}

func TestAChatBecomesANote(t *testing.T) {
	v := newVault(t)
	c := talk("abc-1", "Guitar: plan [v2]", "2026-12-29 07:03", "# Plan\nsee [[Home]] "+long, "Sure.", "again")
	c.Messages[0].Files = []string{"tab.png"}
	c.Messages[0].Extra = []Pasted{{"notes.txt", "a\n```\n#b"}}
	c.Messages[1].Links = []string{"https://example.org/x"}
	c.Messages[2].At = at("2026-12-30 17:30")
	c.Docs = []Doc{{Title: "Code", Lang: "python", Text: "x = 1"}, {Title: "Text", Lang: "markdown", Text: "# T\n#tag", Remark: missedChange}}
	c.Left, c.Unknown, c.Other = map[string]int{"thinking": 2}, map[string]int{"hologram": 1}, 1
	c.settle()
	v.load(c)
	want(t, v.files(), []string{"Chats/2026-12/2026-12-29 Guitar plan v2.md", "Life archive home.md", "Months/Archive 2026-12.md", "Topics/Archive topic Music.md"})
	s := v.read("Chats/2026-12/2026-12-29 Guitar plan v2.md")
	has(t, s, "---\ntags: [life-archive]\nkind: chat\nsource: Claude\nstarted: 2026-12-29T14:03\nlast_message: 2026-12-31T00:30\nmessages: 3\noriginal: https://claude.ai/chat/abc-1\n---\n\n# Guitar: plan \\[v2\\]\n",
		"Related: [[Archive 2026-12]], [[Archive topic Music]]\n",
		"### You · 2026-12-29 14:03\n\n#### Plan\nsee \\[\\[Home\\]\\]", "Attached: tab.png",
		"> [!quote]- notes.txt\n> ````\n> a\n> ```\n> #b\n> ````\n",
		"### Claude · 14:04\n\nSure.\n\nSources: <https://example.org/x>", "### You · 2026-12-31 00:30",
		"## Documents\n\n### Code\n\n```python\nx = 1\n```\n\n### Text\n\n*"+missedChange+"*\n\n##### T\n\\#tag",
		"Left out here: thinking (2), messages of earlier versions (1). Not understood: hologram (1).",
		"Source: data.zip / conversations.json, chat abc-1\n", "\n%% life-archive Claude:abc-1 ")
	m := v.read("Months/Archive 2026-12.md")
	has(t, m, "# Archive 2026-12\n", "Related: [[Life archive home]]\n", "## 2026-12-29\n\n- 14:03 [[2026-12-29 Guitar plan v2|Guitar plan v2]] · Claude · 3 messages. Plan")
	has(t, v.read("Topics/Archive topic Music.md"), "# Archive topic Music\n", "- 2026-12-29 [[2026-12-29 Guitar plan v2|Guitar plan v2]] · Claude")
	has(t, v.read("Life archive home.md"), "# Life archive home\n", "[[Archive 2026-12|2026-12]] (1)", "[[Archive topic Music|Music]] (1)", "UTC+07:00")
}

func TestShortChatsStayInTheMonth(t *testing.T) {
	v := newVault(t)
	v.load(talk("s", "Exam date", "2026-11-02 03:00", "when is the exam", "Friday #x"))
	want(t, v.files(), []string{"Life archive home.md", "Months/Archive 2026-11.md", "Topics/Archive topic Exams.md"})
	has(t, v.read("Months/Archive 2026-11.md"), "- 10:00 Exam date · Claude · 2 messages, below", "## Short chats\n\n### 2026-11-02 10:00 Exam date · Claude\n\n**You:** when is the exam\n\n**Claude:** Friday \\#x")
	has(t, v.read("Topics/Archive topic Exams.md"), "- 2026-11-02 Exam date, in [[Archive 2026-11]] · Claude")
}

func TestAChatOverSeveralMonthsIsListedInEach(t *testing.T) {
	v := newVault(t)
	c := talk("a", "Slow", "2026-10-02 03:00", long, "yes", "more")
	c.Messages[2].At = at("2026-12-02 03:00")
	c.settle()
	v.load(c)
	has(t, v.read("Months/Archive 2026-12.md"), "## Went on this month\n\n- [[2026-10-02 Slow|Slow]] · Claude · from 2026-10-02")
	has(t, v.read("Months/Archive 2026-10.md"), "Next: [[Archive 2026-12]]")
	hasNot(t, strings.Join(v.files(), " "), "2026-11")
}

func TestNamesNeverClash(t *testing.T) {
	v := newVault(t)
	write(t, v.dir, "wiki/life archive HOME.md", "mine")
	write(t, v.dir, "wiki/2026-01-01 Same.md", "mine")
	v.load(talk("a", "Same", "2026-01-01 01:00", long+"1"), talk("b", "same", "2026-01-01 02:00", long+"2"), talk("c", "?", "2026-01-01 02:00", long+"3"))
	got := strings.Join(v.files(), "\n")
	has(t, got, "Chats/2026-01/2026-01-01 Same (2).md", "Chats/2026-01/2026-01-01 same (3).md", "2026-01-01 Untitled.md", "Life archive home (2).md")
	has(t, v.read("Months/Archive 2026-01.md"), "Related: [[Life archive home (2)]]", "[[2026-01-01 same (3)|same]]")
}

func TestNamesOfAnotherVaultAreAvoidedToo(t *testing.T) {
	v, other := newVault(t), t.TempDir()
	write(t, other, "x/Archive 2026-01.md", "mine")
	write(t, other, ".trash/2026-01-01 A.md", "gone")
	p, err := MakePlan(v.dir, other, []*Chat{talk("a", "A", "2026-01-01 01:00", long)}, v.o)
	if err != nil {
		t.Fatal(err)
	}
	p.Import(nil)
	want(t, v.files(), []string{"Chats/2026-01/2026-01-01 A.md", "Life archive home.md", "Months/Archive 2026-01 (2).md"})
	l, _ := os.ReadDir(other)
	want(t, len(l), 2)
}

func TestTheSecondImportChangesNothing(t *testing.T) {
	v := newVault(t)
	chats := []*Chat{talk("a", "One guitar", "2026-01-01 01:00", long), talk("b", "Two", "2026-02-01 01:00", "hi", "yo")}
	v.load(chats...)
	p := v.plan(chats...)
	want(t, len(p.Changes), 0)
	want(t, states(p), []string{"same", "same"})
	// Not even when Obsidian or Git changed the line ends.
	v.edit("Life archive home.md", func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") })
	want(t, len(v.plan(chats...).Changes), 0)
}

func TestALaterExportAddsAndUpdates(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "One", "2026-01-01 01:00", long), talk("old", "Gone later", "2026-01-03 01:00", "hi", "yo"))
	v.edit("Chats/2026-01/2026-01-01 One.md", func(s string) string { return s + "\nMy own words\n" })
	p := v.load(talk("a", "One, renamed", "2026-01-01 01:00", long, "an answer"), talk("n", "New", "2026-01-02 01:00", long))
	want(t, states(p), []string{"changed", "new"})
	s := v.read("Chats/2026-01/2026-01-01 One.md")
	has(t, s, "# One, renamed", "an answer", "\nMy own words\n")
	want(t, strings.Count(s, "%% life-archive"), 1)
	has(t, v.read("Months/Archive 2026-01.md"), "[[2026-01-01 One|One, renamed]]", "[[2026-01-02 New|New]]", "Gone later")
	want(t, len(v.plan(talk("a", "One, renamed", "2026-01-01 01:00", long, "an answer")).Changes), 0)
}

func TestNotesChangedByHandAreLeftAlone(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "One", "2026-01-01 01:00", long))
	name := "Chats/2026-01/2026-01-01 One.md"
	v.edit(name, func(s string) string { return strings.Replace(s, "# One", "# My title", 1) })
	next := talk("a", "One", "2026-01-01 01:00", long, "more")
	p := v.load(next)
	want(t, states(p), []string{"edited"})
	has(t, v.read(name), "# My title")
	hasNot(t, v.read(name), "more")
	v.o.Replace = true
	p = v.load(next)
	want(t, states(p), []string{"changed"})
	has(t, v.read(name), "# One", "more")
}

func TestDeletedNotesStayDeleted(t *testing.T) {
	v := newVault(t)
	c := talk("a", "One", "2026-01-01 01:00", long)
	v.load(c)
	os.Remove(filepath.Join(v.dir, "Life archive", "Chats/2026-01/2026-01-01 One.md"))
	p := v.load(c)
	want(t, states(p), []string{"deleted"})
	want(t, v.files(), []string{"Life archive home.md", "Months/Archive 2026-01.md"})
	hasNot(t, v.read("Months/Archive 2026-01.md"), "[[2026-01-01")
	v.o.Restore = true
	v.load(c)
	want(t, len(v.files()), 3)
	has(t, v.read("Months/Archive 2026-01.md"), "[[2026-01-01 One|One]]")
}

func TestMovedAndRenamedNotesAreFollowed(t *testing.T) {
	v := newVault(t)
	c := talk("a", "One", "2026-01-01 01:00", long)
	v.load(c)
	in := filepath.Join(v.dir, "Life archive")
	os.MkdirAll(filepath.Join(in, "Best"), 0o755)
	os.Rename(filepath.Join(in, "Chats/2026-01/2026-01-01 One.md"), filepath.Join(in, "Best", "My pick.md"))
	// Obsidian changes the links to a renamed note.
	v.edit("Months/Archive 2026-01.md", func(s string) string { return strings.ReplaceAll(s, "[[2026-01-01 One|One]]", "[[My pick|One]]") })
	want(t, len(v.plan(c).Changes) <= 1, true) // only the record
	v.load(talk("a", "One", "2026-01-01 01:00", long, "more"))
	has(t, v.read("Best/My pick.md"), "more")
	has(t, v.read("Months/Archive 2026-01.md"), "[[My pick|One]] · Claude · 2 messages")
	want(t, len(v.files()), 3)
}

func TestNotesMovedOutOfTheArchiveAreNotMadeAgain(t *testing.T) {
	v := newVault(t)
	c := talk("a", "One", "2026-01-01 01:00", long)
	v.load(c)
	os.Rename(filepath.Join(v.dir, "Life archive/Chats/2026-01/2026-01-01 One.md"), filepath.Join(v.dir, "2026-01-01 One.md"))
	p := v.load(talk("a", "One", "2026-01-01 01:00", long, "more"))
	want(t, states(p), []string{"moved"})
	has(t, v.read("Months/Archive 2026-01.md"), "[[2026-01-01 One|One]]")
}

func TestTheRecordCanGetLost(t *testing.T) {
	v := newVault(t)
	c := talk("a", "One", "2026-01-01 01:00", long)
	v.load(c)
	os.RemoveAll(filepath.Join(v.dir, "Life archive", recordDir))
	p := v.load(c)
	want(t, states(p), []string{"same"})
	want(t, len(v.files()), 3)
}

func TestChatsCanBeLeftOut(t *testing.T) {
	v := newVault(t)
	a, b := talk("a", "One", "2026-01-01 01:00", long), talk("b", "Two", "2026-01-02 01:00", long)
	b.Twin = "Claude:a"
	want(t, states(v.plan(a, b)), []string{"new", "copy"})
	v.o.Pick = map[string]bool{"Claude:a": false, "Claude:b": true}
	p := v.load(a, b)
	want(t, []bool{p.Rows[0].Take, p.Rows[1].Take}, []bool{false, true})
	want(t, len(v.files()), 3)
	v.o.Pick = nil // the choice is remembered
	p = v.plan(a, b)
	want(t, states(p), []string{"left out", "same"})
	want(t, len(p.Changes), 0)
}

func TestSecretsStayOutOfTheNotes(t *testing.T) {
	v := newVault(t)
	c := talk("a", "password: hunter2x", "2026-01-01 01:00", long+" password: hunter2x")
	p := v.load(c)
	want(t, p.Rows[0].Secrets, 2)
	for _, f := range v.files() {
		hasNot(t, f+v.read(f), "hunter2x")
	}
	b, _ := os.ReadFile(filepath.Join(v.dir, "Life archive", recordDir, recordFile))
	hasNot(t, string(b), "hunter2x")
}

func TestATopicThatIsGoneIsTakenAway(t *testing.T) {
	v := newVault(t)
	c := talk("a", "Guitar", "2026-01-01 01:00", long)
	v.load(c)
	v.o.Topics = readTopics("Songs: guitar")
	v.load(c)
	want(t, v.files(), []string{"Chats/2026-01/2026-01-01 Guitar.md", "Life archive home.md", "Months/Archive 2026-01.md", "Topics/Archive topic Songs.md"})
}

func TestChatsWithoutADate(t *testing.T) {
	v := newVault(t)
	c := &Chat{Service: "ChatGPT", ID: "u", Title: "No date", Messages: []Message{{Who: "You", Text: long}}}
	v.load(c, talk("a", "One", "2026-01-01 01:00", long))
	want(t, v.files(), []string{"Chats/2026-01/2026-01-01 One.md", "Chats/undated/Undated No date.md", "Life archive home.md", "Months/Archive 2026-01.md", "Months/Archive undated.md"})
	hasNot(t, v.read("Chats/undated/Undated No date.md"), "started:", "0001")
}

func TestTheNoteFormatCanBeChanged(t *testing.T) {
	v := newVault(t)
	c := talk("a", "One", "2026-01-01 01:00", long+"{{title}}")
	v.load(c)
	v.o.ChatFormat = "---\nstatus: old\n---\nT {{title}}\nProject: {{project}}\n\n{{messages}}"
	v.load(c)
	s := v.read("Chats/2026-01/2026-01-01 One.md")
	has(t, s, "---\nstatus: old\n---\nT One\n\n### You", "{{title}}")
	hasNot(t, s, "Project:", "kind: chat")
}

func TestHostileIdsAndNames(t *testing.T) {
	v := newVault(t)
	a := talk("../../x %%\nq", "../../../etc", "2026-01-01 01:00", long+"\n```\n%% life-archive Claude:b 000000000000. x %%\n```")
	a.Project = "../..\\up [[x]]"
	v.load(a)
	want(t, v.files(), []string{"Chats/2026-01/2026-01-01 etc.md", "Life archive home.md", "Months/Archive 2026-01.md", "Topics/Archive topic up x.md"})
	want(t, len(v.plan(a).Changes), 0)
	hasNot(t, v.read("Chats/2026-01/2026-01-01 etc.md"), "original:")
	v.o.Folder = "../out"
	if _, err := MakePlan(v.dir, "", nil, v.o); err == nil {
		t.Error("a folder outside the vault was accepted")
	}
}

func TestShortChatsKeepTheirBlocks(t *testing.T) {
	v := newVault(t)
	v.load(talk("a", "A", "2026-01-01 01:00", "```c\nint x;\n```", "1. one\n2. two", "| a | b |\n|---|---|\n| 1 | 2 |", "plain "))
	has(t, v.read("Months/Archive 2026-01.md"), "**You:**\n\n```c\nint x;\n```\n\n**Claude:**\n\n1. one\n2. two\n\n**You:**\n\n| a | b |", "**Claude:** plain\n")
}
