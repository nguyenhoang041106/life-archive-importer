package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// jpeg makes the start of a picture file, with the times a camera writes.
func jpeg(order binary.ByteOrder, taken, offset, tail string) string {
	var t bytes.Buffer
	put := func(v ...any) {
		for _, x := range v {
			binary.Write(&t, order, x)
		}
	}
	mark := "II"
	if order == binary.BigEndian {
		mark = "MM"
	}
	// One entry in the first list points to the second list, which has the times.
	put([]byte(mark), uint16(42), uint32(8), uint16(1), uint16(0x8769), uint16(4), uint32(1), uint32(26), uint32(0))
	put(uint16(2), uint16(0x9003), uint16(2), uint32(20), uint32(56), uint16(0x9011), uint16(2), uint32(7), uint32(76), uint32(0))
	put([]byte((taken + strings.Repeat("\x00", 20))[:20]), []byte((offset + "\x00\x00\x00\x00\x00\x00\x00")[:7]))
	body := "Exif\x00\x00" + t.String()
	return "\xff\xd8\xff\xe1" + string([]byte{byte((len(body) + 2) >> 8), byte(len(body) + 2)}) + body + "\xff\xda" + tail
}

func TestTaken(t *testing.T) {
	for _, o := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		at, wall := taken([]byte(jpeg(o, "2024:07:05 08:09:10", "", "x")))
		want(t, fmt.Sprint(at, wall), "2024-07-05 08:09:10 +0000 UTC true")
		at, wall = taken([]byte(jpeg(o, "2024:07:05 08:09:10", "+07:00", "x")))
		want(t, fmt.Sprint(at, wall), "2024-07-05 01:09:10 +0000 UTC false")
	}
	for _, s := range []string{"", "\xff\xd8", jpeg(binary.LittleEndian, "0000:00:00 00:00:00", "", ""), jpeg(binary.LittleEndian, "2024:07:05 08:09:10", "", "")[:60]} {
		if at, _ := taken([]byte(s)); !at.IsZero() {
			t.Error(at)
		}
	}
	whole := jpeg(binary.BigEndian, "2024:07:05 08:09:10", "+07:00", "")
	for i := range whole { // a damaged file must not stop the program
		for _, x := range []byte{0, 0xff, whole[i] ^ 0x10} {
			b := []byte(whole)
			b[i] = x
			taken(b)
			taken(b[:i])
		}
	}
}

func TestDateFromName(t *testing.T) {
	for name, out := range map[string]string{
		"IMG_20231205_143012.jpg":                 "2023-12-05 14:30:12 wall",
		"IMG_20231205_143012345_HDR.jpg":          "2023-12-05 14:30:12 wall",
		"IMG20231205143012.jpg":                   "2023-12-05 14:30:12 wall",
		"PXL_20231205_073012345.jpg":              "2023-12-05 07:30:12",
		"Screenshot 2023-12-05 143012.png":        "2023-12-05 14:30:12 wall",
		"Screenshot_20231205-143012_Zalo.jpg":     "2023-12-05 14:30:12 wall",
		"2023-12-05 14.30.12.jpg":                 "2023-12-05 14:30:12 wall",
		"IMG-20231205-WA0007.jpg":                 "2023-12-05 00:00:00 wall day",
		"FB_IMG_1701761412000.jpg":                "2023-12-05 07:30:12",
		"mmexport1701761412000.jpg":               "2023-12-05 07:30:12",
		"IMG_4711.jpg":                            "-",
		"20231345_000000.jpg":                     "-",
		"347118264_1020170176141200_99_n.jpg":     "-",
		"z5012345678901_2b0b2023120514301299.jpg": "-",
	} {
		p := &Photo{Name: name}
		p.dateFromName()
		got := "-"
		if !p.At.IsZero() {
			got = p.At.Format("2006-01-02 15:04:05")
			if p.Wall {
				got += " wall"
			}
			if p.DayOnly {
				got += " day"
			}
		}
		if got != out {
			t.Errorf("%s: %s, want %s", name, got, out)
		}
	}
}

var hanoi = time.FixedZone("", ha*60)

func scanPhotos(t *testing.T, q Where) *Found {
	t.Helper()
	q.Zone = hanoi
	f, err := Scan(q, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func shownPhotos(f *Found) string {
	var out []string
	for _, c := range f.Chats {
		if c.Service != photos {
			continue
		}
		for _, p := range c.Photos {
			s := c.ID + ": " + p.Name + " " + p.clock(hanoi) + " " + p.How
			if p.Album != "" || p.Caption != "" {
				s += " " + p.Album + "/" + p.Caption
			}
			if len(p.Also) > 0 {
				s += fmt.Sprintf(" +%d", len(p.Also))
			}
			out = append(out, strings.Join(strings.Fields(s), " "))
		}
	}
	return strings.Join(out, "\n")
}

func TestPhotosByDay(t *testing.T) {
	d, more := t.TempDir(), t.TempDir()
	cam := jpeg(binary.LittleEndian, "2024:07:05 23:30:10", "", "a")
	write(t, more, "phone/DSC1.JPG", cam)
	write(t, more, "phone/copy of DSC1.jpg", cam)
	write(t, more, "phone/DSC2.jpg", cam[:len(cam)-1]+"b") // the same size, but another picture
	write(t, more, "phone/IMG_20240801_120000.png", "png")
	write(t, more, "phone/IMG_4711.jpg", "no date")
	write(t, more, "phone/.trash/IMG_20240801_120001.png", "x")
	write(t, more, "phone/notes.txt", "x")
	write(t, more, "phone/VID_20240802_070000.mp4", "x")
	f := scanPhotos(t, Where{Exports: d, Photos: more})
	want(t, shownPhotos(f), `undated: IMG_4711.jpg
2024-07: DSC1.JPG 2024-07-05 23:30 +1
2024-07: DSC2.jpg 2024-07-05 23:30
2024-08: IMG_20240801_120000.png 2024-08-01 12:00
2024-08: VID_20240802_070000.mp4 2024-08-02 07:00`)
	want(t, f.Copies, 1)
	p := f.Chats[1].Photos[0]
	want(t, p.Path, filepath.Join(more, "phone", "DSC1.JPG"))
	want(t, p.In, "")
}

const album = "your_facebook_activity/posts/media/dalat_9/"

func TestPhotosOfAFacebookExport(t *testing.T) {
	d := t.TempDir()
	zipped(t, d, "fb-1.zip", map[string]string{
		"your_facebook_activity/posts/album/0.json": broken(`{"name":"Đà Lạt","photos":[
			{"uri":"` + album + `1.jpg","creation_timestamp":1796432400,"title":"Đà Lạt","description":"Hồ Xuân Hương","media_metadata":{"photo_metadata":{"exif_data":[{"taken_timestamp":1720197010}]}}},
			{"uri":"` + album + `2.jpg","creation_timestamp":1796432400}]}`),
		inbox + "lan_1/message_1.json": thread("inbox/lan_1", lan, two,
			line{lan, 5, `,"photos":[{"uri":"` + inbox + `lan_1/photos/7.jpg","creation_timestamp":1796432405},{"uri":"` + inbox + `lan_1/photos/gone.jpg"}]`}),
		"your_facebook_activity/messages/stickers_used/1.png": "sticker",
	})
	zipped(t, d, "fb-2.zip", map[string]string{album + "1.jpg": "one", album + "2.jpg": "two", inbox + "lan_1/photos/7.jpg": "seven", album + "20231205_120000.jpg": "x"})
	zipped(t, d, "chatgpt.zip", map[string]string{"conversations.json": "[" + gptChat + "]", "file-1.png": "x"})
	f := scanPhotos(t, Where{Exports: d})
	want(t, shownPhotos(f), `undated: 20231205_120000.jpg
2024-07: 1.jpg 2024-07-05 23:30 Đà Lạt/Hồ Xuân Hương
2026-12: 2.jpg 2026-12-05 08:00 posted Đà Lạt/
2026-12: 7.jpg 2026-12-05 08:00 sent`)
	m := talks(f)[0].Messages[0]
	if len(m.Pics) != 2 || m.Pics[0] == nil || m.Pics[0].Name != "7.jpg" || m.Pics[1] != nil {
		t.Errorf("%+v", m.Pics)
	}
	want(t, m.Pics[0].Talk, talks(f)[0].Key())
	want(t, m.Pics[0].Path+"|"+m.Pics[0].In, filepath.Join(d, "fb-2.zip")+"|"+inbox+"lan_1/photos/7.jpg")
	want(t, f.NotUsed["pictures and other files"], 1)
	r, err := m.Pics[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	b := make([]byte, 9)
	n, _ := r.Read(b)
	want(t, string(b[:n]), "seven")
}

func TestSamePhotoInTwoExports(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a.zip", "b.zip"} {
		zipped(t, d, n, map[string]string{inbox + "lan_1/photos/7.jpg": "seven",
			inbox + "lan_1/message_1.json": thread("inbox/lan_1", lan, two, line{lan, 5, `,"photos":[{"uri":"` + inbox + `lan_1/photos/7.jpg"}]`})})
	}
	f := scanPhotos(t, Where{Exports: d})
	want(t, shownPhotos(f), "2026-12: 7.jpg 2026-12-05 08:00 sent +1")
	want(t, len(talks(f)[0].Messages), 1)
	if p := talks(f)[0].Messages[0].Pics[0]; len(p.Also) != 1 {
		t.Error("the message points to a copy that is not listed")
	}
}

func TestPhotosFolderInsideTheExports(t *testing.T) {
	d := t.TempDir()
	write(t, d, "pics/IMG_20240801_120000.png", "png")
	f := scanPhotos(t, Where{Exports: d, Photos: filepath.Join(d, "pics")})
	want(t, shownPhotos(f), "2024-08: IMG_20240801_120000.png 2024-08-01 12:00")
	if _, err := Scan(Where{Exports: d, Photos: filepath.Join(d, "none"), Zone: hanoi}, nil); err == nil {
		t.Error("no error")
	}
}

func TestPhotosAreOnlyRead(t *testing.T) {
	d := t.TempDir()
	write(t, d, "a.jpg", "a")
	write(t, d, "b.jpg", "a")
	before, _ := os.Stat(filepath.Join(d, "a.jpg"))
	scanPhotos(t, Where{Exports: d})
	after, _ := os.Stat(filepath.Join(d, "a.jpg"))
	want(t, after.ModTime(), before.ModTime())
	l, _ := os.ReadDir(d)
	want(t, len(l), 2)
}
