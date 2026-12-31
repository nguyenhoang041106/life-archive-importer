package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func zipped(t *testing.T, dir, name string, files map[string]string) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for n, s := range files {
		w, _ := z.Create(n)
		w.Write([]byte(s))
	}
	z.Close()
	f.Close()
}

func cchat(id, name, day string, lines ...string) string {
	var m []string
	for i, l := range lines {
		who := []string{"human", "assistant"}[i%2]
		m = append(m, `{"sender":"`+who+`","text":"`+l+`","created_at":"`+day+`T0`+string(rune('1'+i))+`:00:00Z"}`)
	}
	return `{"uuid":"` + id + `","name":"` + name + `","created_at":"` + day + `T01:00:00Z","updated_at":"` + day + `T0` + string(rune('0'+len(lines))) + `:00:00Z","project_uuid":"p1","chat_messages":[` + strings.Join(m, ",") + `]}`
}

func scan(t *testing.T, dir string) *Found {
	t.Helper()
	f, err := Scan(Where{Exports: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func titles(f *Found) (out []string) {
	for _, c := range f.Chats {
		out = append(out, c.Title)
	}
	return
}

func problem(f *Found, name string) string {
	for _, x := range f.Files {
		if x.Name == name {
			return x.Problem
		}
	}
	return "no such file"
}

func TestScanReadsZipsAndFolders(t *testing.T) {
	d := t.TempDir()
	zipped(t, d, "data-2026.zip", map[string]string{"conversations.json": "\ufeff[" + cchat("a", "Zip chat", "2026-01-02", "hi", "yo") + "]", "projects/p1.json": `{"uuid":"p1","name":"Arm"}`, "users.json": `[{"uuid":"u"}]`})
	write(t, d, "chatgpt/conversations-000.json", "["+gptChat+"]")
	write(t, d, "chatgpt/pic.png", "x")
	write(t, d, "chatgpt/chat.html", "x")
	write(t, d, "one.json", cchat("b", "Single", "2026-01-01", "hey", "you"))
	f := scan(t, d)
	want(t, titles(f), []string{"Trip", "Single", "Zip chat"})
	want(t, f.Chats[2].Project, "Arm")
	want(t, f.Chats[2].File, "data-2026.zip / conversations.json")
	want(t, f.Chats[0].File, "chatgpt/conversations-000.json")
	want(t, f.NotUsed["account and settings files"], 1)
	want(t, f.NotUsed["pictures and other files"], 2)
}

func TestScanKeepsTheNewestCopyOfAChat(t *testing.T) {
	d := t.TempDir()
	write(t, d, "new/conversations.json", "["+cchat("a", "New name", "2026-01-02", "hi", "yo", "more")+"]")
	write(t, d, "old/conversations.json", "["+cchat("a", "Old name", "2026-01-02", "hi", "yo")+","+cchat("z", "Only in the old one", "2025-01-02", "q", "a")+"]")
	write(t, d, "old/copy.json", "["+cchat("a", "Old name", "2026-01-02", "hi", "yo")+"]")
	f := scan(t, d)
	want(t, titles(f), []string{"Only in the old one", "New name"})
	want(t, f.Repeats, 2)
}

func TestScanMarksTheSameWordsUnderAnotherId(t *testing.T) {
	d, long := t.TempDir(), strings.Repeat("a long question ", 20)
	write(t, d, "c.json", "["+cchat("a", "One", "2026-01-02", long, "yo")+","+cchat("b", "Two", "2026-01-03", long, "yo")+","+cchat("c", "Hi", "2026-01-04", "hi", "yo")+","+cchat("d", "Hi", "2026-01-05", "hi", "yo")+"]")
	f := scan(t, d)
	want(t, []string{f.Chats[0].Twin, f.Chats[1].Twin, f.Chats[3].Twin}, []string{"", "Claude:a", ""})
}

func TestScanGoesOnAfterBadParts(t *testing.T) {
	d := t.TempDir()
	good := cchat("a", "Good", "2026-01-02", "hi", "yo")
	write(t, d, "cut.json", "["+good+`,{"uuid":"b","chat_mess`)
	write(t, d, "mixed.json", `[{"uuid":"e","name":"Empty","chat_messages":[]},{"foo":1},`+strings.Replace(good, `"a"`, `"m"`, 1)+`]`)
	write(t, d, "links.json", `{"data_files":[{"url":"https://example.org"}]}`)
	write(t, d, "text.json", "hello")
	write(t, d, "nothing.json", "")
	write(t, d, "bad.zip", "PK nonsense")
	write(t, d, "your_facebook_activity/messages/inbox/a/message_1.json", `{"participants":[],"messages":[]}`)
	f := scan(t, d)
	want(t, len(f.Chats), 2)
	want(t, f.Empty, 2) // one of them on Messenger
	want(t, f.NotUnderstood, 1)
	for name, part := range map[string]string{"cut.json": "damaged after chat 1", "links.json": "download links", "bad.zip": "cannot be opened", "text.json": "not JSON"} {
		if p := problem(f, name); !strings.Contains(p, part) {
			t.Errorf("%s: %q", name, p)
		}
	}
}

func TestScanLeavesTheFilesAlone(t *testing.T) {
	d := t.TempDir()
	write(t, d, "c.json", "["+cchat("a", "Good", "2026-01-02", "hi", "yo")+"]")
	os.Chmod(filepath.Join(d, "c.json"), 0o444)
	before, _ := os.Stat(filepath.Join(d, "c.json"))
	scan(t, d)
	after, _ := os.Stat(filepath.Join(d, "c.json"))
	want(t, after.ModTime(), before.ModTime())
	l, _ := os.ReadDir(d)
	want(t, len(l), 1)
}

func TestScanSaysWhenThereIsNoFolder(t *testing.T) {
	if _, err := Scan(Where{Exports: filepath.Join(t.TempDir(), "none")}, nil); err == nil {
		t.Error("no error")
	}
}
