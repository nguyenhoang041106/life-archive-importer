package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// chatted makes a conversation. Each line is "2026-12-03 08:15 name: text", in UTC+7.
func chatted(id, name string, lines ...string) *Chat {
	c := &Chat{Service: messenger, ID: id, IDs: []string{id}, Title: name, People: []string{name}, File: "fb.zip"}
	for _, l := range lines {
		who, text, _ := strings.Cut(l[17:], ": ")
		c.Messages = append(c.Messages, Message{Who: who, Text: text, At: at(l[:16]).Add(-7 * time.Hour)})
	}
	c.settle()
	return c
}

func many(n int, month, who string) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprintf("%s-%02d 10:%02d %s: line %d of a longer talk", month, 1+i/60, i%60, who, i))
	}
	return
}

func group(id, title string, people []string, lines ...string) *Chat {
	c := chatted(id, title, lines...)
	c.Group, c.People = true, people
	return c
}

func TestPrivateNotes(t *testing.T) {
	v := newVault(t)
	v.load(
		talk("ai", "A chat", "2026-12-03 05:00", long),
		chatted("7", "Lan Phạm", append(many(70, "2026-11", "Lan Phạm"), "2026-12-03 08:15 You: Chào [[Lan]]", "2026-12-03 08:16 Lan Phạm: - một\n- hai")...),
		group("9", "Hội bạn: cấp 3", []string{"Lan Phạm", "An Trần"}, "2026-12-04 09:00 An Trần: Mai họp lớp nhé"),
	)
	want(t, strings.Join(v.files(), "\n"), `Chats/2026-12/2026-12-03 A chat.md
Life archive home.md
Months/Archive 2026-12.md
Private/Groups/Hội bạn cấp 3.md
Private/Messages/Lan Phạm/2026-11 Lan Phạm.md
Private/Months/Private 2026-11.md
Private/Months/Private 2026-12.md
Private/People/Lan Phạm.md
Private/Private home.md`)
	p := v.read("Private/People/Lan Phạm.md")
	has(t, p, "kind: person", "# Lan Phạm", "Related: [[Private home]]\n",
		"72 messages on Messenger, from 2026-11-01 to 2026-12-03. You wrote 1 of them.",
		"Groups with this person: [[Hội bạn cấp 3]]",
		"- 2026: [[2026-11 Lan Phạm|11]] (70), 12 (2)",
		"## Short months\n\n### 2026-12\n\n#### 2026-12-03\n\n08:15 **You:** Chào \\[\\[Lan\\]\\]\n\n08:16 **Lan Phạm:**\n\n- một\n- hai")
	m := v.read("Private/Messages/Lan Phạm/2026-11 Lan Phạm.md")
	has(t, m, "kind: chat", "source: Messenger", "started: 2026-11-01T10:00", "messages: 70", "# Lan Phạm, 2026-11",
		"Related: [[Lan Phạm]], [[Private 2026-11]]\n", "## 2026-11-01\n\n10:00 **Lan Phạm:** line 0 of", "## 2026-11-02\n\n10:00 **Lan Phạm:** line 60 of", "Source: fb.zip")
	hasNot(t, m, "chat 7", "original")
	g := v.read("Private/Groups/Hội bạn cấp 3.md")
	has(t, g, "kind: group", "1 message on Messenger, on 2026-12-04.", "Members: [[Lan Phạm]], An Trần", "09:00 **An Trần:** Mai họp lớp nhé")
	mo := v.read("Private/Months/Private 2026-12.md")
	has(t, mo, "kind: private month", "Related: [[Private home]]. Before: [[Private 2026-11]]\n", "3 messages in 2 conversations.",
		"- [[Lan Phạm]] · 2 messages\n- [[Hội bạn cấp 3]] · 1 message", "- 2026-12-03: Lan Phạm (2)\n- 2026-12-04: Hội bạn: cấp 3 (1)")
	has(t, v.read("Private/Months/Private 2026-11.md"), "- [[2026-11 Lan Phạm|Lan Phạm]] · 70 messages", "Next: [[Private 2026-12]]")
	h := v.read("Private/Private home.md")
	has(t, h, "kind: private home", "Related: [[Life archive home]]\n", "73 messages, 1 person, 1 group.",
		"## People\n\n- [[Lan Phạm]] · 72 messages, the last on 2026-12-03", "## Groups\n\n- [[Hội bạn cấp 3]] · 1 message, on 2026-12-04", "## Months\n\n- 2026: [[Private 2026-12|2026-12]] (3), [[Private 2026-11|2026-11]] (70)")
	has(t, v.read("Life archive home.md"), "Private area: [[Private home]]", "1 chat: Claude (1)")
	has(t, v.read("Months/Archive 2026-12.md"), "Private area: [[Private 2026-12]]")
}

// Nothing outside the private folder may tell who or how much.
func TestNothingPrivateGetsOut(t *testing.T) {
	v := newVault(t)
	v.o.Topics = readTopics("Guitars: guitar, chord")
	guitar := "guitar chord guitar chord guitar chord"
	pics := &Chat{Service: photos, ID: "2026-12", Title: "Photos 2026-12", Photos: []*Photo{{Name: "secretpic.jpg", At: at("2026-12-05 08:00"), Path: `C:\Pics\secretpic.jpg`, Caption: "Zebra"}}}
	pics.Messages = []Message{{Files: []string{"secretpic.jpg"}, Pics: pics.Photos}}
	p := v.load(talk("ai", "A chat", "2026-12-03 05:00", long),
		chatted("7", "Zebra Person", append(many(77, "2026-12", "Zebra Person"), "2026-12-29 09:00 You: "+guitar)...),
		group("8", "Zebra Club", []string{"Zebra Person", "Zebra Two"}, "2026-12-04 09:00 Zebra Two: hi"), pics)
	n := 0
	for _, c := range p.Changes {
		if strings.HasPrefix(c.Path, "Private/") {
			n++
		} else if c.Path != recordPath {
			hasNot(t, c.Path+c.Text, "Zebra", "Messenger", "secretpic", "Photos", "Guitars", "77", "78")
		}
	}
	want(t, n, 7)
	has(t, v.read("Private/Topics/Private topic Guitars.md"), "kind: private topic", "- [[2026-12 Zebra Person]]")
}

func TestOnlyMessagesMakeAnArchiveToo(t *testing.T) {
	v := newVault(t)
	v.load(chatted("7", "Lan Phạm", "2026-12-03 08:15 You: Chào"))
	want(t, v.files(), []string{"Life archive home.md", "Private/Months/Private 2026-12.md", "Private/People/Lan Phạm.md", "Private/Private home.md"})
	want(t, len(v.plan(chatted("7", "Lan Phạm", "2026-12-03 08:15 You: Chào")).Changes), 0)
	v.undo()
	want(t, len(v.files()), 0)
}

func TestAShorterExportTakesNothingAway(t *testing.T) {
	v := newVault(t)
	nov, dec := many(80, "2026-11", "Lan Phạm"), many(80, "2026-12", "Lan Phạm")
	v.load(chatted("7", "Lan Phạm", append(nov, dec[:70]...)...))
	before := v.read("Private/Messages/Lan Phạm/2026-11 Lan Phạm.md")
	p := v.load(chatted("7", "Lan Phạm", append(nov[60:], dec...)...))
	want(t, states(p), []string{"changed"})
	want(t, p.Fuller, 1)
	want(t, v.read("Private/Messages/Lan Phạm/2026-11 Lan Phạm.md"), before)
	has(t, v.read("Private/People/Lan Phạm.md"), "160 messages on Messenger, from 2026-11-01 to 2026-12-02", "[[2026-11 Lan Phạm|11]] (80), [[2026-12 Lan Phạm|12]] (80)")
	// A later export without this conversation keeps every line about it.
	p = v.plan(chatted("8", "An Trần", "2026-12-04 09:00 An Trần: hi"))
	for _, c := range p.Changes {
		if c.Remove {
			t.Error("removes", c.Path)
		}
	}
	p.Import(nil)
	has(t, v.read("Private/Private home.md"), "161 messages, 2 people.", "[[Lan Phạm]] · 160 messages")
}

func TestAMonthThatOutgrowsThePersonNoteGetsItsOwn(t *testing.T) {
	v := newVault(t)
	l := many(80, "2026-12", "Lan Phạm")
	v.load(chatted("7", "Lan Phạm", l[:3]...))
	has(t, v.read("Private/People/Lan Phạm.md"), "### 2026-12", "line 2")
	v.load(chatted("7", "Lan Phạm", l...))
	hasNot(t, v.read("Private/People/Lan Phạm.md"), "Short months", "line 2")
	has(t, v.read("Private/Messages/Lan Phạm/2026-12 Lan Phạm.md"), "line 79")
}

func TestTheSameNameTwiceAndANoteOfTheVault(t *testing.T) {
	v := newVault(t)
	write(t, v.dir, "wiki/Lan Phạm.md", "mine")
	a, b := chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one"), chatted("8", "Lan Phạm", "2026-12-04 08:15 You: two")
	g := group("9", "Club", []string{"Lan Phạm", "An"}, "2026-12-04 09:00 An: x")
	v.load(a, b, g)
	has(t, v.read("Private/People/Lan Phạm (Messenger).md"), "one")
	has(t, v.read("Private/People/Lan Phạm (Messenger) (2).md"), "two")
	has(t, v.read("Private/Groups/Club.md"), "Members: Lan Phạm, An") // which of the two is not known
	want(t, len(v.plan(a, b, g).Changes), 0)
}

func TestEncryptedChatsFindTheirPersonLater(t *testing.T) {
	v := newVault(t)
	loose := chatted("nabc", "Lan Phạm", "2026-12-03 08:15 You: one")
	loose.IDs = nil
	v.load(loose)
	v.load(chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one", "2026-12-04 08:15 You: two"))
	want(t, len(v.files()), 4)
	has(t, v.read("Private/People/Lan Phạm.md"), "2 messages")
	v.load(loose) // and the other way round
	want(t, len(v.files()), 4)
	has(t, v.read("Private/People/Lan Phạm.md"), "2 messages")
}

func TestRequestsAndUntickedTalksStayOut(t *testing.T) {
	v := newVault(t)
	r := chatted("5", "Stranger", "2026-12-03 08:15 Stranger: hello dear")
	r.Ask = true
	a, b := chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one"), chatted("8", "An Trần", "2026-12-03 08:15 You: two")
	v.o.Pick = map[string]bool{b.Key(): false}
	p := v.load(r, a, b)
	want(t, states(p), []string{"request", "new", "left out"})
	want(t, v.files(), []string{"Life archive home.md", "Private/Months/Private 2026-12.md", "Private/People/Lan Phạm.md", "Private/Private home.md"})
	v.o.Pick = nil
	want(t, states(v.plan(r, a, b)), []string{"request", "same", "left out"})
	v.o.Pick = map[string]bool{r.Key(): true}
	want(t, states(v.load(r, a, b)), []string{"new", "same", "left out"})
	v.o.Pick = nil
	want(t, states(v.plan(r, a, b)), []string{"same", "same", "left out"})
}

func TestPrivateNotesEditedByHandStay(t *testing.T) {
	v := newVault(t)
	l := many(80, "2026-12", "Lan Phạm")
	v.load(chatted("7", "Lan Phạm", l[:70]...))
	v.edit("Private/Messages/Lan Phạm/2026-12 Lan Phạm.md", func(s string) string { return strings.Replace(s, "line 3 ", "LINE 3 ", 1) })
	v.edit("Private/People/Lan Phạm.md", func(s string) string { return s + "Her birthday is in May.\n" })
	p := v.load(chatted("7", "Lan Phạm", l...))
	want(t, states(p), []string{"edited"})
	has(t, v.read("Private/People/Lan Phạm.md"), "80 messages", "birthday is in May")
	has(t, v.read("Private/Messages/Lan Phạm/2026-12 Lan Phạm.md"), "LINE 3 ")
	os.Remove(filepath.Join(v.dir, "Life archive/Private/Messages/Lan Phạm/2026-12 Lan Phạm.md"))
	want(t, states(v.plan(chatted("7", "Lan Phạm", l...))), []string{"deleted"})
}

func TestSmallPrintOfAMessage(t *testing.T) {
	v := newVault(t)
	c := chatted("7", "Lan Phạm", "2026-12-03 08:15 Lan Phạm: Xem này", "2026-12-03 08:16 You: a\n```\nx\n```", "2026-12-03 08:17 Lan Phạm: ")
	c.Messages[0].Small = []string{"❤ You", "Shared: a [b]"}
	c.Messages[0].Links = []string{"https://a.org/x"}
	c.Messages[1].Small = []string{"❤ Lan Phạm"}
	c.Messages[2].Files = []string{"photo 1.jpg", "voice message 2.mp4"}
	c.Messages[2].Pics = []*Photo{{Name: "1.jpg", Path: `C:\Ảnh cũ\a (1).jpg`}, nil}
	c.Unknown = map[string]int{"field poll": 2}
	v.load(c)
	has(t, v.read("Private/People/Lan Phạm.md"), "08:15 **Lan Phạm:** Xem này (❤ You; Shared: a \\[b\\])\n\nLink: <https://a.org/x>",
		"```\n\n(❤ Lan Phạm)", "08:17 **Lan Phạm:** [photo 1.jpg](file:///C:/%E1%BA%A2nh%20c%C5%A9/a%20%281%29.jpg), voice message 2.mp4", "Not understood: field poll (2).")
}

func TestARecordOfTheFirstVersionIsStillGood(t *testing.T) {
	v := newVault(t)
	a := talk("ai", "A chat", "2026-12-03 05:00", long)
	v.load(a)
	has(t, v.read(recordPath), `"version": 1`) // the first version can go on with it
	v.load(a, chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one"))
	has(t, v.read(recordPath), `"version": 2`)
	v.undo()
	has(t, v.read(recordPath), `"version": 1`)
	hasNot(t, v.read("Life archive home.md"), "Private")
}

func pictures(dir string, names ...string) *Chat {
	c := &Chat{Service: photos, ID: "2026-12", Title: "Photos 2026-12"}
	for i, n := range names {
		p := &Photo{Name: n, At: at(fmt.Sprintf("2026-12-%02d 08:00", 5+i)), Wall: true, Path: filepath.Join(dir, n), Size: int64(len(n))}
		c.Photos = append(c.Photos, p)
		c.Messages = append(c.Messages, Message{At: p.At, Files: []string{n}, Pics: []*Photo{p}})
	}
	c.settle()
	return c
}

func TestPhotoNotes(t *testing.T) {
	v := newVault(t)
	d := t.TempDir()
	c := pictures(d, "a.jpg", "b.mp4")
	c.Photos[0].Album, c.Photos[0].Caption, c.Photos[0].Also = "Đà Lạt", "Hồ [x]", []string{`D:\copy\a.jpg`}
	c.Photos[1].Talk, c.Photos[1].How = "Messenger:7", "sent"
	c.Photos[1].Path, c.Photos[1].In = `C:\x\fb-1.zip`, "a/b.mp4"
	v.load(c, chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one"))
	s := v.read("Private/Photos/Photos 2026-12.md")
	has(t, s, "kind: photos", "Related: [[Private home]], [[Private 2026-12]]\n", "1 photo and 1 video.",
		"## 2026-12-05\n\n- 08:00 [a.jpg](file:///", "a.jpg) · Đà Lạt · Hồ \\[x\\] · 1 exact copy: D:\\\\copy\\\\a.jpg",
		"## 2026-12-06\n\n- 08:00 b.mp4 in fb-1.zip · sent, with [[Lan Phạm]]")
	has(t, v.read("Private/Months/Private 2026-12.md"), "Photos: [[Photos 2026-12]] (2)")
	has(t, v.read("Private/Private home.md"), "2 photos and videos", "## Photos\n\n- 2026: [[Photos 2026-12|2026-12]] (2)")
	// A later import with other photos adds to the list. One that moved is found again.
	e := t.TempDir()
	v.load(pictures(e, "a.jpg", "zz", "c.jpg"))
	s = v.read("Private/Photos/Photos 2026-12.md")
	has(t, s, "b.mp4 in fb-1.zip", "c.jpg")
	want(t, strings.Count(s, "[a.jpg]"), 1)
	has(t, s, address(filepath.Join(e, "a.jpg")))
}

func TestPhotosWithoutADate(t *testing.T) {
	v := newVault(t)
	p := &Photo{Name: "scan.jpg", Path: filepath.Join(t.TempDir(), "scan.jpg"), Size: 3}
	c := &Chat{Service: photos, ID: undated, Title: "Photos undated", Photos: []*Photo{p}}
	c.Messages = []Message{{Files: []string{p.Name}, Pics: c.Photos}}
	v.load(c)
	has(t, v.read("Private/Photos/Photos undated.md"), "\n1 photo.\n\n- [scan.jpg](")
}

func TestPhotosCanBeCopiedIn(t *testing.T) {
	v := newVault(t)
	v.o.CopyPhotos = true
	d := t.TempDir()
	write(t, d, "a.jpg", "\xff\xd8 one")
	write(t, d, "b.mp4", "film")
	write(t, d, "c.heic", "three")
	c, l := pictures(d, "a.jpg", "b.mp4", "c.heic"), chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one")
	l.Messages[0].Files, l.Messages[0].Pics = []string{"photo a.jpg"}, c.Photos[:1]
	p := v.load(c, l)
	want(t, p.CopySize, int64(len("a.jpg")+len("c.heic"))) // as the list of files gave them
	const at = "Private/Photos/2026-12/2026-12-05 080000 a.jpg"
	want(t, v.read(at), "\xff\xd8 one")
	s := v.read("Private/Photos/Photos 2026-12.md")
	has(t, s, "- 08:00 a.jpg\n  ![[2026-12-05 080000 a.jpg|400]]", "- 08:00 [b.mp4](file:///", "- 08:00 [[2026-12-07 080000 c.heic]]")
	has(t, v.read("Private/People/Lan Phạm.md"), "**You:** one\n\nphoto a.jpg\n\n![[2026-12-05 080000 a.jpg|300]]")
	want(t, len(v.plan(c, l).Changes), 0)
	v.o.CopyPhotos = false // copies that are there stay in use
	want(t, len(v.plan(c, l).Changes), 0)
	v.o.CopyPhotos = true
	os.Remove(filepath.Join(v.dir, "Life archive", at))
	for _, x := range v.plan(c, l).Changes {
		if x.Path == at {
			t.Error("a deleted copy came back")
		}
	}
	v.undo()
	want(t, len(v.files()), 0)
	b, _ := os.ReadFile(filepath.Join(d, "a.jpg"))
	want(t, string(b), "\xff\xd8 one")
}

func TestUndoKeepsACopiedPhotoThatWasChanged(t *testing.T) {
	v := newVault(t)
	v.o.CopyPhotos = true
	d := t.TempDir()
	write(t, d, "a.jpg", "one")
	v.load(pictures(d, "a.jpg"))
	const at = "Private/Photos/2026-12/2026-12-05 080000 a.jpg"
	v.edit(at, func(string) string { return "cropped" })
	want(t, v.undo().Kept, []string{at})
	want(t, v.read(at), "cropped")
}

func TestAPhotoThatIsGoneStopsNothing(t *testing.T) {
	v := newVault(t)
	v.o.CopyPhotos = true
	d := t.TempDir()
	write(t, d, "a.jpg", "one")
	p := v.plan(pictures(d, "a.jpg"))
	os.Remove(filepath.Join(d, "a.jpg"))
	if err := p.Import(nil); err == nil {
		t.Error("no error")
	}
	want(t, len(v.files()), 0)
}

func TestTheCopyToShareHoldsNothingPrivate(t *testing.T) {
	v := newVault(t)
	v.load(talk("ai", "A chat", "2026-12-03 05:00", long), chatted("7", "Lan Phạm", "2026-12-03 08:15 You: one"))
	to := filepath.Join(t.TempDir(), "share.zip")
	if err := ZipToShare(v.dir, "Life archive", to); err != nil {
		t.Fatal(err)
	}
	var names []string
	for n, s := range zipNames(t, to) {
		names = append(names, n)
		hasNot(t, n+s, "Lan", "Messenger", "rivate")
	}
	want(t, len(names), 6) // three notes and three folders
}
