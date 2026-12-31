package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const photos = "Photos"

// Photo is one picture or video. It stays where it is.
type Photo struct {
	Name    string
	At      time.Time
	Wall    bool   // At is what the clock on the wall showed, in no known time zone
	DayOnly bool   // the time of day is not known
	How     string // posted or sent, when At is only that
	Path    string // the file, or the ZIP that holds it
	In      string // its place inside the ZIP
	Size    int64
	Album   string
	Caption string
	Talk    string   // key of the conversation it was sent in
	Also    []string // where exact copies are
	Copy    string   // its name in the archive, when it is copied

	root   string // see entry
	full   string // the name with the ZIP or folder before it
	open   func() (io.ReadCloser, error)
	social bool // from a Facebook export
	sum    string
}

func ending(name string) string {
	return strings.ToLower(name[strings.LastIndexByte(name, '.')+1:])
}

func isPicture(name string) bool {
	switch ending(name) {
	case "jpg", "jpeg", "png", "webp", "gif", "heic", "heif", "avif", "bmp", "tif", "tiff":
		return true
	}
	return false
}

func isVideo(name string) bool {
	switch ending(name) {
	case "mp4", "mov", "m4v", "3gp", "avi", "mkv", "webm":
		return true
	}
	return false
}

// Open reads the picture again after the exports were closed.
func (p *Photo) Open() (io.ReadCloser, error) {
	if p.In == "" {
		return os.Open(p.Path)
	}
	z, err := zip.OpenReader(p.Path)
	if err != nil {
		return nil, err
	}
	r, err := z.Open(p.In)
	if err != nil {
		// Names that are no proper path are found one by one.
		for _, m := range z.File {
			if m.Name == p.In {
				r, err := m.Open()
				if err != nil {
					z.Close()
					return nil, err
				}
				return both{r, z}, nil
			}
		}
		z.Close()
		return nil, err
	}
	return both{r, z}, nil
}

type both struct {
	io.ReadCloser
	also io.Closer
}

func (b both) Close() error { return errors.Join(b.ReadCloser.Close(), b.also.Close()) }

// local is the time that a clock in the zone showed.
func (p *Photo) local(zone *time.Location) time.Time {
	if p.Wall || p.At.IsZero() {
		return p.At
	}
	return p.At.In(zone)
}

func (p *Photo) clock(zone *time.Location) string {
	switch {
	case p.At.IsZero():
		return ""
	case p.DayOnly:
		return p.local(zone).Format("2006-01-02")
	}
	return p.local(zone).Format("2006-01-02 15:04")
}

func (p *Photo) month(zone *time.Location) string {
	if p.At.IsZero() {
		return undated
	}
	return p.local(zone).Format("2006-01")
}

// trust orders the ways a date is known.
func (p *Photo) trust() int {
	switch {
	case p.At.IsZero():
		return 0
	case p.How != "":
		return 1
	case p.DayOnly:
		return 2
	}
	return 3
}

var (
	dateInName = regexp.MustCompile(`(?:^[A-Za-z]*|[^0-9A-Za-z])((?:19|20)\d\d)([-_.]?)(0[1-9]|1[0-2])([-_.]?)(0[1-9]|[12]\d|3[01])(?:(?:[-_ T.]| at )*([01]\d|2[0-3])[-_.:h]?([0-5]\d)[-_.:m]?([0-5]\d)\d{0,3})?(?:[^0-9]|$)`)
	msInName   = regexp.MustCompile(`(?i)^(?:fb_img_|mmexport|image_?|img_?|photo_?|received_)?(1\d{12})\.\w+$`)
)

// dateFromName reads the date that phones and programs put into file names.
func (p *Photo) dateFromName() {
	if m := msInName.FindStringSubmatch(p.Name); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		if t := sane(time.UnixMilli(n)); t.After(time.Date(2004, 1, 1, 0, 0, 0, 0, time.UTC)) {
			p.At = t
		}
		return
	}
	m := dateInName.FindStringSubmatch(p.Name)
	if m == nil || m[2] != m[4] {
		return
	}
	clock := "00:00:00"
	if m[6] != "" {
		clock = m[6] + ":" + m[7] + ":" + m[8]
	}
	t, err := time.Parse("2006-01-02 15:04:05", m[1]+"-"+m[3]+"-"+m[5]+" "+clock)
	if err != nil {
		return
	}
	p.At, p.DayOnly = t, m[6] == ""
	p.Wall = !strings.HasPrefix(strings.ToUpper(p.Name), "PXL_") // Pixel phones write UTC
}

// taken finds the time that the camera wrote into the picture. wall tells that
// no time zone stood with it.
func taken(b []byte) (at time.Time, wall bool) {
	i := bytes.Index(b, []byte("Exif\x00\x00"))
	if i < 0 {
		return
	}
	b = b[i+6:]
	if len(b) < 8 {
		return
	}
	var order binary.ByteOrder
	switch string(b[:4]) {
	case "II*\x00":
		order = binary.LittleEndian
	case "MM\x00*":
		order = binary.BigEndian
	default:
		return
	}
	// list reads one table of the TIFF format and returns the texts and pointers
	// that are asked for.
	list := func(at uint32) map[uint16][]byte {
		out := map[uint16][]byte{}
		if uint64(at)+2 > uint64(len(b)) {
			return out
		}
		n := int(order.Uint16(b[at:]))
		for i := range n {
			e := int(at) + 2 + 12*i
			if e+12 > len(b) {
				break
			}
			tag, kind, size := order.Uint16(b[e:]), order.Uint16(b[e+2:]), order.Uint32(b[e+4:])
			switch {
			case kind == 4 || size <= 4:
				out[tag] = b[e+8 : e+12]
			case kind == 2 && size < 100:
				if from := uint64(order.Uint32(b[e+8:])); from+uint64(size) <= uint64(len(b)) {
					out[tag] = b[from : from+uint64(size)]
				}
			}
		}
		return out
	}
	str := func(b []byte) string { return strings.TrimSpace(strings.TrimRight(string(b), "\x00")) }
	more := list(order.Uint32(b[4:]))[0x8769]
	if len(more) != 4 {
		return
	}
	x := list(order.Uint32(more))
	for _, tag := range [][2]uint16{{0x9003, 0x9011}, {0x9004, 0x9012}} {
		s := str(x[tag[0]])
		if t, err := time.Parse("2006:01:02 15:04:05 -07:00", s+" "+str(x[tag[1]])); err == nil && !sane(t).IsZero() {
			return sane(t), false
		}
		if t, err := time.Parse("2006:01:02 15:04:05", s); err == nil && t.Year() > 1970 && t.Year() < 2200 {
			return t, true
		}
	}
	return
}

func (p *Photo) dateFromFile() {
	n := int64(1 << 16)
	switch ending(p.Name) {
	case "jpg", "jpeg":
	case "heic", "heif", "avif":
		n = 1 << 20 // the times may stand further down
	case "tif", "tiff", "webp":
		n = 1 << 18
	default:
		return
	}
	r, err := p.open()
	if err != nil {
		return
	}
	defer r.Close()
	b, _ := io.ReadAll(io.LimitReader(r, n))
	p.At, p.Wall = taken(b)
}

func (p *Photo) digest() {
	r, err := p.open()
	if err != nil {
		return
	}
	defer r.Close()
	h := sha256.New()
	if _, err := io.Copy(h, r); err == nil {
		p.sum = hex.EncodeToString(h.Sum(nil))
	}
}

// each does work for many photos at the same time, but few, because they lie on
// one disk.
func each(all []*Photo, step func(string), what string, do func(*Photo)) {
	var next atomic.Int64
	var wait sync.WaitGroup
	for range min(8, max(2, runtime.NumCPU())) {
		wait.Go(func() {
			for i := next.Add(1) - 1; i < int64(len(all)); i = next.Add(1) - 1 {
				if i%50 == 0 {
					step(fmt.Sprintf("%s, %d of %d", what, i+1, len(all)))
				}
				do(all[i])
			}
		})
	}
	wait.Wait()
}

// more adds the photos of a folder that holds nothing else of interest.
func (f *Found) more(dir string, have []*Photo) ([]*Photo, error) {
	if s, err := os.Stat(dir); err != nil || !s.IsDir() {
		return nil, fmt.Errorf("there is no photo folder %s", dir)
	}
	seen := map[string]bool{}
	for _, p := range have {
		if p.In == "" {
			seen[strings.ToLower(p.Path)] = true
		}
	}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			f.Files = append(f.Files, File{Name: p, Problem: "This cannot be opened: " + reason(err)})
			return nil
		}
		if d.IsDir() {
			if p != dir && strings.HasPrefix(d.Name(), ".") || isArchive(p) {
				return fs.SkipDir
			}
			return nil
		}
		if !isPicture(d.Name()) && !isVideo(d.Name()) || strings.HasPrefix(d.Name(), ".") || seen[strings.ToLower(p)] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 {
			return nil
		}
		have = append(have, &Photo{Name: d.Name(), Path: p, Size: info.Size(), full: filepath.ToSlash(p), open: func() (io.ReadCloser, error) { return os.Open(p) }})
		return nil
	})
	return have, err
}

// lastTwo is the part of a path that photos are looked up by.
func lastTwo(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, `\`, "/"))
	if i := strings.LastIndexByte(s, '/'); i > 0 {
		return s[strings.LastIndexByte(s[:i], '/')+1:]
	}
	return s
}

// photos dates every photo, finds exact copies and makes one entry per month.
func (f *Found) photos(all []*Photo, zone *time.Location, step func(string)) {
	at := map[string][]*Photo{}
	for _, p := range all {
		at[lastTwo(p.full)] = append(at[lastTwo(p.full)], p)
	}
	// find looks up an address that stands in file. Two exports may both have it.
	find := func(uri, file string) []*Photo {
		uri, file = strings.ToLower(strings.TrimPrefix(uri, "./")), strings.ToLower(file)
		var fit []*Photo
		most := -1
		for _, p := range at[lastTwo(uri)] {
			full := strings.ToLower(p.full)
			if !strings.HasSuffix(full, "/"+uri) {
				continue
			}
			same := 0
			for same < len(full) && same < len(file) && full[same] == file[same] {
				same++
			}
			if same > most {
				most, fit = same, append([]*Photo{p}, fit...)
			} else {
				fit = append(fit, p)
			}
		}
		return fit
	}
	for uri, o := range f.fb.facts {
		for _, p := range find(uri, "") {
			f.fb.tell(p, uri, o)
		}
	}
	type place struct {
		m *Message
		i int
		p *Photo
	}
	var places []place
	for _, c := range f.Chats {
		if !c.Private() {
			continue
		}
		for i := range c.Messages {
			m := &c.Messages[i]
			if len(m.uris) == 0 {
				continue
			}
			m.Pics = make([]*Photo, len(m.Files))
			for j, u := range m.uris {
				for n, p := range find(u, c.File) {
					if n == 0 {
						places = append(places, place{m, j, p})
					}
					if c.Service == messenger {
						p.Talk = c.Key()
					}
					if p.trust() < 2 {
						p.At, p.How = m.At, "sent"
						if c.Service == posts {
							p.How = "posted"
						}
					}
				}
			}
			m.uris = nil
		}
	}
	var todo []*Photo
	for _, p := range all {
		if p.trust() < 3 {
			todo = append(todo, p)
		}
	}
	each(todo, step, "Reading the dates of the photos", func(p *Photo) {
		q := &Photo{Name: p.Name, open: p.open}
		if q.dateFromFile(); q.At.IsZero() && !p.social {
			q.dateFromName()
		}
		if q.trust() > p.trust() {
			p.At, p.Wall, p.DayOnly, p.How = q.At, q.Wall, q.DayOnly, q.How
		}
	})

	// Only files of one size can be equal.
	sizes := map[int64]int{}
	for _, p := range all {
		sizes[p.Size]++
	}
	todo = nil
	for _, p := range all {
		if sizes[p.Size] > 1 {
			todo = append(todo, p)
		}
	}
	each(todo, step, "Comparing photos of the same size", (*Photo).digest)
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if (a.In == "") != (b.In == "") {
			return a.In == "" // a file can be opened with one click, one in a ZIP cannot
		}
		if len(a.full) != len(b.full) {
			return len(a.full) < len(b.full)
		}
		return a.full < b.full
	})
	first, months := map[string]*Photo{}, map[string]*Chat{}
	stands := map[*Photo]*Photo{}
	var one []*Photo
	for _, p := range all {
		have := first[p.sum]
		if p.sum == "" || have == nil {
			if p.sum != "" {
				first[p.sum] = p
			}
			one = append(one, p)
			continue
		}
		f.Copies++
		stands[p] = have
		have.Also = append(have.Also, p.place())
		have.Album, have.Caption, have.Talk = firstOf(have.Album, p.Album), firstOf(have.Caption, p.Caption), firstOf(have.Talk, p.Talk)
		if p.trust() > have.trust() {
			have.At, have.Wall, have.DayOnly, have.How = p.At, p.Wall, p.DayOnly, p.How
		}
	}
	for _, x := range places {
		if s := stands[x.p]; s != nil {
			x.p = s
		}
		x.m.Pics[x.i] = x.p
	}
	sort.SliceStable(one, func(i, j int) bool {
		a, b := one[i].local(zone), one[j].local(zone)
		switch {
		case a.Equal(b):
			return one[i].Name < one[j].Name
		case a.IsZero() || b.IsZero():
			return b.IsZero()
		}
		return a.Before(b)
	})
	for _, p := range one {
		m := p.month(zone)
		c := months[m]
		if c == nil {
			c = &Chat{Service: photos, ID: m, Title: "Photos " + m}
			months[m] = c
			f.Chats = append(f.Chats, c)
		}
		c.Photos = append(c.Photos, p)
		at := p.At
		if p.Wall { // the same clock, now as a moment in the zone
			at = time.Date(at.Year(), at.Month(), at.Day(), at.Hour(), at.Minute(), at.Second(), 0, zone)
		}
		x := Message{At: at, Files: []string{p.Name}, Pics: []*Photo{p}}
		for _, s := range []string{p.Album, p.Caption} {
			if s != "" {
				x.Small = append(x.Small, s)
			}
		}
		c.Messages = append(c.Messages, x)
		if !p.At.IsZero() {
			if c.Last = at; c.Started.IsZero() {
				c.Started = at
			}
		}
	}
}

// place names the file for a reader.
func (p *Photo) place() string {
	if p.In != "" {
		return p.Path + " / " + p.In
	}
	return p.Path
}

// tell gives a photo what Facebook says about it.
func (b *facebook) tell(p *Photo, uri string, o obj) {
	p.Album = firstOf(p.Album, b.albums[uri])
	if s := strings.TrimSpace(o.str("description")); s != "" && s != p.Album {
		p.Caption = s
	} else if s := strings.TrimSpace(o.str("title")); p.Caption == "" && s != "" && s != p.Album {
		p.Caption = s
	}
	meta := o.obj("media_metadata").obj("photo_metadata")
	if meta == nil {
		meta = o.obj("media_metadata").obj("video_metadata")
	}
	tries := []obj{meta}
	for _, v := range meta.list("exif_data") {
		tries = append(tries, asObj(v))
	}
	for _, x := range tries {
		if t := x.when("taken_timestamp"); !t.IsZero() && p.trust() < 3 {
			p.At, p.How = t, ""
		}
	}
	if t := o.when("creation_timestamp"); !t.IsZero() && p.trust() == 0 {
		p.At, p.How = t, "posted"
	}
}
