package main

import (
	"math/rand"
	"strings"
	"testing"
)

func TestSafeMarkdown(t *testing.T) {
	for _, c := range [][3]string{
		{"links", "see [[Home]] and ![[x.png]]", `see \[\[Home\]\] and !\[\[x.png\]\]`},
		{"tags", "a #plan, C# #1 and\n#tag", `a \#plan, C# #1 and` + "\n" + `\#tag`},
		{"headings", "# One\n### Three", "#### One\n###### Three"},
		{"html", "a <b>x</b> <https://a.org> 1 < 2 <!-- c", `a \<b>x\</b> <https://a.org> 1 < 2 \<!-- c`},
		{"pictures", "![cat](https://a.org/c.png) ![](https://a.org/d.png)", `[cat](https://a.org/c.png) [picture](https://a.org/d.png)`},
		{"badge", "[![b](https://a.org/b.svg)](https://a.org)", "[ [b](https://a.org/b.svg)](https://a.org)"},
		{"other links", "[f](sandbox:/mnt/x.csv) [n](Note.md) [w](https://a.org)", `[f\](sandbox:/mnt/x.csv) [n\](Note.md) [w](https://a.org)`},
		{"comments", "100%% sure", `100\%\% sure`},
		{"fields", "due:: today std::cout", `due:\: today std::cout`},
		{"block names", "a ^b-1\nx^2 ^_^ a ^b c", `a \^b-1` + "\nx^2 ^_^ a ^b c"},
		{"Templater", "<% tp.x %> <%* y %>\n`<% z %>`", `<\% tp.x %> <\%* y %>` + "\n`<% z %>`"},
		{"tasks", "- [ ] a\n1. [x] b", "- \\[ ] a\n1. \\[x] b"},
		{"rules", "text\n---\nmore\n===", "text\n***\nmore\n\\==="},
		{"code", "```python\nx = [[1]] #a\n```\n`[[a]] #b`", "```python\nx = [[1]] #a\n```\n`[[a]] #b`"},
		{"query blocks", "```dataview\nLIST\n```\n~~~ dataviewjs x\n1\n~~~", "```\nLIST\n```\n~~~\n1\n~~~"},
		{"query code", "`= this.x` `$= dv` `=SUM(A1:A2)` `a=1`", `= this.x $= dv =SUM(A1:A2) ` + "`a=1`"},
		{"open fence", "```\n#a", "```\n#a\n```"},
		{"open code", "a ` b #c", "a \\` b \\#c"},
		{"longer fence", "````\n```\n#a\n````\n#b", "````\n```\n#a\n````\n\\#b"},
		{"fence in a list", "1. x\n   ```c\n#include <a>\n   ```\n#b", "1. x\n   ```c\n   #include <a>\n   ```\n\\#b"},
		{"fence in a quote", "> ```\n> #a\n#b", "> ```\n> #a\n\\#b"},
		{"inline maths", `so \( a_[[1]] \) and $x<y$ cost $5 and $6 #t`, `so $a_[ [1] ]$ and $x< y$ cost $5 and $6 \#t`},
		{"display maths", "\\[\nx #a\n\\]\n\\[ y \\]", "$$\nx \\#a\n$$\n$$ y $$"},
		{"open maths", "\\[ never\n#a", "\\[ never\n\\#a"},
		{"indented code", "x\n\n    #a [[b]]\n\n#c", "x\n\n    #a [[b]]\n\n\\#c"},
	} {
		if got := safe(c[1], 3); got != c[2] {
			t.Errorf("%s:\n got %q\nwant %q", c[0], got, c[2])
		}
	}
}

func TestInline(t *testing.T) {
	want(t, inline("due:: a::b <% c %> d ^e"), `due:\: a:\:b \<\% c \%> d \^e`)
	want(t, inline(" a [[b]] #c *d*\n`e` <f> 5_g|h "), `a \[\[b\]\] \#c \*d\* `+"\\`e\\`"+` \<f> 5\_g\|h`)
}

func TestFencedNeverEndsEarly(t *testing.T) {
	want(t, fenced("a\n````\nb", "Python"), "`````python\na\n````\nb\n`````")
	want(t, fenced("x", "dataviewjs"), "```\nx\n```")
}

func TestNoTextFromAChatActsOnTheVault(t *testing.T) {
	want(t, len(acts("a [[b]] #c <b>x</b>\n\n# h\n\n```dataview\n```\n`= x` ![i](j)")) >= 6, true)
	pieces := []string{"[[a]]", "![[b]]", "#tag", "# head", "%%", "<b>", "</div>", "<!--", "-->", "`", "``", "```", "````", "~~~", "```js", "```dataview",
		"\n", "\n", "\n", "\n\n", " ", " ", "    ", "  ", "\t", "> ", "- ", "1. ", "* ", "word", "Việt", "$", "$$", `\(`, `\)`, `\[`, `\]`, `\`, "[x](y.md)", "![p](http://a.org/x)",
		"[ ] ", "[", "]", "(", ")", "=", "= q", "$= q", "---", "===", ":: ", "|", "*", "_", "<https://a.org>", "[r]: file:///x", "[r]", "\n```\n", "\n   ```\n", "\n> ```\n"}
	r := rand.New(rand.NewSource(1))
	bad := 0
	plainly := 0
	for i := 0; i < 100000 && bad < 6; i++ {
		var s strings.Builder
		for n := r.Intn(12) + 1; n > 0; n-- {
			s.WriteString(pieces[r.Intn(len(pieces))])
		}
		if len(acts(rewrite(s.String(), 3))) > 0 {
			plainly++
		}
		if f := acts(safe(s.String(), 3)); len(f) > 0 {
			bad++
			t.Errorf("%q\n became %q\n still acts: %q", s.String(), safe(s.String(), 3), f)
		}
	}
	// Losing the formatting is the last resort, not the usual way.
	if plainly > 100 {
		t.Errorf("%d of 100000 lost their formatting", plainly)
	}
}
