package system

import (
	"bytes"
	"encoding/binary"
	"slices"
	"sync"
	"testing"

	"github.com/timzifer/cera"
)

// A tiny synthetic TrueType face. Its format 12 cmap maps only the supplied
// characters. No installed font or third-party font data is needed.
func sampleFace(family, style, chars string, weight int, flags uint16) map[string][]byte {
	t := sfntTables(family, style, fold(family)+"-"+style, weight, false)
	be := binary.BigEndian
	be.PutUint16(t["OS/2"][8:], flags)
	be.PutUint16(t["head"][18:], 1000)
	runes := []rune(chars)
	slices.Sort(runes)
	runes = slices.Compact(runes)
	n := len(runes) + 1
	t["maxp"] = make([]byte, 6)
	be.PutUint16(t["maxp"][4:], uint16(n))
	t["hhea"] = make([]byte, 36)
	be.PutUint16(t["hhea"][34:], 1)
	t["hmtx"] = make([]byte, 2*n+2)
	t["loca"] = make([]byte, 2*n+2)
	t["glyf"] = make([]byte, 4)
	m := make([]byte, 28)
	be.PutUint16(m[2:], 1)
	be.PutUint16(m[4:], 3)
	be.PutUint16(m[6:], 10)
	be.PutUint32(m[8:], 12)
	be.PutUint16(m[12:], 12)
	be.PutUint32(m[16:], uint32(16+12*len(runes)))
	be.PutUint32(m[24:], uint32(len(runes)))
	for i, ch := range runes {
		m = be.AppendUint32(m, uint32(ch))
		m = be.AppendUint32(m, uint32(ch))
		m = be.AppendUint32(m, uint32(i+1))
	}
	t["cmap"] = m
	return t
}

func TestCJKResolution(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "faces.ttc", sfnt(
		sampleFace("Songti SC", "Regular", sc.sample, 400, 8),
		sampleFace("Songti SC", "Bold", sc.sample, 700, 8),
		sampleFace("Microsoft YaHei", "Regular", sc.sample, 400, 0),
		sampleFace("Songti TC", "Regular", tc.sample, 400, 8),
		sampleFace("Yu Mincho", "Regular", jp.sample, 400, 8),
		sampleFace("Malgun Gothic", "Regular", kr.sample, 400, 8),
		sampleFace("Actual", "Regular", sc.sample, 400, 8),
	))
	base := NewDirs(dir)
	if _, ok := base.Font(cera.FontRequest{Name: "SimSun", Ordering: "GB1"}); ok {
		t.Fatal("default behavior changed")
	}
	p := base.WithCJKFallback()
	for _, tc := range []struct {
		name, ordering, family string
		weight                 int
	}{
		{"Actual", "GB1", "Actual", 400},
		{"SimSun,Bold", "GB1", "Songti SC", 700},
		{"SimHei", "Identity", "Microsoft YaHei", 400},
		{"PMingLiU", "CNS1", "Songti TC", 400},
		{"MS-Mincho", "Japan1", "Yu Mincho", 400},
		{"MalgunGothic-Bold", "Identity", "Malgun Gothic", 400},
		{"SimSun", "Korea1", "Malgun Gothic", 400},
		{"Arial", "Identity", "", 0},
		{"SimSun", "", "", 0},
		{"SimSun", "Unknown", "", 0},
		{"Actual", "", "Actual", 400},
	} {
		f, b, ok := p.Resolve(cera.FontRequest{Name: tc.name, Ordering: tc.ordering})
		if ok != (tc.family != "") || f.Family != tc.family || f.Weight != tc.weight || ok != (len(b) > 0) {
			t.Errorf("%s/%s: %s weight %d, ok=%v", tc.name, tc.ordering, f.Family, f.Weight, ok)
		}
	}
}

func TestCJKCoverageAndForms(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "faces.ttc", sfnt(
		sampleFace("SimSun", "Regular", "abc", 400, 8),
		sampleFace("Songti SC", "Regular", sc.sample, 400, 4),
		sampleFace("Arial Unicode MS", "Regular", sc.sample+jp.sample+tc.sample+kr.sample, 400, 8),
	))
	p := NewDirs(dir).WithCJKFallback()
	if f, _, ok := p.Resolve(cera.FontRequest{Name: "SimSun", Ordering: "GB1"}); !ok || f.Family != "Songti SC" {
		t.Fatalf("failed to skip insufficient coverage: %s", f.Family)
	}
	var wg sync.WaitGroup
	var data [len(regions)][]byte
	for i, r := range regions {
		wg.Go(func() {
			f, b, ok := p.Resolve(cera.FontRequest{Ordering: r.ordering})
			if !ok || f.Family != "Arial Unicode MS" {
				t.Errorf("form %s: %v", r.ordering, f)
			}
			data[i] = b
		})
	}
	wg.Wait()
	for _, b := range data {
		if len(b) == 0 || len(data[0]) == 0 || &b[0] != &data[0][0] {
			t.Fatal("collection programs not shared")
		}
	}
	for _, flags := range []uint16{0, 2, 4, 8, 0x100, 0x200, 0x108} {
		table := make([]byte, 10)
		binary.BigEndian.PutUint16(table[8:], flags)
		if allowsSubset(table) != (flags == 0 || flags == 8) {
			t.Errorf("flags %#x", flags)
		}
	}
}

func TestCJKNoSuitableFont(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "weak.ttf", sfnt(sampleFace("Songti SC", "Regular", sc.sample, 400, 0x108)))
	write(t, dir, "bad.ttf", sfnt(sfntTables("Microsoft YaHei", "Regular", "Broken", 400, false)))
	p := NewDirs(dir).WithCJKFallback()
	for _, req := range []cera.FontRequest{{Ordering: "GB1"}, {Name: "MS-Mincho", Ordering: "Japan1"}} {
		if _, ok := p.Font(req); ok {
			t.Fatalf("unexpected fallback for %+v", req)
		}
	}
}

func TestCollectionTruncated(t *testing.T) {
	b := sfnt(sfntTables("First", "", "One", 400, false), sfntTables("Last", "", "Two", 400, false))
	off := int64(binary.BigEndian.Uint32(b[16:]))
	if _, err := extract(bytes.NewReader(b), int64(len(b)-1), off); err == nil {
		t.Fatal("truncated table accepted")
	}
}

func TestProgramCacheLimit(t *testing.T) {
	p := NewDirs().WithCJKFallback()
	block := make([]byte, 5<<20)
	for i := range 25 {
		p.keep(program{face: Face{Index: i}, data: block})
	}
	if len(p.recent) != 12 || p.recent[0].face.Index != 24 {
		t.Fatal("byte limit or recency lost")
	}
	for i := range 20 {
		p.keep(program{face: Face{Index: i}})
	}
	if len(p.recent) != 16 || p.recent[0].face.Index != 19 {
		t.Fatal("negative entries must be bounded")
	}
}
