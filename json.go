package main

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// The services change their exports without notice. Everything is therefore read
// as loose values: a field that is missing or of another type reads as empty and
// never stops the chat it belongs to.
type obj map[string]any

func parse(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

func asObj(v any) obj {
	m, _ := v.(map[string]any)
	return m
}

func (o obj) obj(k string) obj    { return asObj(o[k]) }
func (o obj) list(k string) []any { l, _ := o[k].([]any); return l }
func (o obj) yes(k string) bool   { b, _ := o[k].(bool); return b }

func (o obj) str(keys ...string) string {
	for _, k := range keys {
		switch v := o[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case json.Number:
			return v.String()
		}
	}
	return ""
}

// when reads a time written as text or as seconds, or milliseconds, since 1970.
func (o obj) when(keys ...string) time.Time {
	for _, k := range keys {
		s := strings.TrimSpace(o.str(k))
		if s == "" {
			continue
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			if f > 1e11 {
				f /= 1000
			}
			if f <= 0 || f > 1e10 || math.IsNaN(f) {
				continue
			}
			whole, part := math.Modf(f)
			return sane(time.Unix(int64(whole), int64(part*1e9)))
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02 15:04:05.999999-07:00", "2006-01-02 15:04:05.999999", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return sane(t)
			}
		}
	}
	return time.Time{}
}

// sane drops times no chat can have, such as year 1 or 1970.
func sane(t time.Time) time.Time {
	if t.Year() < 2000 || t.Year() > 2200 {
		return time.Time{}
	}
	return t.UTC().Truncate(time.Second)
}

// shown is a short look at a part that this program does not understand.
func shown(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return cut(clean(string(b)), 2000)
}
