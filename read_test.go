package main

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func claude(t *testing.T, js string) *Chat {
	t.Helper()
	v, err := parse([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	c, err := readClaude(asObj(v), map[string]string{"p1": "Robot arm"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func gpt(t *testing.T, js string) *Chat {
	t.Helper()
	v, err := parse([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	c, err := readChatGPT(asObj(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func said(c *Chat) (out []string) {
	for _, m := range c.Messages {
		out = append(out, m.Who+": "+m.Text)
	}
	return
}

func want(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %.700s\nwant %.700s", fmt.Sprintf("%#v", got), fmt.Sprintf("%#v", want))
	}
}

func TestClaudeReadsBlocksNotTheFlatText(t *testing.T) {
	c := claude(t, `{"uuid":"c1","name":"  Motor\n choice ","created_at":"2026-12-29T07:03:11.123456Z","updated_at":"2026-12-29T07:09:00Z","project_uuid":"p1",
	"chat_messages":[
	 {"uuid":"a","sender":"human","text":"which motor?","content":[{"type":"text","text":"which motor?"}],"created_at":"2026-12-29T07:03:11Z",
	  "attachments":[{"file_name":"spec.txt","extracted_content":"12 V"}],"files":[{"file_name":"spec.txt"},{"file_name":"photo.jpg"}]},
	 {"uuid":"b","sender":"assistant","text":"x\n`+"```\\nThis block is not supported on your current device yet.\\n```"+`","created_at":"2026-12-29T07:04:00Z",
	  "content":[{"type":"thinking","thinking":"hm"},{"type":"tool_use","name":"web_search","input":{"query":"q"}},{"type":"tool_result","content":[]},{"type":"text","text":"A stepper.","citations":[{"url":"https://example.org/a"}]},{"type":"hologram","data":{"x":1}}]}]}`)
	want(t, c.Title, "Motor choice")
	want(t, c.Project, "Robot arm")
	want(t, c.Started.Format("15:04:05"), "07:03:11")
	want(t, c.Messages[0].Extra, []Pasted{{"spec.txt", "12 V"}})
	want(t, c.Messages[0].Files, []string{"photo.jpg"})
	if s := c.Messages[1].Text; !strings.HasPrefix(s, "A stepper.") || !strings.Contains(s, `"x": 1`) || strings.Contains(s, "not supported") {
		t.Errorf("answer = %q", s)
	}
	want(t, c.Messages[1].Links, []string{"https://example.org/a"})
	want(t, c.Left, map[string]int{"thinking": 1, "tool steps": 2})
	want(t, c.Unknown, map[string]int{"hologram": 1})
	want(t, c.Original(), "https://claude.ai/chat/c1")
}

func TestClaudeUsesFlatTextOfOldExports(t *testing.T) {
	c := claude(t, `{"uuid":"c","name":"","chat_messages":[
	 {"sender":"human","text":"## How do I tune a PID loop?\nmore","created_at":"2024-05-01T10:00:00Z"},
	 {"sender":"assistant","text":"Start with P.\n`+"```\\nThis block is not supported on your current device yet.\\n```"+`","content":[]}]}`)
	want(t, c.Title, "How do I tune a PID loop?")
	want(t, said(c), []string{"You: ## How do I tune a PID loop?\nmore", "Claude: Start with P."})
	want(t, c.Last.IsZero(), false)
}

func TestClaudeFollowsTheVersionLastInUse(t *testing.T) {
	c := claude(t, `{"uuid":"c","chat_messages":[
	 {"uuid":"1","parent_message_uuid":"00000000-0000-4000-8000-000000000000","sender":"human","text":"first try","created_at":"2026-01-01T10:00:00Z"},
	 {"uuid":"2","parent_message_uuid":"1","sender":"assistant","text":"old answer","created_at":"2026-01-01T10:01:00Z"},
	 {"uuid":"3","parent_message_uuid":"00000000-0000-4000-8000-000000000000","sender":"human","text":"second try","created_at":"2026-01-01T10:02:00Z"},
	 {"uuid":"4","parent_message_uuid":"3","sender":"assistant","text":"new answer","created_at":"2026-01-01T10:03:00Z"}]}`)
	want(t, said(c), []string{"You: second try", "Claude: new answer"})
	want(t, c.Other, 2)
}

func TestClaudeKeepsEveryMessageWhenLinksAreBroken(t *testing.T) {
	for _, parent := range []string{`"gone"`, `null`, `"2"`} { // missing, absent, a circle
		c := claude(t, `{"uuid":"c","chat_messages":[
		 {"uuid":"1","parent_message_uuid":`+parent+`,"sender":"human","text":"a","created_at":"2026-01-01T10:00:00Z"},
		 {"uuid":"2","parent_message_uuid":`+strings.Replace(parent, "2", "1", 1)+`,"sender":"assistant","text":"b","created_at":"2026-01-01T10:01:00Z"}]}`)
		want(t, said(c), []string{"You: a", "Claude: b"})
	}
}

func TestClaudeDocumentsKeepTheirLastVersion(t *testing.T) {
	c := claude(t, `{"uuid":"c","name":"x","chat_messages":[{"sender":"assistant","content":[
	 {"type":"text","text":"Here."},
	 {"type":"tool_use","name":"artifacts","input":{"id":"d","command":"create","title":"Plan","type":"application/vnd.ant.code","language":"Python","content":"a = 1\nb = 2"}},
	 {"type":"tool_use","name":"artifacts","input":{"id":"d","command":"update","old_str":"b = 2","new_str":"b = $3"}},
	 {"type":"tool_use","name":"artifacts","input":{"id":"e","command":"create","title":"Page","type":"text/html","content":"<p>"}},
	 {"type":"tool_use","name":"artifacts","input":{"id":"e","command":"update","old_str":"nowhere","new_str":"y"}}]},
	 {"sender":"assistant","text":"<antThinking>no</antThinking>Old <antArtifact identifier=\"o\" type=\"text/markdown\" title=\"A &amp; B\">\n# Hi\n</antArtifact> done"}]}`)
	want(t, c.Docs, []Doc{{"d", "Plan", "python", "a = 1\nb = $3", ""}, {"e", "Page", "html", "<p>", missedChange}, {"o", "A & B", "markdown", "# Hi", ""}})
	want(t, strings.Contains(c.Messages[1].Text, "Hi"), false)
	want(t, strings.HasPrefix(c.Messages[0].Text, "Here.\n\n*Document: Plan*"), true)
}

func TestStrangeValuesDoNotStopAChat(t *testing.T) {
	c := claude(t, `{"uuid":5,"name":{"a":1},"created_at":null,"chat_messages":[7,null,{"sender":"human","text":["no"],"content":"no","files":3,"attachments":{}},{"sender":"human","text":"still here"}]}`)
	want(t, said(c), []string{"You: still here"})
	want(t, c.Unknown["message"], 2)
	want(t, c.ID, "5")
}

const gptChat = `{"conversation_id":"g1","title":"Trip","create_time":1767000000.5,"update_time":1767000100.0,"current_node":"n5","mapping":{
 "root":{"id":"root","message":null,"parent":null,"children":["n1"]},
 "n1":{"message":{"author":{"role":"system"},"content":{"content_type":"text","parts":[""]},"metadata":{"is_visually_hidden_from_conversation":true}},"parent":"root","children":["n2","x2"]},
 "n2":{"message":{"author":{"role":"user"},"create_time":1767000001,"content":{"content_type":"multimodal_text","parts":[{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_abc"},"Where is this?"]},"metadata":{"attachments":[{"id":"file_abc","name":"lake.png"},{"id":"file_def","name":"notes.pdf"}]}},"parent":"n1","children":["n3"]},
 "x2":{"message":{"author":{"role":"user"},"create_time":1767000000,"content":{"content_type":"text","parts":["earlier wording"]}},"parent":"n1","children":[]},
 "n3":{"message":{"author":{"role":"assistant"},"recipient":"web.run","create_time":1767000002,"content":{"content_type":"code","language":"unknown","text":"search()"}},"parent":"n2","children":["n4"]},
 "n4":{"message":{"author":{"role":"assistant"},"recipient":"all","create_time":null,"content":{"content_type":"thoughts","thoughts":[]}},"parent":"n3","children":["n5"]},
 "n5":{"message":{"author":{"role":"assistant"},"recipient":"all","create_time":1767000003,"content":{"content_type":"text","parts":["Hoan Kiem \ue200entity\ue202[\"place\",\"Lake\",\"x\"]\ue201 in Hanoi.\ue200cite\ue202turn0search0\ue201 Old.【3†source】"]},
   "metadata":{"content_references":[{"matched_text":"\ue200cite\ue202turn0search0\ue201","alt":"([Guide](https://example.org/lake))","items":[{"title":"Guide","url":"https://example.org/lake"}]}]}},"parent":"n4","children":[]}}}`

func TestChatGPTFollowsTheOpenBranch(t *testing.T) {
	c := gpt(t, gptChat)
	want(t, said(c), []string{"You: Where is this?", "ChatGPT: Hoan Kiem Lake in Hanoi.([Guide](https://example.org/lake)) Old."})
	want(t, c.Messages[0].Files, []string{"lake.png", "notes.pdf"})
	want(t, c.Messages[1].Links, []string{"https://example.org/lake"})
	want(t, c.Other, 1)
	want(t, c.Left, map[string]int{"tool steps": 1, "thinking": 1})
	want(t, c.Original(), "https://chatgpt.com/c/g1")
}

func TestChatGPTWithoutAnOpenNodeTakesTheNewestEnd(t *testing.T) {
	c := gpt(t, strings.Replace(gptChat, `"current_node":"n5"`, `"current_node":null`, 1))
	want(t, len(c.Messages), 2)
	want(t, c.Messages[0].Text, "Where is this?")
}

func TestChatGPTCanvasAndPictures(t *testing.T) {
	c := gpt(t, `{"id":"g","title":null,"current_node":"4","mapping":{
	"1":{"message":{"author":{"role":"assistant"},"recipient":"canmore.create_textdoc","content":{"content_type":"code","text":"{\"name\":\"essay\",\"type\":\"document\",\"content\":\"one two\"}"}},"parent":null},
	"2":{"message":{"author":{"role":"assistant"},"recipient":"canmore.update_textdoc","content":{"content_type":"code","text":"{\"updates\":[{\"pattern\":\"two\",\"replacement\":\"$1 three\"}]}"}},"parent":"1"},
	"3":{"message":{"author":{"role":"tool","name":"dalle.text2im"},"content":{"content_type":"multimodal_text","parts":[{"content_type":"image_asset_pointer","asset_pointer":"file-service://file-1","metadata":{"dalle":{"prompt":"A red kite"}}}]}},"parent":"2"},
	"4":{"message":{"author":{"role":"assistant"},"content":{"content_type":"new_thing","text":"kept"}},"parent":"3"}}}`)
	want(t, c.Docs, []Doc{{"canvas:essay", "essay", "markdown", "one $1 three", ""}})
	want(t, c.Messages[2].Files, []string{"Picture made by ChatGPT: A red kite"})
	want(t, c.Messages[3].Text, "kept")
	want(t, c.Unknown, map[string]int{"new_thing": 1})
}

func TestTimes(t *testing.T) {
	v, _ := parse([]byte(`{"a":1767000000.25,"b":"1767000000","c":1767000000000,"d":"2025-12-29T09:20:00+00:00","z":0,"y":"0001-01-01T00:00:00Z","x":"soon"}`))
	for _, k := range []string{"a", "b", "c", "d"} {
		want(t, asObj(v).when(k).Format("2006-01-02 15:04"), "2025-12-29 09:20")
	}
	for _, k := range []string{"x", "y", "z", "none"} {
		want(t, asObj(v).when(k).IsZero(), true)
	}
}

func TestFileNames(t *testing.T) {
	for in, out := range map[string]string{
		"What is C#? [part 1/2]":          "What is C part 1 2",
		"con":                             "con note",
		"Nul.txt":                         "Nul txt note",
		"aux .tar.gz":                     "aux tar.gz note",
		"console.log":                     "console.log",
		"  .. ":                           "Untitled",
		"Thie\u0302\u0301t bị\u202e điện": "Thiết bị điện",
		"the `ls` $x$ for $5":             "the ls x for $5",
		"a|b^c\nd":                        "a b c d",
	} {
		want(t, fileName(in), out)
	}
	if n := len([]rune(fileName(strings.Repeat("word ", 40)))); n > 60 {
		t.Errorf("%d characters", n)
	}
}
