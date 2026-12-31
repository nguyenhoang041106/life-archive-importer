package main

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// clean brings text to one form: composed letters, plain line ends, and none of
// the invisible characters that reorder or hide text.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r == '\r' || r == '\u2028' || r == '\u2029':
			return '\n'
		case unicode.IsControl(r), r == '\ufeff', r == '\u200b', r == '\u2060',
			r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069':
			return -1
		}
		return r
	}, s)
	return norm.NFC.String(s)
}

// fold gives lower-case text for searching. plain also takes the accents off, so
// that "dien" finds "điện".
func fold(s string) string { return strings.ToLower(norm.NFC.String(s)) }

func plain(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == 'đ':
			return 'd'
		case unicode.Is(unicode.Mn, r):
			return -1
		}
		return r
	}, norm.NFD.String(fold(s)))
	return s
}

// cut shortens s to at most n characters, at a word end where there is one.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	end := n
	for i := n; i > n*2/3; i-- {
		if unicode.IsSpace(r[i]) {
			end = i
			break
		}
	}
	return strings.TrimRightFunc(string(r[:end]), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(",;:-", r)
	}) + "…"
}

var marks = regexp.MustCompile("^[\\s#>*+`~|=-]+")

// firstWords is the first line that says something, for lists and for chats
// without a title.
func firstWords(s string, n int) string {
	for _, line := range strings.Split(clean(s), "\n") {
		line = strings.Join(strings.Fields(marks.ReplaceAllString(line, "")), " ")
		line = strings.ReplaceAll(line, "**", "")
		if strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			return cut(line, n)
		}
	}
	return ""
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|com[0-9¹²³]|lpt[0-9¹²³])( *\..*)?$`)

var maths = regexp.MustCompile("[`]|\\$([^0-9]|$)")

// fileName turns a title into a name that Windows, Obsidian links and Git all
// accept.
func fileName(title string) string {
	s := strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`\/:*?"<>|#^[]%`, r):
			return ' '
		case !unicode.IsPrint(r) && !unicode.IsSpace(r) && r != '\u200d':
			return -1
		case r >= 0xe000 && r <= 0xf8ff:
			return -1
		}
		return r
	}, clean(title))
	s = maths.ReplaceAllString(s, "$1") // code and maths marks would break a link
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSuffix(cut(s, 60), "…")
	}
	s = strings.Trim(s, " .")
	if s == "" {
		return "Untitled"
	}
	if reserved.MatchString(s) { // Windows looks only at what stands before the first dot
		return strings.Join(strings.Fields(strings.Replace(s, ".", " ", 1)), " ") + " note"
	}
	return s
}

// sameName is the form in which two file names are the same on Windows.
func sameName(s string) string { return strings.ToLower(strings.ToUpper(norm.NFC.String(s))) }
