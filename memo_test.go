package main

import "testing"

func TestASecondPlanIsTheSameAsAFreshOne(t *testing.T) {
	v := newVault(t)
	chats := []*Chat{talk("a", "Guitar", "2026-01-01 01:00", long, "password: hunter2x"), talk("b", "Exam exam exam", "2026-01-02 01:00", "hi", "yo"), talk("c", "C", "2026-02-02 01:00", long)}
	memo := &Memo{}
	plan := func(m *Memo) *Plan {
		v.o.Memo = m
		p := v.plan(chats...)
		return &Plan{Rows: p.Rows, Changes: p.Changes}
	}
	first := plan(memo)
	want(t, plan(memo), first)
	want(t, plan(nil), first)
	for _, change := range []func(){
		func() { v.o.HideSecrets = false },
		func() { v.o.Short = 100000 },
		func() { v.o.Topics = readTopics("Other: guitar") },
		func() { v.o.Zone = 0 },
	} {
		change()
		fresh := plan(nil)
		want(t, plan(memo), fresh)
	}
}

func TestAChatThatTemplaterWouldRunIsPointedOut(t *testing.T) {
	v := newVault(t)
	p := v.plan(talk("a", "A", "2026-01-01 01:00", "```\n<% tp.x %>\n```"), talk("b", "B", "2026-01-02 01:00", "<% tp.x %>"))
	want(t, []bool{p.Rows[0].Commands, p.Rows[1].Commands}, []bool{true, false})
}
