package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

func readChatGPT(v obj) (*Chat, error) {
	c := &Chat{Service: "ChatGPT", ID: v.str("conversation_id", "id"), Title: v.str("title"),
		Started: v.when("create_time"), Last: v.when("update_time")}
	nodes := v.obj("mapping")
	path, onPath := gptPath(nodes, v.str("current_node")), map[string]bool{}
	docs := &docs{chat: c}
	for _, id := range path {
		onPath[id] = true
		if m := asObj(nodes[id]).obj("message"); m != nil {
			c.gptMessage(m, docs)
		}
	}
	for id := range nodes {
		if m := asObj(nodes[id]).obj("message"); !onPath[id] && m != nil {
			other := Chat{}
			other.gptMessage(m, nil)
			c.Other += len(other.Messages)
		}
	}
	c.Docs = docs.list
	if len(c.Messages) == 0 {
		return c, errNoMessages
	}
	c.settle()
	return c, nil
}

// gptPath walks from the message that was last in view up to the first one.
func gptPath(nodes obj, at string) []string {
	if asObj(nodes[at]) == nil {
		at = ""
		for id, n := range nodes {
			n := asObj(n)
			if len(n.list("children")) > 0 || n.obj("message") == nil {
				continue
			}
			t, best := n.obj("message").when("create_time"), asObj(nodes[at]).obj("message").when("create_time")
			if at == "" || t.After(best) || t.Equal(best) && id > at {
				at = id
			}
		}
	}
	var path []string
	seen := map[string]bool{}
	for at != "" && !seen[at] && asObj(nodes[at]) != nil {
		seen[at] = true
		path = append(path, at)
		at = asObj(nodes[at]).str("parent")
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

func (c *Chat) gptMessage(m obj, docs *docs) {
	meta, content := m.obj("metadata"), m.obj("content")
	kind, role, to := content.str("content_type"), m.obj("author").str("role"), m.str("recipient")
	msg := Message{At: m.when("create_time")}
	switch role {
	case "user":
		msg.Who = "You"
	case "assistant", "tool":
		msg.Who = "ChatGPT"
	default:
		if kind != "text" || len(joinText(texts(content.list("parts")))) > 0 {
			c.left("service instructions")
		}
		return
	}
	if kind == "user_editable_context" || kind == "model_editable_context" {
		c.left("service instructions")
		return
	}
	if meta.yes("is_visually_hidden_from_conversation") || m.str("weight") == "0" || m.str("weight") == "0.0" {
		if kind != "text" || joinText(texts(content.list("parts"))) != "" {
			c.left("hidden messages")
		}
		return
	}
	if role == "assistant" && to != "" && to != "all" {
		body := firstOf(content.str("text"), strings.Join(texts(content.list("parts")), ""))
		if docs != nil {
			if line := docs.canvas(to, body); line != "" {
				msg.Text = line
				c.Messages = append(c.Messages, msg)
				return
			}
		}
		c.left("tool steps")
		return
	}
	names := map[string]string{}
	for _, a := range meta.list("attachments") {
		a := asObj(a)
		names[fileID(a.str("id"))] = a.str("name")
	}
	var text []string
	switch kind {
	case "text", "multimodal_text", "":
		for _, p := range content.list("parts") {
			if s, ok := p.(string); ok {
				if role != "tool" {
					text = append(text, s)
				}
				continue
			}
			p := asObj(p)
			if p == nil {
				continue
			}
			spoken := firstOf(p.str("text"), p.obj("audio_transcription").str("text"))
			switch k := p.str("content_type"); k {
			case "image_asset_pointer":
				id := fileID(p.str("asset_pointer"))
				name := names[id]
				delete(names, id)
				if name == "" && role != "user" {
					name = "Picture made by ChatGPT"
					if t := firstWords(p.obj("metadata").obj("dalle").str("prompt"), 120); t != "" {
						name += ": " + t
					}
				}
				msg.Files = append(msg.Files, firstOf(name, "Picture"))
			case "audio_transcription":
				text = append(text, spoken)
			case "audio_asset_pointer", "real_time_user_audio_video_asset_pointer", "video_container_asset_pointer":
				c.left("recordings")
				if spoken != "" {
					text = append(text, spoken)
				}
			default:
				c.unknown(firstOf(k, "no type"))
				if spoken != "" {
					text = append(text, spoken)
				} else {
					text = append(text, "Part of an unknown kind:\n\n```json\n"+shown(map[string]any(p))+"\n```")
				}
			}
		}
	case "code":
		if role == "assistant" {
			lang := content.str("language")
			if lang == "unknown" {
				lang = ""
			}
			text = append(text, "```"+lang+"\n"+content.str("text")+"\n```")
		}
	case "thoughts", "reasoning_recap":
		c.left("thinking")
		return
	case "execution_output", "tether_browsing_display", "tether_quote", "sonic_webpage", "system_error", "computer_output":
		c.left("tool steps")
		return
	default:
		c.unknown(kind)
		text = append(text, firstOf(content.str("text", "result"), strings.Join(texts(content.list("parts")), "\n\n"),
			"Part of an unknown kind:\n\n```json\n"+shown(map[string]any(content))+"\n```"))
	}
	if role == "tool" && len(msg.Files) == 0 && len(text) == 0 {
		c.left("tool steps")
		return
	}
	for _, a := range meta.list("attachments") {
		if name, ok := names[fileID(asObj(a).str("id"))]; ok {
			msg.Files = addNew(msg.Files, firstOf(name, "Unnamed file"))
		}
	}
	msg.Text, msg.Links = gptSources(joinText(text), meta.list("content_references"))
	if msg.Text != "" || len(msg.Files) > 0 {
		c.Messages = append(c.Messages, msg)
	}
}

func texts(parts []any) []string {
	var out []string
	for _, p := range parts {
		if s, ok := p.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

var fileIDs = regexp.MustCompile(`file[-_][0-9A-Za-z]+`)

func fileID(s string) string { return strings.Replace(firstOf(fileIDs.FindString(s), s), "_", "-", 1) }

var (
	gptMark = regexp.MustCompile("\ue200([a-z_]*)((?:\ue202[^\ue200\ue201\ue202]*)*)\ue201")
	oldMark = regexp.MustCompile(`【\d+(?::\d+)?†[^】\n]*】`)
)

// gptSources replaces the invisible citation marks in an answer with what the
// site shows there, and gathers the addresses behind them.
func gptSources(s string, refs []any) (string, []string) {
	var links []string
	for _, r := range refs {
		r := asObj(r)
		for _, i := range r.list("items") {
			links = addNew(links, webOnly(asObj(i).str("url")))
		}
		links = addNew(links, webOnly(r.str("url")))
		if from := clean(r.str("matched_text")); strings.TrimSpace(from) != "" && strings.Contains(from, "\ue200") {
			s = strings.Replace(s, from, clean(r.str("alt")), 1)
		}
	}
	s = gptMark.ReplaceAllStringFunc(s, func(all string) string {
		m := gptMark.FindStringSubmatch(all)
		part := strings.Split(strings.TrimPrefix(m[2], "\ue202"), "\ue202")
		switch m[1] {
		case "entity":
			var l []any
			if json.Unmarshal([]byte(part[0]), &l) == nil && len(l) > 1 {
				return fmt.Sprint(l[1])
			}
		case "url":
			if len(part) > 1 && webOnly(part[1]) != "" {
				links = addNew(links, part[1])
			}
			return part[0]
		}
		return ""
	})
	s = strings.Map(func(r rune) rune {
		if r >= 0xe200 && r <= 0xe2ff {
			return -1
		}
		return r
	}, s)
	return strings.TrimRight(oldMark.ReplaceAllString(s, ""), " \n"), links
}
