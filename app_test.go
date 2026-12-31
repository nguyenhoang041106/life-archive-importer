package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type page struct {
	t    *testing.T
	base string
	now  time.Time
	s    *Server
	seen []string // folders shown to the user
}

func newPage(t *testing.T) *page {
	t.Helper()
	p := &page{t: t, base: t.TempDir(), now: time.Date(2026, 12, 31, 9, 0, 0, 0, time.FixedZone("", ha*60))}
	p.start()
	return p
}

func (p *page) start() {
	a, err := NewApp(p.base, "")
	if err != nil {
		p.t.Fatal(err)
	}
	a.now = func() time.Time { return p.now }
	a.show = func(path string) error { p.seen = append(p.seen, path); return nil }
	p.s = NewServer("127.0.0.1:5", a)
}

func (p *page) ask(path string, body, into any) (int, string) {
	p.t.Helper()
	method, text := "GET", []byte(nil)
	if body != nil {
		method = "POST"
		text, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "http://127.0.0.1:5"+path, bytes.NewReader(text))
	r.Header.Set("X-Importer", "1")
	w := httptest.NewRecorder()
	p.s.ServeHTTP(w, r)
	if w.Code == 200 && into != nil {
		if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
			p.t.Fatal(err, w.Body.String())
		}
	}
	return w.Code, w.Body.String()
}

// must fails the test unless the answer is a good one.
func (p *page) must(path string, body, into any) {
	p.t.Helper()
	if code, text := p.ask(path, body, into); code != 200 {
		p.t.Fatal(path, code, text)
	}
}

func claudeExport(chats ...string) string { return "[" + strings.Join(chats, ",") + "]" }

func claudeChat(id, title string, lines ...string) string {
	var m []string
	for i, l := range lines {
		text, _ := json.Marshal(l)
		m = append(m, fmt.Sprintf(`{"uuid":"%s%d","sender":%q,"created_at":"2026-01-0%dT01:00:00Z","text":%s,"content":[{"type":"text","text":%s}]}`,
			id, i, []string{"human", "assistant"}[i%2], i%9+1, text, text))
	}
	name, _ := json.Marshal(title)
	return fmt.Sprintf(`{"uuid":%q,"name":%s,"created_at":"2026-01-01T01:00:00Z","updated_at":"2026-01-01T01:00:00Z","chat_messages":[%s]}`, id, name, strings.Join(m, ","))
}

func (p *page) export(text string) {
	write(p.t, p.base, "Put exports here/conversations.json", text)
}

func TestThePageAnswersOnlyItself(t *testing.T) {
	p := newPage(t)
	try := func(host, header, path string) int {
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		if header != "" {
			r.Header.Set("X-Importer", header)
		}
		w := httptest.NewRecorder()
		p.s.ServeHTTP(w, r)
		return w.Code
	}
	want(t, try("127.0.0.1:5", "1", "/api/state"), 200)
	want(t, try("127.0.0.1:5", "", "/api/state"), http.StatusForbidden)
	want(t, try("evil.example:5", "1", "/api/state"), http.StatusForbidden)
	want(t, try("127.0.0.1:5", "", "/"), 200)
	want(t, try("evil.example:5", "", "/"), http.StatusForbidden)
}

func TestFirstRunMakesItsFolders(t *testing.T) {
	p := newPage(t)
	var s State
	p.must("/api/state", nil, &s)
	want(t, s.Settings.Mode, "zip")
	want(t, s.Settings.HideSecrets, true)
	want(t, s.Settings.Folder, "Life archive")
	want(t, s.Settings.Exports, filepath.Join(p.base, "Put exports here"))
	want(t, s.Output, filepath.Join(p.base, "Output"))
	for _, n := range []string{"topics.txt", "chat note.md", "list note.md"} {
		if _, err := os.Stat(filepath.Join(p.base, "Settings", n)); err != nil {
			t.Error(err)
		}
	}
	// What the user changes there is kept and used.
	write(t, p.base, "Settings/topics.txt", "Fishing: carp")
	write(t, p.base, "Settings/list note.md", "# {{title}}\n\nMINE\n\n{{body}}")
	p.export(claudeExport(claudeChat("a", "carp carp carp", long)))
	p.start()
	var v Preview
	p.must("/api/look", s.Settings, &v)
	want(t, v.Rows[0].Topics, []string{"Fishing"})
	p.must("/api/import", map[string]int{"Number": v.Number}, nil)
	has(t, everything(t, p.base)["Output/Life archive/Life archive home.md"], "MINE")
}

func TestABrokenNoteFormatIsExplained(t *testing.T) {
	p := newPage(t)
	write(t, p.base, "Settings/chat note.md", "# {{title}} only")
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	code, text := p.ask("/api/look", s.Settings, nil)
	want(t, code, 400)
	has(t, text, "chat note.md")
	has(t, text, "{{messages}}")
}

func TestFromExportToZipAndBack(t *testing.T) {
	p := newPage(t)
	p.export(claudeExport(claudeChat("a", "Điện áp", long, "Nói về **điện trở** nhé"), claudeChat("b", "Second", "my key sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", long)))
	exports := everything(t, filepath.Join(p.base, "Put exports here"))
	var s State
	p.must("/api/state", nil, &s)
	var v Preview
	p.must("/api/look", s.Settings, &v)
	want(t, len(v.Rows), 2)
	want(t, v.Files[0].Service, "Claude")
	if v.New == 0 || v.Changed != 0 {
		t.Error(v.New, v.Changed)
	}
	if _, err := os.Stat(filepath.Join(p.base, "Output")); err == nil {
		t.Error("the preview wrote something")
	}

	var hits []Hit
	p.must("/api/search?q=dien+tro", nil, &hits)
	want(t, len(hits), 1)
	want(t, hits[0].Key, "Claude:a")
	want(t, hits[0].Found, []string{"Nói về **", "điện", " ", "trở", "** nhé"})
	p.must("/api/search?q=second+KEY", nil, &hits)
	want(t, len(hits), 1)
	p.must("/api/search?q=nothing+here", nil, &hits)
	want(t, len(hits), 0)

	var c Shown
	p.must("/api/chat?key=Claude:a", nil, &c)
	want(t, c.Messages[1].Who, "Claude")
	want(t, c.Messages[1].HTML, "<p>Nói về <strong>điện trở</strong> nhé</p>\n")
	has(t, c.Note, "# Điện áp")
	want(t, c.Path, "Chats/2026-01/2026-01-01 Điện áp.md")
	p.must("/api/chat?key=Claude:b", nil, &c)
	hasNot(t, fmt.Sprint(c), "abcdefghijkl")

	// A short chat is shown where it stands.
	settings := s.Settings
	settings.Short = 100000
	p.must("/api/plan", settings, nil)
	p.must("/api/chat?key=Claude:a", nil, &c)
	want(t, c.Path, "Months/Archive 2026-01.md")

	// Untick one, and only the other is written.
	settings = s.Settings
	p.must("/api/plan", Ask{Settings: settings, Pick: map[string]bool{"Claude:b": false}}, &v)
	want(t, v.Rows[1].Take, false)
	if code, _ := p.ask("/api/import", map[string]int{"Number": v.Number - 1}, nil); code != 409 {
		t.Error("imported from an old preview", code)
	}
	var d Done
	p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	want(t, d.Zip, filepath.Join(p.base, "Output", "Life archive 2026-12-31 0900.zip"))
	m := zipNames(t, d.Zip)
	has(t, m["Life archive/Chats/2026-01/2026-01-01 Điện áp.md"], "điện trở")
	want(t, len(m["Life archive/Chats/2026-01/2026-01-01 Second.md"]), 0)
	want(t, everything(t, filepath.Join(p.base, "Put exports here")), exports)

	p.must("/api/show", map[string]string{"What": "zip"}, nil)
	want(t, p.seen, []string{d.Zip})

	// After a restart the same export has nothing new, and undo still works.
	p.start()
	p.must("/api/state", nil, &s)
	want(t, s.Last.Notes, d.Notes)
	p.must("/api/look", s.Settings, &v)
	want(t, v.New+v.Changed, 0)
	want(t, v.Rows[1].State, "left out")
	var u Undone
	p.must("/api/undo", map[string]string{}, &u)
	want(t, u.Removed > 0, true)
	if _, err := os.Stat(filepath.Join(p.base, "Output", "Life archive")); err == nil {
		t.Error("undo left the archive")
	}
	if code, text := p.ask("/api/undo", map[string]string{}, nil); code != 400 || !strings.Contains(text, "no import to undo") {
		t.Error(code, text)
	}
}

func TestVaultNamesAreAvoidedAndTheVaultIsNotTouched(t *testing.T) {
	p, home := newPage(t), t.TempDir()
	write(t, home, "wiki/Archive 2026-01.md", "mine")
	before := everything(t, home)
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	s.Settings.Vault = `"` + home + `"`
	var v Preview
	p.must("/api/look", s.Settings, &v)
	want(t, v.VaultNotes, 1)
	p.must("/api/import", map[string]int{"Number": v.Number}, nil)
	out := everything(t, filepath.Join(p.base, "Output", "Life archive"))
	want(t, out["Months/Archive 2026-01.md"], "")
	want(t, everything(t, home), before)
	p.start()
	p.must("/api/state", nil, &s)
	want(t, s.Settings.Vault, home)
}

func TestWritingIntoTheVaultMakesABackupFirst(t *testing.T) {
	p, home := newPage(t), t.TempDir()
	write(t, home, "wiki/Home.md", "mine")
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	s.Settings.Vault, s.Settings.Mode = home, "vault"
	var v Preview
	p.must("/api/look", s.Settings, &v)
	var d Done
	p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	want(t, zipNames(t, d.Backup), map[string]string{"wiki/": "", "wiki/Home.md": "mine"})
	want(t, d.Zip, "")
	want(t, everything(t, home)["Life archive/Life archive home.md"] != "", true)
	p.must("/api/undo", map[string]string{}, nil)
	want(t, everything(t, home), map[string]string{"./": "", "wiki/": "", "wiki/Home.md": "mine"})

	s.Settings.Vault = ""
	if code, _ := p.ask("/api/look", s.Settings, nil); code != 400 {
		t.Error("vault mode without a vault", code)
	}
	s.Settings.Vault = p.base // the backup would be inside the vault
	if code, text := p.ask("/api/look", s.Settings, nil); code != 400 || !strings.Contains(text, "inside") {
		t.Error(code, text)
	}
}

func TestMadeUpExamplesGetTheirOwnFolder(t *testing.T) {
	p := newPage(t)
	write(t, p.base, "Made-up examples/conversations.json", claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	want(t, s.Examples, filepath.Join(p.base, "Made-up examples"))
	s.Settings.Exports = s.Examples
	s.Settings.Mode = "vault"
	s.Settings.Vault = t.TempDir()
	var v Preview
	p.must("/api/look", s.Settings, &v)
	var d Done
	p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	want(t, filepath.Dir(d.Folder), filepath.Join(p.base, "Output", "Example"))
	want(t, len(everything(t, s.Settings.Vault)), 1)
	p.start()
	p.must("/api/state", nil, &s)
	want(t, s.Settings.Exports, filepath.Join(p.base, "Put exports here"))
}

func TestAnEmptyExportsFolderIsExplained(t *testing.T) {
	p := newPage(t)
	var s State
	p.must("/api/state", nil, &s)
	var v Preview
	p.must("/api/look", s.Settings, &v)
	want(t, len(v.Rows), 0)
	if code, _ := p.ask("/api/import", map[string]int{"Number": v.Number}, nil); code != 400 {
		t.Error("imported nothing", code)
	}
	s.Settings.Exports = filepath.Join(p.base, "nowhere")
	if code, text := p.ask("/api/look", s.Settings, nil); code != 400 || !strings.Contains(text, "no folder") {
		t.Error(code, text)
	}
}

func TestSettingsMovesWhenTheProgramFolderCannotBeWritten(t *testing.T) {
	other := filepath.Join(t.TempDir(), "own")
	file := filepath.Join(t.TempDir(), "file") // a folder below a file cannot be made
	os.WriteFile(file, nil, 0o644)
	a, err := NewApp(file, other)
	if err != nil {
		t.Fatal(err)
	}
	want(t, a.base, other)
}

func TestTheExamplesDoNotGetInTheWayOfTheRealThing(t *testing.T) {
	p := newPage(t)
	export := claudeExport(claudeChat("a", "A", long))
	write(t, p.base, "Made-up examples/conversations.json", export)
	p.export(export)
	var s State
	p.must("/api/state", nil, &s)
	example := s.Settings
	example.Exports = s.Examples
	var v Preview
	var d Done
	var u Undone
	run := func(q Settings) {
		p.must("/api/look", q, &v)
		p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	}
	run(example)
	run(s.Settings)
	want(t, d.Again, false)
	want(t, len(everything(t, d.Folder)["Months/Archive 2026-01.md"]) > 0, true)

	// Undo on the first screen takes back what that screen names, not what was
	// looked at last.
	p.must("/api/look", example, &v)
	p.must("/api/undo", map[string]bool{"Latest": false}, &u)
	want(t, u.Removed > 0, true)
	if _, err := os.Stat(filepath.Join(p.base, "Output", "Life archive")); err == nil {
		t.Error("the real import was not taken back")
	}
	if _, err := os.Stat(filepath.Join(p.base, "Output", "Example", "Life archive")); err != nil {
		t.Error("the example was taken back", err)
	}

	// Undo after an import takes back that import.
	run(s.Settings)
	run(Settings{Exports: s.Examples, Folder: "Other", Short: 0, Mode: "zip"})
	p.must("/api/undo", map[string]bool{"Latest": true}, &u)
	if _, err := os.Stat(filepath.Join(p.base, "Output", "Example", "Other")); err == nil {
		t.Error("the latest import was not taken back")
	}

	// A second import says so, because its ZIP would replace edited notes.
	p.export(claudeExport(claudeChat("a", "A", long), claudeChat("b", "B", long+" more")))
	run(s.Settings)
	want(t, d.Again, true)
}

func TestADamagedUndoRecordDoesNotLockTheFirstScreen(t *testing.T) {
	p := newPage(t)
	write(t, p.base, "Output/Life archive/.importer/undo/2026-01-01 000000/journal.json", "{")
	p.must("/api/state", nil, &State{})
}

// facebook puts a small Facebook export and one photo folder in place.
func (p *page) facebook() (photosAt string) {
	write(p.t, p.base, "Put exports here/fb/"+profile, broken(`{"profile_v2":{"name":{"full_name":"`+me+`"}}}`))
	var all []line
	for i := range 70 {
		all = append(all, line{lan, int64(i * 60), content(fmt.Sprintf("Nói về đàn guitar số %d nhé", i))})
	}
	all = append(all, line{me, 5000, content("Hẹn thứ bảy") + `,"photos":[{"uri":"` + inbox + `lan_1/photos/a.jpg","creation_timestamp":1796437400}],"reactions":[{"reaction":"❤","actor":"` + lan + `"}]`})
	write(p.t, p.base, "Put exports here/fb/"+inbox+"lan_1/message_1.json", thread("inbox/lan_1", lan, two, all...))
	write(p.t, p.base, "Put exports here/fb/"+inbox+"lan_1/photos/a.jpg", "\xff\xd8\xffpicture a")
	dir := p.t.TempDir()
	write(p.t, dir, "IMG_20261206_101112.jpg", "\xff\xd8\xffpicture b")
	return dir
}

func TestMessagesAndPhotosOnThePage(t *testing.T) {
	p := newPage(t)
	dir := p.facebook()
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	q := s.Settings
	q.Photos, q.CopyPhotos = `"`+dir+`"`, true
	var v Preview
	p.must("/api/look", q, &v)
	want(t, v.Me, me)
	want(t, v.NoName, false)
	want(t, v.Copies, 2)
	want(t, v.CopySize, int64(24))
	rows := map[string]Row{}
	for _, r := range v.Rows {
		rows[r.Key] = r
	}
	want(t, len(rows), 3)
	want(t, rows["Messenger:1"].Last, "2026-12-05")
	want(t, rows["Photos:2026-12"].Messages, 2)

	// All words have to be in one message, or in the name of the person.
	var hits []Hit
	p.must("/api/search?q=so+69+guitar", nil, &hits)
	want(t, len(hits), 1)
	want(t, hits[0].Key, "Messenger:1")
	p.must("/api/search?q=thu+bay+guitar", nil, &hits)
	want(t, len(hits), 0)
	p.must("/api/search?q=lan+thu+bay", nil, &hits)
	want(t, len(hits), 1)
	p.must("/api/search?q=20261206", nil, &hits)
	want(t, hits[0].Key, "Photos:2026-12")

	// A long conversation comes in parts.
	var c Shown
	p.must("/api/chat?key=Messenger:1", nil, &c)
	want(t, c.Total, 71)
	want(t, len(c.Messages), pageOfMessages)
	want(t, c.Path, "Private/Messages/Lan Phạm/2026-12 Lan Phạm.md")
	has(t, c.Note, "kind: chat")
	p.must(fmt.Sprintf("/api/chat?key=Messenger:1&from=%d", pageOfMessages), nil, &c)
	want(t, len(c.Messages), 71-pageOfMessages)
	last := c.Messages[len(c.Messages)-1]
	want(t, last.Who, "You")
	want(t, last.Small, []string{"❤ Lan Phạm"})
	want(t, last.Pics, []bool{true})
	if code, _ := p.ask("/api/chat?key=Messenger:1&from=-3", nil, nil); code != 400 {
		t.Error(code)
	}

	// Pictures come from their own place, and only those that the preview shows.
	code, text := p.ask("/api/photo?key=Messenger:1&message=70&file=0", nil, nil)
	want(t, code, 200)
	want(t, text, "\xff\xd8\xffpicture a")
	p.must("/api/chat?key=Photos:2026-12", nil, &c)
	want(t, len(c.Messages), 2)
	has(t, c.Path, "Photos 2026-12.md")
	want(t, c.Messages[1].At, "2026-12-06 10:11")
	code, text = p.ask("/api/photo?key=Photos:2026-12&message=1&file=0", nil, nil)
	want(t, text, "\xff\xd8\xffpicture b")
	for _, bad := range []string{"message=2&file=0", "message=0&file=1", "message=-1&file=0", "message=x&file=0"} {
		if code, _ := p.ask("/api/photo?key=Photos:2026-12&"+bad, nil, nil); code != 400 {
			t.Error(bad, code)
		}
	}

	var d Done
	p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	want(t, d.Copies, 2)
	want(t, d.Private, true)
	want(t, d.Notes, v.New)
	m := zipNames(t, d.Zip)
	want(t, m["Life archive/Private/Photos/2026-12/2026-12-06 101112 IMG_20261206_101112.jpg"], "\xff\xd8\xffpicture b")

	var share string
	p.must("/api/share", map[string]string{}, &share)
	want(t, share, filepath.Join(p.base, "Output", "Life archive to share 2026-12-31 0900.zip"))
	for name, text := range zipNames(t, share) {
		if strings.Contains(name+text, "Lan") || strings.Contains(name, "Private") {
			t.Error("the copy to share holds", name)
		}
	}
	p.must("/api/show", map[string]string{"What": "share"}, nil)
	want(t, p.seen[len(p.seen)-1], share)

	// The choices are kept.
	p.start()
	p.must("/api/state", nil, &s)
	want(t, s.Settings.Photos, dir)
	want(t, s.Settings.CopyPhotos, true)
	p.must("/api/look", s.Settings, &v)
	want(t, v.New+v.Changed+v.Copies, 0)

	q.Photos = filepath.Join(dir, "nowhere")
	if code, text := p.ask("/api/look", q, nil); code != 400 || !strings.Contains(text, "photos") {
		t.Error(code, text)
	}
}

func TestANameCanBeGiven(t *testing.T) {
	p := newPage(t)
	write(t, p.base, "Put exports here/fb/"+inbox+"x_1/message_1.json", thread("inbox/x_1", "Nhóm", []string{"An", "Bình", "Chi"}, line{"An", 0, content("a")}, line{"Bình", 9, content("b") + `,"share":{"link":"https://example.com/x"}`}))
	var s State
	p.must("/api/state", nil, &s)
	var v Preview
	p.must("/api/look", s.Settings, &v)
	want(t, v.NoName, true)
	s.Settings.Me = "Bình"
	p.must("/api/look", s.Settings, &v)
	want(t, v.NoName, false)
	want(t, v.Me, "Bình")
	var c Shown
	p.must("/api/chat?key=Messenger:1", nil, &c)
	want(t, c.Messages[1].Who, "You")
	want(t, c.Messages[1].Links, []string{"https://example.com/x"})
	has(t, c.Path, "Private/Groups/")
	var hits []Hit
	p.must("/api/search?q=example.com", nil, &hits)
	want(t, len(hits), 1)

	// The examples bring their own name and photos.
	write(t, p.base, "Made-up examples/fb/"+profile, broken(`{"profile_v2":{"name":{"full_name":"An"}}}`))
	write(t, p.base, "Made-up examples/fb/"+inbox+"x_1/message_1.json", thread("inbox/x_1", "Nhóm", []string{"An", "Bình", "Chi"}, line{"An", 0, content("a")}))
	s.Settings.Exports, s.Settings.Photos = filepath.Join(p.base, "Made-up examples"), filepath.Join(p.base, "Put exports here")
	p.must("/api/look", s.Settings, &v)
	want(t, v.Me, "An")
}

// The clock of a camera is not shifted, and a day stays a day.
func TestPhotoTimesOnThePage(t *testing.T) {
	p := newPage(t)
	write(t, p.base, "Put exports here/IMG_20261231_233000.jpg", "\xff\xd8\xffa")
	write(t, p.base, "Put exports here/IMG-20261031-WA0001.jpg", "\xff\xd8\xffbb")
	write(t, p.base, "Put exports here/scan.jpg", "\xff\xd8\xffccc")
	var s State
	p.must("/api/state", nil, &s)
	var v Preview
	p.must("/api/look", s.Settings, &v)
	var days []string
	for _, r := range v.Rows {
		days = append(days, r.Day+"|"+r.Last)
	}
	want(t, days, []string{"|", "2026-10-31|2026-10-31", "2026-12-31|2026-12-31"})
	var c Shown
	p.must("/api/chat?key=Photos:2026-12", nil, &c)
	want(t, c.Messages[0].At, "2026-12-31 23:30")
	p.must("/api/chat?key=Photos:2026-10", nil, &c)
	want(t, c.Messages[0].At, "2026-10-31")
	p.must("/api/chat?key=Photos:undated", nil, &c)
	want(t, c.Messages[0].At, "")
}

func TestAPreviewAfterAnImportCutOffAsksForUndoFirst(t *testing.T) {
	p := newPage(t)
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	var v Preview
	p.must("/api/look", s.Settings, &v)
	p.must("/api/import", map[string]int{"Number": v.Number}, nil)
	at := filepath.Join(p.base, "Output", "Life archive", undoDir)
	l, _ := os.ReadDir(at)
	journal := filepath.Join(at, l[0].Name(), "journal.json")
	b, _ := os.ReadFile(journal)
	os.WriteFile(journal, []byte(strings.Replace(string(b), `"finished":true`, `"finished":false`, 1)), 0o644)
	if code, text := p.ask("/api/look", s.Settings, nil); code != 400 || !strings.Contains(text, "Undo it first") {
		t.Error(code, text)
	}
	p.must("/api/undo", map[string]string{}, nil)
	p.must("/api/look", s.Settings, &v)
	want(t, v.New, 3)
}

func TestTheBackupTellsWhatItLeftOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need rights there")
	}
	p, home := newPage(t), t.TempDir()
	os.Symlink(t.TempDir(), filepath.Join(home, "elsewhere"))
	p.export(claudeExport(claudeChat("a", "A", long)))
	var s State
	p.must("/api/state", nil, &s)
	s.Settings.Vault, s.Settings.Mode = home, "vault"
	var v Preview
	p.must("/api/look", s.Settings, &v)
	var d Done
	p.must("/api/import", map[string]int{"Number": v.Number}, &d)
	want(t, d.LeftOut, []string{"elsewhere"})
}

func TestAHalfZipOfAnEarlierRunIsClearedAway(t *testing.T) {
	p := newPage(t)
	old, fresh, other := filepath.Join(p.base, backupsDir, "a.zip.part"), filepath.Join(p.base, outputDir, "b.zip.part"), filepath.Join(p.base, outputDir, "mine.part")
	for _, f := range []string{old, fresh, other} {
		write(t, filepath.Dir(f), filepath.Base(f), "half")
	}
	day := time.Now().Add(-25 * time.Hour)
	os.Chtimes(old, day, day)
	os.Chtimes(other, day, day)
	p.start()
	_, err := os.Stat(old)
	want(t, errors.Is(err, fs.ErrNotExist), true)
	want(t, len(everything(t, filepath.Join(p.base, outputDir))), 3)
}

func TestTheGuideOpensFromThePage(t *testing.T) {
	p := newPage(t)
	var s State
	p.must("/api/state", nil, &s)
	want(t, s.Guide, false)
	if code, _ := p.ask("/api/show", map[string]string{"What": "guide"}, nil); code != 400 {
		t.Error(code)
	}
	write(t, p.base, "Guide.html", "help")
	p.must("/api/state", nil, &s)
	want(t, s.Guide, true)
	p.must("/api/show", map[string]string{"What": "guide"}, nil)
	want(t, p.seen, []string{filepath.Join(p.base, "Guide.html")})
}
