package main

import (
	"encoding/binary"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Long lines of marks that never close must not take forever.
func TestLongOddLinesAreQuick(t *testing.T) {
	for _, part := range []string{`\(`, `\[`, "`", "``` ", "$", "$$ ", "[[", "[", "](", "![", "*_", "<", "<a", "%%", "> ", "- ", "#", "a:: ", "http://", "|", "&", "[a](", "`` ` "} {
		for _, s := range []string{strings.Repeat(part, 100_000/len(part)), strings.Repeat(part+"\n", 100_000/len(part))} {
			start := time.Now()
			safe(s, 3)
			noSecrets(s)
			fileName(s)
			gptSources(s, nil)
			if d := time.Since(start); d > slower*time.Second/2 {
				t.Errorf("%.20q took %v", s, d)
			}
		}
	}
}

func TestDataWithManyMarksKeepsItsBlock(t *testing.T) {
	s := "```json\n" + strings.Repeat("{\"a_b_c\": 1},\n", 9000) + "```"
	want(t, safe(s, 3) == s, true)
}

func TestDatesOfDamagedPictures(t *testing.T) {
	good := jpeg(binary.BigEndian, "2026:12:05 10:11:12", "+07:00", "x")
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 200_000; i++ {
		b := []byte(good)
		for k := 0; k < 4; k++ {
			b[r.Intn(len(b))] = byte(r.Intn(256))
		}
		taken(b[:r.Intn(len(b)+1)])
	}
}
