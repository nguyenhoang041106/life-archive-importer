package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Message is one visible turn of a chat. Text is markdown as the service wrote
// it, not yet safe to put into a vault.
type Message struct {
	Who   string
	At    time.Time // zero when the export gives no time
	Text  string
	Files []string // names of attached files and pictures
	Extra []Pasted // text the export holds for an attached file
	Links []string // sources given beside the text
	Small []string // short remarks, such as reactions
	Pics  []*Photo // the pictures among Files, in the same places; nil where not found

	// Only while Facebook exports are read.
	ms        int64
	uris      []string
	reactions [][2]string
	strange   []string
}

type Pasted struct{ Name, Text string }

// Doc is a document written during a chat, such as a Claude artifact or a
// ChatGPT canvas, in its last version.
type Doc struct{ ID, Title, Lang, Text, Remark string }

type Chat struct {
	Service  string // Claude, ChatGPT, Messenger, Facebook posts or Photos
	ID       string
	Title    string
	Started  time.Time
	Last     time.Time
	Messages []Message
	Docs     []Doc
	Project  string
	File     string         // the export file it came from
	Left     map[string]int // parts that are left out on purpose, by kind
	Unknown  map[string]int // parts of a kind this program does not know
	Other    int            // visible messages on branches that were edited away
	Twin     string         // the key of an earlier chat with exactly the same words

	// Of private chats only.
	IDs    []string // every number the exports have for a conversation
	People []string // the others in it
	Group  bool
	Ask    bool     // a request from somebody the reader never answered
	Photos []*Photo // of a month of photos
}

// Private tells whether the chat belongs in the private area.
func (c *Chat) Private() bool { return c.Service != "Claude" && c.Service != "ChatGPT" }

// Key names the chat in the archive. It holds letters, digits, - and _ only.
func (c *Chat) Key() string {
	if plainID(c.ID) {
		return c.Service + ":" + c.ID
	}
	h := sha256.Sum256([]byte(c.ID))
	return c.Service + ":x" + hex.EncodeToString(h[:12])
}

func plainID(id string) bool {
	return id != "" && len(id) <= 80 && !strings.ContainsFunc(id, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '-' || r == '_')
	})
}

// Original is the address of the chat on the service's own site.
func (c *Chat) Original() string {
	if !plainID(c.ID) || c.Private() {
		return ""
	}
	if c.Service == "Claude" {
		return "https://claude.ai/chat/" + c.ID
	}
	return "https://chatgpt.com/c/" + c.ID
}

func (c *Chat) left(kind string) {
	if c.Left == nil {
		c.Left = map[string]int{}
	}
	c.Left[kind]++
}

func (c *Chat) unknown(kind string) {
	if c.Unknown == nil {
		c.Unknown = map[string]int{}
	}
	c.Unknown[kind]++
}

// Size is the number of characters a reader would see.
func (c *Chat) Size() int {
	n := 0
	for _, m := range c.Messages {
		n += len([]rune(m.Text))
		for _, p := range m.Extra {
			n += len([]rune(p.Text))
		}
	}
	for _, d := range c.Docs {
		n += len([]rune(d.Text))
	}
	return n
}

// words identifies what was said, whatever the chat is called or numbered.
func (c *Chat) words() string {
	h := sha256.New()
	for _, m := range c.Messages {
		fmt.Fprintf(h, "%q%q%q", m.Who, m.Text, m.Files)
		for _, p := range m.Extra {
			fmt.Fprintf(h, "%q", p.Text)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// settle fills in what an export may leave out, once all messages are there.
func (c *Chat) settle() {
	c.Title = strings.Join(strings.Fields(clean(c.Title)), " ")
	if c.Title == "" {
		c.Title = "Untitled chat"
		for _, m := range c.Messages {
			if line := firstWords(m.Text, 60); line != "" {
				c.Title = line
				break
			}
		}
	}
	for _, m := range c.Messages {
		if m.At.IsZero() {
			continue
		}
		if c.Started.IsZero() {
			c.Started = m.At
		}
		if m.At.After(c.Last) {
			c.Last = m.At
		}
	}
	if c.Last.Before(c.Started) {
		c.Last = c.Started
	}
}

func counts(m map[string]int) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		keys[i] = fmt.Sprintf("%s (%d)", k, m[k])
	}
	return strings.Join(keys, ", ")
}
