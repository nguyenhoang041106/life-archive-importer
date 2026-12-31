package main

import (
	_ "embed"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const removed = "[removed]"

// Only shapes that are almost never anything else, so that ordinary text stays
// as it was written. A shape is looked for only where one of its hints stands,
// which is much faster.
var secrets = []struct {
	hints []string
	shape *regexp.Regexp
}{
	{[]string{"PRIVATE KEY"}, regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)},
	{[]string{"sk-"}, regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{24,}`)},
	{[]string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-"}, regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{30,}|\bgithub_pat_[A-Za-z0-9_]{30,}|\bglpat-[A-Za-z0-9_-]{20,}`)},
	{[]string{"AKIA", "ASIA"}, regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{[]string{"AIza"}, regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{35}`)},
	{[]string{"hf_", "xox", "k_live_"}, regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}|\bxox[abprs]-[A-Za-z0-9-]{10,}|\b[rs]k_live_[A-Za-z0-9]{16,}`)},
	{[]string{":AA"}, regexp.MustCompile(`\b\d{8,10}:AA[A-Za-z0-9_-]{32,}`)},
	{[]string{".eyJ"}, regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)},
}

func hasAny(s string, parts []string) bool {
	for _, p := range parts {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// manyDigits tells whether 13 digits stand in a row, single gaps aside.
func manyDigits(s string) bool {
	n, gap := 0, false
	for i := range len(s) {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			n, gap = n+1, false
			if n == 13 {
				return true
			}
		case (c == ' ' || c == '-') && !gap:
			gap = true
		default:
			n, gap = 0, false
		}
	}
	return false
}

var labels = []string{"pass", "mật khẩu", "mat khau", "key", "token"}

// A password written after its label. It must hold a digit or a sign, which a
// word in a sentence or a type in a program does not.
var labelled = regexp.MustCompile(`(?i)((?:password|passwd|passphrase|mật khẩu|mat khau|api[ _-]?key|secret[ _-]?key|access[ _-]?token)["']?[ \t]*(?:is|là|la|[:=])[ \t]*["']?)([^\s"',;<>]{5,})`)

var cards = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)

func noSecrets(s string) (string, int) {
	n := 0
	for _, x := range secrets {
		if hasAny(s, x.hints) {
			s = x.shape.ReplaceAllStringFunc(s, func(string) string { n++; return removed })
		}
	}
	if hasAny(strings.ToLower(s), labels) {
		s = labelled.ReplaceAllStringFunc(s, func(all string) string {
			m := labelled.FindStringSubmatch(all)
			if m[2] == removed || !strings.ContainsAny(m[2], "0123456789") || strings.ContainsAny(m[2], "(){}$[") || strings.Contains(m[2], "://") {
				return all
			}
			n++
			return m[1] + removed
		})
	}
	if manyDigits(s) {
		s = cards.ReplaceAllStringFunc(s, func(all string) string {
			if !cardNumber(all) {
				return all
			}
			n++
			return removed
		})
	}
	return s, n
}

// cardNumber checks the check digit, and the first digit that cards in use have.
func cardNumber(s string) bool {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(s) < 15 || len(s) > 16 || !strings.Contains("3456", s[:1]) && s[:4] != "9704" {
		return false
	}
	sum := 0
	for i := range len(s) {
		d := int(s[len(s)-1-i] - '0')
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// withoutSecrets returns a copy of the chat with secrets replaced, and how many
// there were.
func (c *Chat) withoutSecrets() (*Chat, int) {
	d, total := *c, 0
	hide := func(s string) string {
		s, n := noSecrets(s)
		total += n
		return s
	}
	d.Title = hide(c.Title)
	d.Messages = append([]Message(nil), c.Messages...)
	for i := range d.Messages {
		m := &d.Messages[i]
		m.Text = hide(m.Text)
		m.Files = append([]string(nil), m.Files...)
		for j := range m.Files {
			m.Files[j] = hide(m.Files[j])
		}
		m.Small = append([]string(nil), m.Small...)
		for j := range m.Small {
			m.Small[j] = hide(m.Small[j])
		}
		m.Extra = append([]Pasted(nil), m.Extra...)
		for j := range m.Extra {
			m.Extra[j].Name, m.Extra[j].Text = hide(m.Extra[j].Name), hide(m.Extra[j].Text)
		}
		m.Links = append([]string(nil), m.Links...)
		for j := range m.Links {
			m.Links[j] = hide(m.Links[j])
		}
	}
	d.Docs = append([]Doc(nil), c.Docs...)
	for i := range d.Docs {
		d.Docs[i].Text, d.Docs[i].Title = hide(d.Docs[i].Text), hide(d.Docs[i].Title)
	}
	return &d, total
}

//go:embed settings/topics.txt
var defaultTopics string

type topic struct {
	Name  string
	words []string // each with spaces around it, ready to be looked up
}

func readTopics(s string) []topic {
	var out []topic
	at := map[string]int{}
	for _, line := range strings.Split(clean(s), "\n") {
		name, words, ok := strings.Cut(line, ":")
		name = strings.Join(strings.Fields(name), " ")
		if !ok || name == "" || strings.HasPrefix(name, "#") {
			continue
		}
		var list []string
		for _, w := range strings.Split(words, ",") {
			if w = tokens(w); strings.TrimSpace(w) != "" {
				list = append(list, w)
			}
		}
		if len(list) == 0 {
			continue
		}
		if i, seen := at[sameName(name)]; seen {
			out[i].words = append(out[i].words, list...)
			continue
		}
		at[sameName(name)] = len(out)
		out = append(out, topic{name, list})
	}
	return out
}

// tokens writes text as lower-case words with one space around each.
func tokens(s string) string {
	return " " + strings.Join(strings.FieldsFunc(fold(s), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || r == '+' || r == '#')
	}), " ") + " "
}

func hits(text, word string) int {
	n := strings.Count(text, word)
	if !strings.HasSuffix(word, "s ") {
		n += strings.Count(text, strings.TrimSuffix(word, " ")+"s ")
	}
	return n
}

// topicsOf names at most three topics by the rules, the clearest first, and
// before them the project the chat was in.
func topicsOf(c *Chat, rules []topic) []string {
	title := tokens(c.Title)
	var said strings.Builder
	for _, m := range c.Messages {
		if m.Who == "You" && said.Len() < 20000 {
			said.WriteString(cut(m.Text, 4000) + "\n")
		}
	}
	text := tokens(said.String())
	type score struct {
		name string
		n    int
	}
	var all []score
	best := 0
	for _, t := range rules {
		n := 0
		for _, w := range t.words {
			// Two different words say more than one word twice.
			if h := 6*min(1, hits(title, w)) + min(4, hits(text, w)); h > 0 {
				n += h + 1
			}
		}
		if n >= 3 {
			all = append(all, score{t.Name, n})
			best = max(best, n)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].n > all[j].n })
	var out []string
	if c.Project != "" {
		out = append(out, c.Project)
	}
	picked := 0
	for _, s := range all {
		if picked == 3 || s.n*3 < best {
			break
		}
		picked++
		if c.Project == "" || sameName(s.name) != sameName(c.Project) {
			out = append(out, s.name)
		}
	}
	return out
}
