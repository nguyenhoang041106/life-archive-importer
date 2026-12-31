package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// safe rewrites the markdown of a chat so that it looks the same but cannot act
// on the vault it lands in: no links to notes, tags, tasks, comments, HTML,
// pictures from the internet or query blocks. Headings move down by shift.
//
// The rewriting works line by line. Its result is then read once more by a full
// markdown reader, and if anything is still alive the text is kept without its
// formatting instead.
func safe(s string, shift int) string {
	if !crowded(s) {
		if out := rewrite(s, shift); len(acts(out)) == 0 {
			return out
		}
	}
	lines := strings.Split(clean(s), "\n")
	for i, l := range lines {
		if l = inline(l); underline.MatchString(l) {
			l = `\` + l
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// crowded tells whether one paragraph holds so many marks for bold and italic
// that a markdown reader would take minutes to pair them.
func crowded(s string) bool {
	n, code := 0, false
	for _, l := range strings.Split(s, "\n") {
		if fenceOpen.MatchString(strings.TrimLeft(l, "> \t")) {
			code = !code
		}
		if code || strings.TrimSpace(l) == "" {
			n = 0
			continue
		}
		if n += strings.Count(l, "*") + strings.Count(l, "_"); n > 10_000 {
			return true
		}
	}
	return false
}

func rewrite(s string, shift int) string {
	w := &writer{shift: shift, lines: strings.Split(strings.Trim(clean(s), "\n"), "\n")}
	for w.i = 0; w.i < len(w.lines); w.i++ {
		w.line(w.lines[w.i])
	}
	if w.fence != "" {
		w.put(w.quote + strings.Repeat(" ", w.width) + w.fence)
	}
	return strings.Join(w.out, "\n")
}

type writer struct {
	shift  int
	lines  []string
	i      int
	out    []string
	fence  string // the marks that close the open code block, or ""
	quote  string // what stands before each line of a code block in a quote
	depth  int
	width  int    // how far a code block in a list is indented
	maths  string // the marks that close an open block of maths
	inList bool
	blank  bool // the line before was empty, or indented code
}

func (w *writer) put(s string) { w.out = append(w.out, s) }

var (
	containers = regexp.MustCompile(`^(?:[ \t]*(?:>|(?:[-*+]|\d{1,9}[.)])(?:[ \t]+|$)))*[ \t]*`)
	fenceOpen  = regexp.MustCompile("^(`{3,}|~{3,})(.*)$")
	heading    = regexp.MustCompile(`^(#{1,6})([ \t]|$)`)
	underline  = regexp.MustCompile(`^[ \t>]*(=+|-+)[ \t]*$`)
	task       = regexp.MustCompile(`^\[.\]([ \t]|$)`)
	listMark   = regexp.MustCompile(`(?:[-*+]|\d{1,9}[.)])[ \t]+$`)
	anyList    = regexp.MustCompile(`(?:^|[ \t>])(?:[-*+]|\d{1,9}[.)])(?:[ \t]|$)`)
	webAddress = regexp.MustCompile(`^https?://[^\s<>"'()\[\]{}|\x60\\*]+`)
	autolink   = regexp.MustCompile(`^<https?://[^\s<>]+>`)
	goodTarget = regexp.MustCompile(`^[ \t]*<?(?:https?://|mailto:)`)
	blockName  = regexp.MustCompile(`^\^[\pL\d-]+[ \t]*$`)
	tagged     = regexp.MustCompile(`^#[\pL\pN\pM\pS_/-]*[^\s\d#!"$%&'()*+,.:;<=>?@^\x60{|}~\[\]\\]`)
)

func (w *writer) line(l string) {
	if w.fence != "" {
		if w.inFence(l) {
			return
		}
		w.fence = ""
	}
	if w.maths != "" {
		w.inMaths(l)
		return
	}
	if strings.TrimSpace(l) == "" {
		w.put("")
		w.blank = true
		return
	}
	if w.blank && !w.inList && (strings.HasPrefix(l, "    ") || strings.HasPrefix(l, "\t")) && !fenceOpen.MatchString(strings.TrimSpace(l)) {
		w.put(l)
		return
	}
	w.blank = false
	if m := underline.FindStringSubmatchIndex(l); m != nil {
		switch marks := l[m[2]:m[3]]; {
		case marks[0] == '-' && len(marks) >= 3:
			w.put(l[:m[2]] + "***")
		default:
			w.put(l[:m[2]] + `\` + marks)
		}
		return
	}
	before := containers.FindString(l)
	rest := l[len(before):]
	if anyList.MatchString(before) {
		w.inList = true
	} else if before == "" {
		w.inList = false
	}
	if m := fenceOpen.FindStringSubmatch(rest); m != nil && !(m[1][0] == '`' && strings.Contains(m[2], "`")) {
		w.openFence(before, m[1], m[2])
		return
	}
	if m := heading.FindStringSubmatch(rest); m != nil {
		w.put(before + strings.Repeat("#", min(6, len(m[1])+w.shift)) + m[2] + w.text(rest[len(m[0]):], false))
		return
	}
	if listMark.MatchString(before) && task.MatchString(rest) {
		w.put(before + `\` + rest[:3] + w.text(rest[3:], false))
		return
	}
	w.put(before + w.text(rest, false))
}

func (w *writer) openFence(before, marks, info string) {
	w.depth = strings.Count(before, ">")
	w.quote, w.width = "", 0
	tail := before
	if w.depth > 0 {
		at := strings.LastIndex(before, ">") + 1
		if strings.HasPrefix(before[at:], " ") {
			at++
		}
		w.quote, tail = before[:at], before[at:]
	}
	tail = strings.ReplaceAll(tail, "\t", "    ")
	if !w.inList && strings.TrimSpace(tail) == "" {
		tail = ""
	}
	w.width = len(tail)
	lang := ""
	if f := strings.Fields(info); len(f) > 0 {
		lang = known(f[0])
	}
	w.fence = marks
	if !anyList.MatchString(before) {
		w.put(w.quote + tail + marks + lang)
	} else {
		w.put(strings.ReplaceAll(before, "\t", "    ") + marks + lang)
	}
	if strings.ContainsAny(w.quote, "-*+.)") { // a list around the quote
		w.quote = strings.Map(func(r rune) rune {
			if r == '>' || r == ' ' {
				return r
			}
			return ' '
		}, w.quote)
	}
}

func (w *writer) inFence(l string) bool {
	body := l
	for d := 0; d < w.depth; d++ {
		t := strings.TrimLeft(body, " \t")
		if !strings.HasPrefix(t, ">") {
			return false
		}
		body = strings.TrimPrefix(t[1:], " ")
	}
	if strings.TrimSpace(body) == "" {
		w.put(strings.TrimRight(w.quote, " "))
		return true
	}
	if w.width > 0 {
		body = strings.ReplaceAll(body[:len(body)-len(strings.TrimLeft(body, " \t"))], "\t", "    ") + strings.TrimLeft(body, " \t")
		if have := len(body) - len(strings.TrimLeft(body, " ")); have < w.width {
			body = strings.Repeat(" ", w.width-have) + body
		}
	}
	if t := strings.TrimSpace(body); len(t) >= len(w.fence) && strings.Trim(t, w.fence[:1]) == "" {
		w.put(w.quote + strings.Repeat(" ", w.width) + t)
		w.fence = ""
		w.blank = false
		return true
	}
	w.put(w.quote + body)
	return true
}

// mathsAhead tells whether a block of maths that opens on this line is closed
// further down, with nothing in between that maths cannot hold.
func (w *writer) mathsAhead(end string) bool {
	for i := w.i + 1; i < len(w.lines) && i < w.i+80; i++ {
		l := w.lines[i]
		if before, _, ok := strings.Cut(l, end); ok {
			return !strings.ContainsAny(before, "`$")
		}
		if strings.ContainsAny(l, "`$") || strings.Contains(l, "](") {
			return false
		}
	}
	return false
}

func (w *writer) inMaths(l string) {
	before, after, closed := strings.Cut(l, w.maths)
	if m := underline.FindStringSubmatchIndex(before); m != nil {
		before = before[:m[2]] + "{" + before[m[2]:m[3]] + "}"
	}
	before = mathsSafe(before)
	if !closed {
		if strings.TrimSpace(before) != "" {
			w.put(before)
		}
		return
	}
	w.maths = ""
	w.put(before + "$$" + w.text(after, false))
}

var mathsLess = regexp.MustCompile(`<([\pL/!?])`)
var mathsHash = regexp.MustCompile(`(^|[^\\])#`)

// mathsSafe keeps a formula the same for a maths reader while leaving nothing in
// it that means something elsewhere.
func mathsSafe(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "[[", "[ ["), "]]", "] ]")
	s = strings.ReplaceAll(s, "%%", "% %")
	s = strings.ReplaceAll(s, "![", "! [")
	s = mathsHash.ReplaceAllString(s, `$1\#`)
	return mathsLess.ReplaceAllString(s, "< $1")
}

func mathsLike(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsAny(s, "`$") && !strings.Contains(s, "](") && !strings.HasSuffix(s, `\`)
}

// text makes the inside of one line safe. part is set when s does not reach to
// the end of its line.
func (w *writer) text(s string, part bool) string {
	var b strings.Builder
	prev := ' '
	for i := 0; i < len(s); {
		rest := s[i:]
		r, n := utf8.DecodeRuneInString(rest)
		take := func(out string, n int) {
			b.WriteString(out)
			prev, _ = utf8.DecodeLastRuneInString(s[:i+n])
			i += n
		}
		switch {
		case r == '\\':
			if in, ok := between(rest, `\(`, `\)`); ok && mathsLike(in) {
				out := "$" + mathsSafe(strings.TrimSpace(in)) + "$"
				end := len(in) + 4
				if end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
					out += " "
				}
				take(out, end)
			} else if in, ok := between(rest, `\[`, `\]`); ok && mathsLike(in) {
				take("$$"+mathsSafe(in)+"$$", len(in)+4)
			} else if strings.HasPrefix(rest, `\[`) && !part && w.mathsAhead(`\]`) && !strings.ContainsAny(rest[2:], "`$") {
				w.maths = `\]`
				b.WriteString("$$" + mathsSafe(rest[2:]))
				return b.String()
			} else if len(rest) == 1 {
				if part {
					take(`\\`, 1)
				} else {
					take(`\`, 1)
				}
			} else if c := rest[1]; c < 0x80 && (unicode.IsPunct(rune(c)) || unicode.IsSymbol(rune(c))) {
				take(rest[:2], 2)
			} else {
				take(`\`, 1)
			}
		case r == '`':
			n := len(rest) - len(strings.TrimLeft(rest, "`"))
			in, ok := between(rest, rest[:n], rest[:n])
			for ok && strings.HasPrefix(rest[2*n+len(in):], "`") || ok && strings.HasSuffix(in, "`") {
				// A longer run does not close it, so look further on.
				at := n + len(in) + n
				at += len(rest[at:]) - len(strings.TrimLeft(rest[at:], "`"))
				next := strings.Index(rest[at:], rest[:n])
				if ok = next >= 0; ok {
					in = rest[n : at+next]
				}
			}
			code, whole := strings.TrimSpace(in), 2*n+len(in)
			switch {
			case !ok || code == "":
				take(strings.Repeat("\\`", n), n)
			case strings.HasPrefix(code, "=") || strings.HasPrefix(code, "$="):
				take(w.text(code, true), whole)
			default:
				if strings.HasPrefix(strings.TrimSpace(s), "|") {
					in = strings.ReplaceAll(strings.ReplaceAll(in, `\|`, "|"), "|", `\|`)
				}
				take(rest[:n]+in+rest[:n], whole)
			}
		case strings.HasPrefix(rest, "$$"):
			if in, ok := between(rest, "$$", "$$"); ok && mathsLike(in) {
				take("$$"+mathsSafe(in)+"$$", len(in)+4)
			} else if !part && w.mathsAhead("$$") && !strings.ContainsAny(rest[2:], "`$") {
				w.maths = "$$"
				b.WriteString("$$" + mathsSafe(rest[2:]))
				return b.String()
			} else {
				take(`\$\$`, 2)
			}
		case r == '$':
			in, ok := between(rest, "$", "$")
			end := len(in) + 2
			if ok && mathsLike(in) && in == strings.TrimSpace(in) && !(end < len(rest) && rest[end] >= '0' && rest[end] <= '9') {
				take("$"+mathsSafe(in)+"$", end)
			} else {
				take("$", 1)
			}
		case strings.HasPrefix(rest, "[["):
			n := len(rest) - len(strings.TrimLeft(rest, "["))
			take(strings.Repeat(`\[`, n), n)
		case strings.HasPrefix(rest, "]]"):
			take(`\]\]`, 2)
		case strings.HasPrefix(rest, "%%"):
			n := len(rest) - len(strings.TrimLeft(rest, "%"))
			take(strings.Repeat(`\%`, n), n)
		case r == '!' && strings.HasPrefix(rest, "![["):
			take("!", 1)
		case r == '!' && strings.HasPrefix(rest, "!["):
			out := "["
			if prev == '!' || prev == '[' {
				out = " ["
			}
			if strings.HasPrefix(rest, "![]") {
				out += "picture"
			}
			take(out, 2)
		case strings.HasPrefix(rest, "](") && !goodTarget.MatchString(rest[2:]),
			strings.HasPrefix(rest, "]:") && !goodTarget.MatchString(rest[2:]):
			take(`\]`, 1)
		case strings.HasPrefix(rest, "<%"):
			take(`<\%`, 2)
		case r == '^' && (prev == ' ' || prev == '\t') && blockName.MatchString(rest):
			take(`\^`, 1)
		case r == '<':
			if m := autolink.FindString(rest); m != "" {
				take(m, len(m))
			} else if len(rest) > 1 && (unicode.IsLetter(rune(rest[1])) || strings.ContainsRune("/!?", rune(rest[1]))) {
				take(`\<`, 1)
			} else {
				take("<", 1)
			}
		case r == '#' && !unicode.IsLetter(prev) && !unicode.IsDigit(prev) && prev != '&' && tagged.MatchString(rest):
			take(`\#`, 1)
		case strings.HasPrefix(rest, "::") && (len(rest) == 2 || rest[2] == ' '):
			take(`:\:`, 2)
		case r == 'h' && !unicode.IsLetter(prev) && webAddress.MatchString(rest):
			m := webAddress.FindString(rest)
			if at := strings.Index(m, "%%"); at > 0 {
				m = m[:at]
			}
			take(m, len(m))
		default:
			take(rest[:n], n)
		}
	}
	return b.String()
}

func between(s, open, end string) (string, bool) {
	if !strings.HasPrefix(s, open) {
		return "", false
	}
	in, _, ok := strings.Cut(s[len(open):], end)
	return in, ok
}

// inline makes one line of plain text out of anything, for titles and lists.
func inline(s string) string {
	var b strings.Builder
	before := ' '
	for _, r := range strings.Join(strings.Fields(clean(s)), " ") {
		if strings.ContainsRune("\\`*_[]#|$%~=<^", r) || r == ':' && before == ':' {
			b.WriteByte('\\')
		}
		before = r
		b.WriteRune(r)
	}
	return b.String()
}

// languages are the code blocks that Obsidian and its plugins only colour. Any
// other name may start a query or a button, so it is left out.
var languages = map[string]bool{}

func init() {
	for _, l := range strings.Fields(`text plaintext txt plain c h cpp c++ cc hpp arduino ino cs csharp c# java kotlin swift go golang rust rs zig
		python py python3 micropython ruby rb php perl lua r julia matlab octave dart scala haskell elixir clojure erlang fortran pascal ada lisp
		js javascript jsx ts typescript tsx mjs json json5 jsonc yaml yml toml ini cfg conf env xml html svg css scss less vue svelte
		bash sh shell zsh fish console powershell ps1 bat batch cmd dos makefile make cmake dockerfile docker nginx apache
		sql mysql postgresql sqlite graphql csv tsv diff patch log http regex latex tex bibtex markdown md mdx
		verilog vhdl systemverilog asm nasm armasm avr st iecst scl ld stl gcode glsl hlsl cuda gdscript vba vb vbnet excel
		mermaid`) {
		languages[l] = true
	}
}

func known(lang string) string {
	if lang = strings.ToLower(strings.Trim(lang, "{}.")); languages[lang] {
		return lang
	}
	return ""
}

// fenced puts text into a code block that nothing inside it can close.
func fenced(s, lang string) string {
	marks := "```"
	for strings.Contains(s, marks) {
		marks += "`"
	}
	return marks + known(lang) + "\n" + strings.Trim(s, "\n") + "\n" + marks
}

var (
	actsLink = regexp.MustCompile(`(^|[^\\])\[\[`)
	actsTag  = regexp.MustCompile(`(^|\s)#[^\s#\d]`)
	actsNote = regexp.MustCompile(`(^|[^\\])%%`)
)

// acts lists what Obsidian would still do something with. It reads the text with
// a full markdown reader and shares no code with the rewriting above.
func acts(src string) (found []string) {
	b := []byte(src)
	check := func(raw string) {
		for _, re := range []*regexp.Regexp{actsLink, actsTag, actsNote} {
			if m := re.FindString(raw); m != "" {
				found = append(found, "text "+m)
			}
		}
	}
	ast.Walk(goldmark.DefaultParser().Parse(text.NewReader(b)), func(n ast.Node, in bool) (ast.WalkStatus, error) {
		if !in {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.FencedCodeBlock:
			if l := string(n.Language(b)); l != "" && !languages[l] {
				found = append(found, "language "+l)
			}
		case *ast.RawHTML, *ast.HTMLBlock, *ast.Image:
			found = append(found, n.Kind().String())
		case *ast.Heading:
			if n.Level < 4 {
				found = append(found, "heading")
			}
		case *ast.Link:
			if !goodTarget.Match(n.Destination) {
				found = append(found, "link "+string(n.Destination))
			}
		}
		if n.Type() != ast.TypeBlock || n.Lines() == nil || n.FirstChild() == nil {
			return ast.WalkContinue, nil
		}
		// The source of a paragraph or heading, with its code taken out.
		at := 0
		var raw strings.Builder
		if n.Lines().Len() > 0 {
			at = n.Lines().At(0).Start
		}
		var code func(ast.Node)
		var spans [][2]int
		code = func(p ast.Node) {
			for c := p.FirstChild(); c != nil; c = c.NextSibling() {
				if cs, ok := c.(*ast.CodeSpan); ok && cs.FirstChild() != nil {
					a, z := cs.FirstChild().(*ast.Text).Segment.Start, cs.LastChild().(*ast.Text).Segment.Stop
					spans = append(spans, [2]int{a, z})
					if q := strings.TrimSpace(string(b[a:z])); strings.HasPrefix(q, "=") || strings.HasPrefix(q, "$=") {
						found = append(found, "query "+q)
					}
				} else if c.Type() == ast.TypeInline {
					code(c)
				}
			}
		}
		code(n)
		for _, sp := range spans {
			if sp[0] >= at {
				raw.Write(b[at:sp[0]])
				at = sp[1]
			}
		}
		if n.Lines().Len() > 0 {
			if end := n.Lines().At(n.Lines().Len() - 1).Stop; end > at {
				raw.Write(b[at:end])
			}
			check(raw.String())
		}
		return ast.WalkContinue, nil
	})
	return
}
