package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// broken writes text the way Facebook does: every byte as a character of its own.
func broken(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c < 0x80 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, `\u00%02x`, c)
		}
	}
	return b.String()
}

const sec = 1000

// 2026-12-05 01:00 UTC
const base = 1796432400 * sec

type line struct {
	who   string
	after int64 // seconds from base
	more  string
}

func content(s string) string { return `,"content":"` + s + `"` }

// thread is one message_N.json, newest message first like in a real export.
func thread(path, title string, people []string, all ...line) string {
	var m, p []string
	for i := len(all) - 1; i >= 0; i-- {
		m = append(m, fmt.Sprintf(`{"sender_name":"%s","timestamp_ms":%d%s,"is_geoblocked_for_viewer":false}`, all[i].who, base+all[i].after*sec, all[i].more))
	}
	for _, n := range people {
		p = append(p, `{"name":"`+n+`"}`)
	}
	return broken(`{"participants":[` + strings.Join(p, ",") + `],"messages":[` + strings.Join(m, ",") + `],"title":"` + title + `","is_still_participant":true,"thread_path":"` + path + `","magic_words":[]}`)
}

func locked(name string, people []string, all ...line) string {
	var m []string
	for _, s := range all {
		m = append(m, fmt.Sprintf(`{"isUnsent":false,"media":[],"reactions":[],"senderName":"%s","timestamp":%d,"type":"text"%s}`, s.who, base+s.after*sec, strings.Replace(s.more, `"content"`, `"text"`, 1)))
	}
	return `{"participants":["` + strings.Join(people, `","`) + `"],"threadName":"` + name + `","messages":[` + strings.Join(m, ",") + `]}`
}

const inbox = "your_facebook_activity/messages/inbox/"

const me, lan = "Hoàng Nguyễn", "Lan Phạm"

var two = []string{lan, me}

const profile = "personal_information/profile_information/profile_information.json"

func talks(f *Found) (out []*Chat) {
	for _, c := range f.Chats {
		if c.Service == "Messenger" {
			out = append(out, c)
		}
	}
	return
}

func TestMend(t *testing.T) {
	for in, out := range map[string]string{
		"H\u00c3\u00b4m nay":            "Hôm nay",
		"\u00e2\u009d\u00a4":            "❤",
		"Đã đúng rồi":                   "Đã đúng rồi",
		"à é":                           "à é", // right already, and no UTF-8 when read as bytes
		"\u00c3\u00b4 and \u00c3 alone": "\u00c3\u00b4 and \u00c3 alone",
		"plain":                         "plain",
	} {
		want(t, mend(in), out)
	}
}

func TestMessengerThread(t *testing.T) {
	d := t.TempDir()
	write(t, d, inbox+"lanpham_123/message_1.json", thread("inbox/lanpham_123", lan, two,
		line{lan, 200, content("Tối nay đi ăn không?") + `,"reactions":[{"reaction":"❤","actor":"Hoàng Nguyễn"},{"reaction":"😆","actor":"Lan Phạm"}]`},
		line{me, 260, content("Đi chứ")}))
	write(t, d, inbox+"lanpham_123/message_2.json", thread("inbox/lanpham_123", lan, two,
		line{me, 0, content("Chào")}, line{lan, 100, content("Chào Hoàng")}))
	f := scan(t, d)
	l := talks(f)
	if len(l) != 1 {
		t.Fatalf("%d talks, files %+v, unused %v", len(l), f.Files, f.NotUsed)
	}
	c := l[0]
	want(t, c.Title, lan)
	want(t, c.ID, "123")
	want(t, strings.Join(c.People, ","), lan)
	want(t, f.Me, me)
	var got []string
	for _, m := range c.Messages {
		got = append(got, m.Who+" "+m.At.Format("15:04:05")+" "+m.Text+" "+strings.Join(m.Small, "|"))
	}
	want(t, strings.Join(got, "\n"), "You 01:00:00 Chào \nLan Phạm 01:01:40 Chào Hoàng \nLan Phạm 01:03:20 Tối nay đi ăn không? ❤ You, 😆 Lan Phạm\nYou 01:04:20 Đi chứ ")
	if len(f.Files) != 0 || len(f.NotUsed) != 0 || f.NotUnderstood != 0 || c.Unknown != nil {
		t.Errorf("%+v %v %d %v", f.Files, f.NotUsed, f.NotUnderstood, c.Unknown)
	}
	want(t, c.Original(), "")
}

func TestMessengerSpecialMessages(t *testing.T) {
	d := t.TempDir()
	write(t, d, inbox+"lanpham_123/message_1.json", thread("inbox/lanpham_123", lan, two,
		line{lan, 0, `,"photos":[{"uri":"your_facebook_activity/messages/inbox/lanpham_123/photos/1.jpg","creation_timestamp":1796432400},{"uri":"https://x.org/2.jpg"}]`},
		line{lan, 1, `,"sticker":{"uri":"messages/stickers_used/9.png"}`},
		line{lan, 2, content("Xem này https://a.org/b") + `,"share":{"link":"https://a.org/b","share_text":"Một bài hay"}`},
		line{lan, 3, content("Lan called you.") + `,"call_duration":125`},
		line{lan, 4, `,"is_unsent":true`},
		line{lan, 5, `,"audio_files":[{"uri":"a/audio/v.mp4"}],"videos":[{"uri":"a/videos/w.mp4"}],"files":[{"uri":"a/files/Bài tập.pdf"}]`},
		line{lan, 6, ``},
		line{lan, 7, content("x") + `,"poll":{"question":"Ăn gì?"},"empty":[],"off":false`},
		line{lan, 8, content("nhẫn") + `,"type":"Generic"`}))
	c := talks(scan(t, d))[0]
	var got []string
	for _, m := range c.Messages {
		got = append(got, m.Text+"/"+strings.Join(m.Files, ",")+"/"+strings.Join(m.Links, ",")+"/"+strings.Join(m.Small, ","))
	}
	want(t, strings.Join(got, "\n"), `/photo 1.jpg,photo 2.jpg//
/sticker//
Xem này https://a.org/b//https://a.org/b/Shared: Một bài hay
Lan called you.///lasted 2 min 5 s
///message taken back
/video w.mp4,voice message v.mp4,file Bài tập.pdf//
x///poll: {"question":"Ăn gì?"}
nhẫn///`)
	want(t, counts(c.Left), "messages without content (1)")
	want(t, counts(c.Unknown), "field poll (1)")
}

func TestWhoIsYou(t *testing.T) {
	group := thread("inbox/hoi_9", "Hội bạn", []string{"An", "Bình", me}, line{"An", 0, content("a")}, line{me, 1, content("b")})
	for name, files := range map[string]map[string]string{
		"profile":      {profile: broken(`{"profile_v2":{"name":{"full_name":"` + me + `"}}}`), inbox + "hoi_9/message_1.json": group},
		"other person": {inbox + "lan_1/message_1.json": thread("inbox/lan_1", lan, two, line{lan, 0, content("a")}), inbox + "hoi_9/message_1.json": group},
		"most common":  {inbox + "hoi_9/message_1.json": group, inbox + "x_8/message_1.json": thread("inbox/x_8", "X", []string{"Chi", "Dung", me}, line{"Chi", 0, content("a")})},
	} {
		d := t.TempDir()
		for n, s := range files {
			write(t, d, n, s)
		}
		f := scan(t, d)
		if f.Me != me {
			t.Errorf("%s: %q", name, f.Me)
		}
	}
	d := t.TempDir()
	write(t, d, inbox+"hoi_9/message_1.json", group)
	f := scan(t, d)
	want(t, f.Me, "")
	want(t, talks(f)[0].Messages[1].Who, me) // nobody is called You by guess
	f, err := Scan(Where{Exports: d, Me: "hoàng nguyễn"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want(t, talks(f)[0].Messages[1].Who, "You")
	want(t, fmt.Sprint(talks(f)[0].People, talks(f)[0].Group), "[An Bình] true")
}

func TestTalkInSeveralZips(t *testing.T) {
	d := t.TempDir()
	one := thread("inbox/lan_1", lan, two, line{lan, 0, content("một")}, line{me, 10, content("hai")}, line{me, 10, content("hai")})
	more := thread("inbox/lan_1", lan, two, line{me, 10, content("hai")}, line{me, 10, content("hai")}, line{lan, 20, content("ba")})
	zipped(t, d, "facebook-hoang-1.zip", map[string]string{inbox + "lan_1/message_1.json": one})
	zipped(t, d, "facebook-hoang-2.zip", map[string]string{"messages/inbox/lan_1/message_1.json": more})
	l := talks(scan(t, d))
	if len(l) != 1 {
		t.Fatal(len(l))
	}
	want(t, words1(l[0]), "một hai hai ba") // the same message twice in one file was sent twice
}

func words1(c *Chat) string {
	var out []string
	for _, m := range c.Messages {
		out = append(out, m.Text)
	}
	return strings.Join(out, " ")
}

func TestEncryptedChats(t *testing.T) {
	d := t.TempDir()
	write(t, d, "fb/"+inbox+"lan_1/message_1.json", thread("inbox/lan_1", lan, two, line{lan, 0, content("cũ")}))
	write(t, d, "fb/your_facebook_activity/messages/e2ee_cutover/lan_77/message_1.json", thread("e2ee_cutover/lan_77", lan, two, line{me, 5, content("mới")}))
	zipped(t, d, "messages.zip", map[string]string{
		"Lan Phạm_6.json": locked("Lan Phạm_6", two, line{me, 5, content("mới")}, line{lan, 9, content("nữa")}),
		"Minh_7.json":     locked("Minh_7", []string{"Minh", me}, line{"Minh", 5, content("ơi") + `,"media":[{"uri":"media/p.jpg"},{"uri":"media/v.mp4"}]`}),
	})
	l := talks(scan(t, d))
	if len(l) != 2 {
		t.Fatal(len(l))
	}
	by := map[string]*Chat{l[0].Title: l[0], l[1].Title: l[1]}
	want(t, words1(by[lan]), "cũ mới nữa")
	want(t, by[lan].ID, "1")
	want(t, strings.Join(by[lan].IDs, ","), "1,77")
	want(t, strings.Join(by["Minh"].Messages[0].Files, ","), "photo p.jpg,video v.mp4")
	want(t, strings.Join(by["Minh"].People, ","), "Minh")
}

func TestTwoPeopleWithOneName(t *testing.T) {
	d := t.TempDir()
	write(t, d, inbox+"lan_1/message_1.json", thread("inbox/lan_1", lan, two, line{lan, 0, content("một")}))
	write(t, d, inbox+"lan_2/message_1.json", thread("inbox/lan_2", lan, two, line{lan, 5, content("hai")}))
	write(t, d, "Lan Phạm_6.json", locked("Lan Phạm_6", two, line{lan, 9, content("ba")}))
	if l := talks(scan(t, d)); len(l) != 3 {
		t.Fatal(len(l))
	}
}

func TestRequestsAreMarked(t *testing.T) {
	d := t.TempDir()
	write(t, d, "your_facebook_activity/messages/message_requests/spam_5/message_1.json", thread("message_requests/spam_5", "Spam", []string{"Spam", me}, line{"Spam", 0, content("hi")}))
	write(t, d, inbox+"lan_1/message_1.json", thread("inbox/lan_1", lan, two, line{lan, 1, content("một")}))
	for _, c := range talks(scan(t, d)) {
		if c.Ask != (c.Title == "Spam") {
			t.Error(c.Title, c.Ask)
		}
	}
}

func TestDeletedAccount(t *testing.T) {
	d := t.TempDir()
	write(t, d, inbox+"5/message_1.json", thread("inbox/5", "", []string{"", me}, line{"", 0, content("bí mật")}))
	write(t, d, inbox+"lan_1/message_1.json", thread("inbox/lan_1", lan, two, line{lan, 1, content("một")}))
	c := talks(scan(t, d))[0]
	want(t, c.Title+"/"+c.Messages[0].Who, "Facebook user/Facebook user")
}

func TestPosts(t *testing.T) {
	d := t.TempDir()
	write(t, d, "your_facebook_activity/posts/your_posts__check_ins__photos_and_videos_1.json", broken(`[{"timestamp":1796432400,"title":"Hoàng Nguyễn shared a link.","data":[{"post":"Đà Lạt đẹp quá"},{"update_timestamp":1}],
		"attachments":[{"data":[{"external_context":{"url":"https://a.org/x"}},{"media":{"uri":"your_facebook_activity/posts/media/1.jpg","creation_timestamp":1796432400}}]}]},
		{"timestamp":1796432500,"data":[]}]`))
	f := scan(t, d)
	if len(f.Chats) != 1 {
		t.Fatalf("%+v %+v", f.Chats, f.Files)
	}
	c := f.Chats[0]
	m := c.Messages[0]
	want(t, fmt.Sprint(c.Service, "/", c.Title, "/", len(c.Messages), "/", m.Who, "/", m.Text, "/", m.Small, m.Links, m.Files), "Facebook/Facebook posts/1/You/Đà Lạt đẹp quá/[Hoàng Nguyễn shared a link.] [https://a.org/x] [photo 1.jpg]")
}

func TestFacebookProblems(t *testing.T) {
	empty := map[string]string{"your_facebook_activity/comments_and_reactions/comments.json": `{"comments_v2":[]}`}
	problems := func(d string) string {
		var got []string
		f := scan(t, d)
		for _, x := range f.Files {
			got = append(got, x.Name+": "+cut(x.Problem, 50))
		}
		want(t, f.NotUsed["other Facebook files"], 1)
		return strings.Join(got, "\n")
	}
	d := t.TempDir()
	zipped(t, d, "html.zip", map[string]string{inbox + "lan_1/message_1.html": "<html>", inbox + "an_2/message_1.html": "<html>", "start_here.html": ""})
	zipped(t, d, "facebook-empty.zip", empty)
	want(t, problems(d), "facebook-empty.zip: This Facebook export holds no messages. If you…\nhtml.zip: This Facebook export is in HTML. Ask Facebook for…")
	d = t.TempDir() // the second ZIP of one export needs no messages of its own
	zipped(t, d, "facebook-1.zip", map[string]string{inbox + "lan_1/message_1.json": `{"participants":[{"na`})
	zipped(t, d, "facebook-2.zip", empty)
	want(t, problems(d), "facebook-1.zip / "+inbox+"lan_1/message_1.json: This is not JSON, or it is damaged from the start.")
}

func TestFacebookFolderKeepsAIChats(t *testing.T) {
	d := t.TempDir()
	write(t, d, "claude/conversations.json", "["+cchat("a", "A", "2026-01-01", "x")+"]")
	write(t, d, filepath.ToSlash("fb/"+inbox+"lan_1/message_1.json"), thread("inbox/lan_1", lan, two, line{lan, 1, content("một")}))
	if f := scan(t, d); len(f.Chats) != 2 {
		t.Fatal(len(f.Chats))
	}
}
