package main

import (
	"errors"
	"regexp"
	"strings"
)

var errNoMessages = errors.New("no messages")

// Older Claude exports put this block where thinking or a tool step was.
var claudeGap = regexp.MustCompile("(?s)`{3,}\\s*This block is not supported on your current device yet\\.?\\s*`{3,}")

// The oldest exports hold documents inside the text itself.
var (
	oldDoc      = regexp.MustCompile(`(?s)<antArtifact([^>]*)>(.*?)</antArtifact>`)
	oldThinking = regexp.MustCompile(`(?s)<antThinking>.*?</antThinking>`)
	oldAttr     = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

const noParent = "00000000-0000-4000-8000-000000000000"

func readClaude(v obj, projects map[string]string) (*Chat, error) {
	c := &Chat{Service: "Claude", ID: v.str("uuid", "id"), Title: v.str("name", "title"),
		Started: v.when("created_at"), Last: v.when("updated_at")}
	project := v.obj("project")
	if c.Project = project.str("name"); c.Project == "" {
		c.Project = projects[firstOf(v.str("project_uuid"), project.str("uuid"))]
	}
	var all []obj
	for _, m := range v.list("chat_messages") {
		if m := asObj(m); m != nil {
			all = append(all, m)
		} else {
			c.unknown("message")
		}
	}
	path := claudePath(all, v.str("current_leaf_message_uuid"))
	c.Other = len(all) - len(path)
	docs := &docs{chat: c}
	for _, m := range path {
		msg := claudeMessage(m, c, docs)
		if msg.Text != "" || len(msg.Files) > 0 || len(msg.Extra) > 0 {
			c.Messages = append(c.Messages, msg)
		}
	}
	c.Docs = docs.list
	if len(c.Messages) == 0 {
		return c, errNoMessages
	}
	c.settle()
	return c, nil
}

func firstOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// claudePath picks the messages of the version that was last in use. Editing a
// message starts a new branch from its parent. Exports without usable parent
// links are read in the order they are written.
func claudePath(all []obj, leaf string) []obj {
	byID := map[string]int{}
	for i, m := range all {
		if id := m.str("uuid"); id != "" {
			byID[id] = i
		}
	}
	linked := false
	last := len(all) - 1
	for i, m := range all {
		if _, ok := byID[m.str("parent_message_uuid")]; ok {
			linked = true
		}
		if !m.when("created_at").Before(all[last].when("created_at")) {
			last = i
		}
	}
	if !linked {
		return all
	}
	if i, ok := byID[leaf]; ok {
		last = i
	}
	var path []obj
	seen := map[int]bool{}
	for i := last; ; {
		if seen[i] {
			return all
		}
		seen[i] = true
		path = append([]obj{all[i]}, path...)
		parent := all[i].str("parent_message_uuid")
		if parent == "" || parent == noParent {
			return path
		}
		next, ok := byID[parent]
		if !ok {
			return all
		}
		i = next
	}
}

func claudeMessage(m obj, c *Chat, docs *docs) Message {
	msg := Message{Who: m.str("sender"), At: m.when("created_at")}
	switch msg.Who {
	case "human":
		msg.Who = "You"
	case "assistant":
		msg.Who = "Claude"
	case "":
		msg.Who = "Unknown"
	}
	var text []string
	for _, p := range m.list("content") {
		b := asObj(p)
		switch kind := b.str("type"); kind {
		case "text":
			text = append(text, docs.fromText(b.str("text")))
			for _, r := range b.list("citations") {
				r := asObj(r)
				msg.Links = addNew(msg.Links, webOnly(firstOf(r.str("url"), r.obj("details").str("url"))))
			}
		case "thinking", "redacted_thinking":
			c.left("thinking")
		case "tool_use":
			if line := docs.claudeTool(b.str("name"), b.obj("input")); line != "" {
				text = append(text, line)
			} else {
				c.left("tool steps")
			}
		case "tool_result", "server_tool_use", "web_search_tool_result", "token_budget", "flag":
			c.left("tool steps")
		case "image", "document", "file":
			msg.Files = addNew(msg.Files, firstOf(b.str("file_name", "title", "name"), kind))
		default:
			c.unknown(firstOf(kind, "no type"))
			if t := b.str("text"); t != "" {
				text = append(text, t)
			} else {
				text = append(text, "Part of an unknown kind:\n\n```json\n"+shown(p)+"\n```")
			}
		}
	}
	msg.Text = joinText(text)
	if msg.Text == "" {
		msg.Text = strings.TrimSpace(claudeGap.ReplaceAllString(clean(docs.fromText(m.str("text"))), ""))
	}
	for _, a := range m.list("attachments") {
		a := asObj(a)
		name := firstOf(a.str("file_name"), "Pasted text")
		if t := clean(a.str("extracted_content")); strings.TrimSpace(t) != "" {
			msg.Extra = append(msg.Extra, Pasted{name, t})
		} else {
			msg.Files = addNew(msg.Files, name)
		}
	}
	for _, f := range append(m.list("files"), m.list("files_v2")...) {
		name := firstOf(asObj(f).str("file_name"), "Unnamed file")
		if !hasPasted(msg.Extra, name) {
			msg.Files = addNew(msg.Files, name)
		}
	}
	return msg
}

func hasPasted(l []Pasted, name string) bool {
	for _, p := range l {
		if p.Name == name {
			return true
		}
	}
	return false
}

func addNew(l []string, s string) []string {
	if s = strings.Join(strings.Fields(clean(s)), " "); s == "" {
		return l
	}
	for _, v := range l {
		if v == s {
			return l
		}
	}
	return append(l, s)
}

func webOnly(s string) string {
	if strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") {
		return s
	}
	return ""
}

func joinText(parts []string) string {
	var out []string
	for _, p := range parts {
		if p = strings.Trim(clean(p), "\n"); strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n\n")
}
