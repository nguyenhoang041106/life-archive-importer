package main

import (
	"encoding/json"
	"html"
	"path"
	"regexp"
	"strings"
)

// docs follows the documents of one chat through their changes and keeps the
// last version of each.
type docs struct {
	chat *Chat
	list []Doc
}

func (d *docs) find(id string) *Doc {
	for i := range d.list {
		if d.list[i].ID == id {
			return &d.list[i]
		}
	}
	return nil
}

// put stores a whole new version.
func (d *docs) put(n Doc) string {
	n.Text = clean(n.Text)
	old := d.find(n.ID)
	if old == nil {
		n.Title = firstOf(strings.TrimSpace(n.Title), "Untitled document")
		d.list = append(d.list, n)
		return "*Document: " + inline(n.Title) + "*"
	}
	d.chat.left("older versions of documents")
	old.Text, old.Remark = n.Text, ""
	old.Title, old.Lang = firstOf(strings.TrimSpace(n.Title), old.Title), firstOf(n.Lang, old.Lang)
	return "*Document changed: " + inline(old.Title) + "*"
}

const missedChange = "At least one later change could not be applied, so this may not be the last version."

func (d *docs) replace(id, from, to string) string {
	old := d.find(id)
	if old == nil {
		return ""
	}
	from, to = clean(from), clean(to)
	if from == "" || !strings.Contains(old.Text, from) {
		old.Remark = missedChange
	} else {
		d.chat.left("older versions of documents")
		old.Text = strings.Replace(old.Text, from, to, 1)
	}
	return "*Document changed: " + inline(old.Title) + "*"
}

func (d *docs) claudeTool(name string, in obj) string {
	switch name {
	case "artifacts":
		id := firstOf(in.str("id"), "only")
		if in.str("command") == "update" {
			return d.replace(id, in.str("old_str"), in.str("new_str"))
		}
		if in.str("content") == "" {
			return ""
		}
		return d.put(Doc{ID: id, Title: in.str("title"), Lang: docLang(in.str("type"), in.str("language")), Text: in.str("content")})
	case "create_file":
		p := in.str("path")
		if p == "" || in.str("file_text") == "" {
			return ""
		}
		return d.put(Doc{ID: "file:" + p, Title: path.Base(p), Lang: byExtension(p), Text: in.str("file_text")})
	case "str_replace":
		return d.replace("file:"+in.str("path"), in.str("old_str"), in.str("new_str"))
	}
	return ""
}

// canvas reads the tool calls with which ChatGPT writes a canvas.
func (d *docs) canvas(tool, body string) string {
	var v any
	if json.Unmarshal([]byte(body), &v) != nil {
		return ""
	}
	in := asObj(v)
	switch tool {
	case "canmore.create_textdoc":
		if in.str("content") == "" {
			return ""
		}
		lang := ""
		if t := in.str("type"); t == "document" {
			lang = "markdown"
		} else if l, ok := strings.CutPrefix(t, "code/"); ok {
			lang = l
		}
		return d.put(Doc{ID: "canvas:" + in.str("name"), Title: in.str("name"), Lang: lang, Text: in.str("content")})
	case "canmore.update_textdoc":
		if len(d.list) == 0 {
			return ""
		}
		doc := &d.list[len(d.list)-1]
		for _, u := range in.list("updates") {
			u := asObj(u)
			to := clean(u.str("replacement"))
			if p := u.str("pattern"); p == ".*" {
				doc.Text, doc.Remark = to, ""
			} else if re, err := regexp.Compile("(?s)" + p); err == nil && p != "" && re.MatchString(doc.Text) {
				n := 1
				if u.yes("multiple") {
					n = -1
				}
				doc.Text = replaceN(re, doc.Text, to, n)
			} else {
				doc.Remark = missedChange
			}
		}
		d.chat.left("older versions of documents")
		return "*Document changed: " + inline(doc.Title) + "*"
	}
	return ""
}

func replaceN(re *regexp.Regexp, s, to string, n int) string {
	var b strings.Builder
	at := 0
	for _, m := range re.FindAllStringIndex(s, n) {
		b.WriteString(s[at:m[0]] + to)
		at = m[1]
	}
	return b.String() + s[at:]
}

func (d *docs) fromText(s string) string {
	if !strings.Contains(s, "<ant") {
		return s
	}
	s = oldThinking.ReplaceAllStringFunc(s, func(string) string { d.chat.left("thinking"); return "" })
	return oldDoc.ReplaceAllStringFunc(s, func(all string) string {
		m := oldDoc.FindStringSubmatch(all)
		a := map[string]string{}
		for _, p := range oldAttr.FindAllStringSubmatch(m[1], -1) {
			a[p[1]] = html.UnescapeString(p[2])
		}
		return "\n\n" + d.put(Doc{ID: firstOf(a["identifier"], "only"), Title: a["title"], Lang: docLang(a["type"], a["language"]), Text: strings.Trim(m[2], "\n")}) + "\n\n"
	})
}

func docLang(kind, language string) string {
	switch kind {
	case "text/markdown", "text/plain":
		return "markdown"
	case "text/html":
		return "html"
	case "image/svg+xml":
		return "xml"
	case "application/vnd.ant.mermaid":
		return "mermaid"
	case "application/vnd.ant.react":
		return "jsx"
	}
	return strings.ToLower(language)
}

func byExtension(p string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(p)), ".")
	switch ext {
	case "md", "txt", "":
		return "markdown"
	}
	return ext
}
