package main

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
)

// work is the slow part of a note, which does not depend on other notes.
type work struct {
	chat                *Chat // without secrets, when they are to be hidden
	secrets             int
	commands            bool // see Row
	topics              []string
	short               string               // the whole chat, when it is short
	messages, documents string               // the parts of a long chat's note
	parts               map[string]*partWork // the months of a private chat
}

// Memo keeps this work for the next plan, so that a tick in the preview is
// answered at once.
type Memo struct {
	made string // the options that the work was done with
	done map[*Chat]*work
}

func (m *Memo) prepare(b *builder, chats []*Chat) map[*Chat]*work {
	if m == nil {
		m = &Memo{}
	}
	if made := fmt.Sprintf("%q", fmt.Sprint(b.o.HideSecrets, b.o.Short, b.record.Zone, b.o.Topics)); made != m.made || m.done == nil {
		m.made, m.done = made, map[*Chat]*work{}
	}
	var todo []*Chat
	for _, c := range chats {
		if m.done[c] == nil {
			todo = append(todo, c)
		}
	}
	made := make([]*work, len(todo))
	var next atomic.Int64
	var all sync.WaitGroup
	for range max(1, runtime.NumCPU()-1) {
		all.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(todo)); i = next.Add(1) - 1 {
				made[i] = b.do(todo[i])
			}
		})
	}
	all.Wait()
	for i, c := range todo {
		m.done[c] = made[i]
	}
	return m.done
}

func (b *builder) do(c *Chat) *work {
	w := &work{chat: c}
	if b.o.HideSecrets {
		w.chat, w.secrets = c.withoutSecrets()
		c = w.chat
	}
	if c.Private() {
		if c.Service != photos {
			w.parts = b.parts(c)
			for _, p := range w.parts {
				w.commands = w.commands || strings.Contains(p.text, "<%")
			}
		}
		return w
	}
	w.topics = topicsOf(c, b.o.Topics)
	simple := len(c.Docs) == 0
	for _, m := range c.Messages {
		simple = simple && len(m.Extra) == 0
	}
	if simple && c.Size() < b.o.Short {
		w.short = b.messages(c, true)
		if s := leftOut(c); s != "" {
			w.short += "\n\n" + s
		}
		if o := c.Original(); o != "" {
			w.short += "\n\n[Original](" + o + ")"
		}
		w.short = strings.ReplaceAll(w.short, "%% life-archive", "%% life archive")
	}
	// Also for a short chat, which may have a note from an earlier import.
	w.messages, w.documents = b.messages(c, false), documents(c)
	w.commands = strings.Contains(w.messages+w.documents, "<%")
	return w
}
