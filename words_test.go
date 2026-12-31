package main

import (
	"strings"
	"testing"
)

func TestSecretsAreTakenOut(t *testing.T) {
	// Put together here so that no line looks like a real key.
	key := "sk-ant-" + strings.Repeat("aB3", 12)
	for in, out := range map[string]string{
		"use " + key + " now":                                                "use [removed] now",
		"ghp_" + strings.Repeat("a1", 18):                                    "[removed]",
		"AKIA" + "ABCDEFGHIJKLMNOP":                                          "[removed]",
		"AIza" + strings.Repeat("x", 35):                                     "[removed]",
		"Password: hunter2!\nnext":                                           "Password: [removed]\nnext",
		"mật khẩu là abc123, nhé":                                            "mật khẩu là [removed], nhé",
		"card 4111 1111 1111 1111 ok":                                        "card [removed] ok",
		"number 4111 1111 1111 1112 ok":                                      "number 4111 1111 1111 1112 ok",
		"-----BEGIN RSA PRIVATE KEY-----\nab\n-----END RSA PRIVATE KEY-----": "[removed]",
		"password: string;":                                                  "password: string;",
		"reset your password: click here":                                    "reset your password: click here",
		"eyJ" + "hbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U": "[removed]",
		"a normal sentence with 1767000000123456":                                                           "a normal sentence with 1767000000123456",
	} {
		got, n := noSecrets(in)
		want(t, got, out)
		want(t, n, map[bool]int{true: 0, false: 1}[in == out])
	}
}

func TestNoSecretsCoversAWholeChatAndLeavesTheOriginal(t *testing.T) {
	s := "password: hunter2x"
	c := &Chat{Title: s, Messages: []Message{{Text: s, Extra: []Pasted{{s, s}}, Files: []string{s}, Links: []string{s}}}, Docs: []Doc{{Text: s, Title: s}}}
	d, n := c.withoutSecrets()
	want(t, n, 8)
	want(t, strings.Contains(d.Title+d.Messages[0].Text+d.Messages[0].Extra[0].Text+d.Messages[0].Extra[0].Name+d.Messages[0].Links[0]+d.Messages[0].Files[0]+d.Docs[0].Text+d.Docs[0].Title, "hunter"), false)
	want(t, c.Messages[0].Text+c.Messages[0].Extra[0].Text+c.Messages[0].Links[0]+c.Docs[0].Text+c.Messages[0].Files[0], s+s+s+s+s)
}

func TestTopics(t *testing.T) {
	rules := readTopics("# comment\nMusic: guitar, barre chord, hợp âm\r\n\nbroken line\nExams: exam, thi\nMusic: song\nEmpty:\n")
	want(t, len(rules), 2)
	for _, c := range []struct {
		title, you string
		out        []string
	}{
		{"Guitar plan", "", []string{"Music"}},
		{"x", "two guitars, one song", []string{"Music"}},
		{"x", "one guitar", nil},
		{"Barre chords", "", []string{"Music"}},
		{"Hợp âm khó", "", []string{"Music"}},
		{"thì là", "thì thì", nil},
		{"Exam songs", "", []string{"Music", "Exams"}},
		{"Example", "", nil},
	} {
		got := topicsOf(&Chat{Title: c.title, Messages: []Message{{Who: "You", Text: c.you}}}, rules)
		if strings.Join(got, ",") != strings.Join(c.out, ",") {
			t.Errorf("%s / %s: %v", c.title, c.you, got)
		}
	}
}

func TestProjectIsATopicAndThreeAreEnough(t *testing.T) {
	rules := readTopics("A: aa\nB: bb\nC: cc\nD: dd")
	want(t, topicsOf(&Chat{Title: "aa bb cc dd", Project: "Robot"}, rules), []string{"Robot", "A", "B", "C"})
	want(t, topicsOf(&Chat{Title: "aa", Project: "a"}, rules), []string{"a"})
}

func TestTheTopicsThatComeWithTheProgram(t *testing.T) {
	rules := readTopics(defaultTopics)
	if len(rules) < 12 {
		t.Fatal(len(rules))
	}
	for title, topic := range map[string]string{
		"Tune a PID controller for the motor": "Automation", "Giải bài tập đạo hàm": "Maths", "Fix a Python script": "Programming",
		"IELTS writing task 2": "English", "Obsidian vault structure": "Notes", "Cách đánh hợp âm guitar": "Music", "Soldering an ESP32 board": "Electronics",
	} {
		got := topicsOf(&Chat{Title: title}, rules)
		if len(got) == 0 || got[0] != topic {
			t.Errorf("%s: %v", title, got)
		}
	}
}
