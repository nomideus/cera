package system

import (
	"encoding/binary"
	"slices"
	"strings"
	"sync"

	"github.com/go-opentype/opentype"
	"github.com/timzifer/cera"
	"github.com/timzifer/cera/internal/cmap"
)

// WithCJKFallback preserves the provider's normal matching and adds regional
// substitutes for missing Chinese, Japanese and Korean composite fonts.
// It uses only installed fonts. Like Provider, it is safe for concurrent use.
func (p *Provider) WithCJKFallback() *CJKProvider { return &CJKProvider{system: p} }

// CJKProvider implements cera.FontProvider. Use Provider.WithCJKFallback
// to share a single font inventory across documents.
type CJKProvider struct {
	system *Provider
	mu     sync.Mutex
	recent []program // most recent first, bounded by both count and bytes
}

type region struct {
	ordering, encoding, sample string
	serif, sans                []string
}

// Prefer the right regional glyph shapes even when writing systems share
// code points. Consult only families in this list, never arbitrary fonts
// discovered on disk.
var (
	sc = region{"GB1", "UniGB-UCS2-H", "中文简体汉字",
		[]string{"Songti SC", "SimSun", "STSong", "Noto Serif CJK SC", "Noto Serif SC", "Source Han Serif SC"},
		[]string{"PingFang SC", "Microsoft YaHei", "Hiragino Sans GB", "SimHei", "Noto Sans CJK SC", "Noto Sans SC", "Source Han Sans SC", "WenQuanYi Zen Hei", "Heiti SC"}}
	tc = region{"CNS1", "UniCNS-UCS2-H", "中文繁體漢字",
		[]string{"Songti TC", "PMingLiU", "MingLiU", "Noto Serif CJK TC", "Noto Serif TC", "Source Han Serif TC"},
		[]string{"PingFang TC", "Microsoft JhengHei", "Noto Sans CJK TC", "Noto Sans TC", "Source Han Sans TC", "Heiti TC"}}
	jp = region{"Japan1", "UniJIS-UCS2-H", "日本語あア",
		[]string{"Hiragino Mincho ProN", "Yu Mincho", "MS Mincho", "Noto Serif CJK JP", "Noto Serif JP", "Source Han Serif JP", "IPAMincho"},
		[]string{"Hiragino Sans", "Hiragino Kaku Gothic ProN", "Yu Gothic", "Meiryo", "MS Gothic", "Noto Sans CJK JP", "Noto Sans JP", "Source Han Sans JP", "IPAGothic"}}
	kr = region{"Korea1", "UniKS-UCS2-H", "한국어한글",
		[]string{"AppleMyungjo", "Batang", "Noto Serif CJK KR", "Noto Serif KR", "Source Han Serif KR", "NanumMyeongjo"},
		[]string{"Apple SD Gothic Neo", "Malgun Gothic", "Gulim", "Dotum", "Noto Sans CJK KR", "Noto Sans KR", "Source Han Sans KR", "NanumGothic", "AppleGothic"}}
	regions = [...]*region{&sc, &tc, &jp, &kr}
)

func target(req cera.FontRequest) *region {
	switch strings.ToLower(req.Ordering) {
	case "gb1":
		return &sc
	case "cns1", "cns2":
		return &tc
	case "japan1", "japan2":
		return &jp
	case "korea1", "kr":
		return &kr
	case "identity":
		// Identity CIDs have no language. Only infer one for known names.
		name := fold(req.Name)
		switch {
		case containsAny(name, "malgun", "batang", "gulim", "dotum", "myeongjo", "nanum", "applegothic", "applesdgothic", "hygothic", "hysmyeongjo", "바탕", "고딕", "cjkkr", "sanskr", "serifkr"):
			return &kr
		case strings.HasPrefix(name, "mhei") || containsAny(name, "mingliu", "msung", "dfkai", "jhenghei", "songtitc", "heititc", "pingfangtc", "新細明體", "細明體", "正黑體", "cjktc", "sanstc", "seriftc"):
			return &tc
		case containsAny(name, "simsun", "simhei", "simkai", "fangsong", "stsong", "stheiti", "yahei", "kaiti", "songtisc", "pingfangsc", "hiraginosansgb", "宋体", "黑体", "雅黑", "cjksc", "sanssc", "serifsc"):
			return &sc
		case containsAny(name, "mincho", "msgothic", "meiryo", "heisei", "kozmin", "kozgo", "ryumin", "yugoth", "yumin", "hiragino", "osaka", "明朝", "ゴシック", "cjkjp", "sansjp", "serifjp"):
			return &jp
		}
	}
	return nil
}

func containsAny(name string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(name, part) })
}

func (r *region) families(req cera.FontRequest) ([]string, []string) {
	name := fold(req.Name)
	serif := req.Serif || containsAny(name, "simsun", "song", "mingliu", "msung", "mincho", "yumin", "ryumin", "kozmin", "batang", "myeongjo", "myungjo", "serif", "宋", "明朝", "明體", "바탕")
	if serif {
		return r.serif, r.sans
	}
	return r.sans, r.serif
}

// Font returns shared, read-only font data.
func (p *CJKProvider) Font(req cera.FontRequest) ([]byte, bool) {
	_, b, ok := p.Resolve(req)
	return b, ok
}

// Resolve also reports which installed face supplied the bytes. An empty
// result lets the next provider run or cera report a missing font.
func (p *CJKProvider) Resolve(req cera.FontRequest) (Face, []byte, bool) {
	r := target(req)
	exact, found := p.system.Match(req)
	if r == nil {
		if found {
			data, err := exact.Program()
			if err == nil {
				return exact, data, true
			}
		}
		return Face{}, nil, false
	}
	// Cera requests unnamed collections to generate form appearances.
	// They need TrueType outlines and must permit editable subsetting.
	form := req.Name == ""
	identity := strings.EqualFold(req.Ordering, "Identity")
	try := func(f Face) ([]byte, bool) {
		if form && !f.subset {
			return nil, false
		}
		entry := p.program(f)
		return entry.data, entry.supports(r, identity)
	}
	if found {
		if b, ok := try(exact); ok {
			return exact, b, true
		}
	}
	preferred, other := r.families(req)
	_, weight, italic := requestStyle(req)
	common := []string{"Arial Unicode MS"}
	groups := [][]string{preferred, other, common}
	if form {
		// Cera asks for all four collections up front and deduplicates
		// programs by address. Share a broad editable face when possible.
		groups = [][]string{common, preferred, other}
	}
	for _, names := range groups {
		for _, name := range names {
			// A PostScript name may point at Regular even when the
			// caller asked for Bold. Match within the family instead.
			f, ok := p.system.matchFamily(fold(name), weight, italic)
			if !ok || (found && f == exact) {
				continue
			}
			if b, ok := try(f); ok {
				return f, b, true
			}
		}
	}
	return Face{}, nil, false
}

type program struct {
	face     Face
	data     []byte
	coverage map[*region]bool
	cid      bool
}

func (e program) supports(r *region, identity bool) bool {
	// An Identity code is not a CID in any regional collection.
	return (!identity || !e.cid) && e.coverage[r]
}

// A provider receives a font request, not the document's text. Screen for
// representative glyphs; this cannot guarantee every rare glyph is present.
// Cera indexes CID-keyed CFF by CID directly. A Unicode cmap alone would
// silently accept a font with the wrong glyph ordering.
func covers(font *opentype.Font, r *region) bool {
	var mapping *cmap.CMap
	if font.IsCIDKeyed() {
		mapping = cmap.Predefined(r.encoding)
		if mapping == nil {
			return false
		}
	}
	for _, ch := range r.sample {
		id, ok := font.GlyphIndex(ch)
		if !ok || id == 0 || int(id) >= font.NumGlyphs() {
			return false
		}
		if mapping != nil {
			cid := mapping.CID(uint32(ch), 2)
			if got, ok := font.GlyphIndexByCID(cid); cid <= 0 || !ok || got != id {
				return false
			}
		}
	}
	return true
}

func loadProgram(f Face) program {
	e := program{face: f}
	data, err := f.Program()
	if err != nil {
		return e
	}
	font, err := opentype.Parse(data)
	if err != nil || !font.HasCharacterMap() || font.UnitsPerEm() <= 0 {
		return e
	}
	e.cid = font.IsCIDKeyed()
	e.coverage = make(map[*region]bool)
	for _, r := range regions {
		if covers(font, r) {
			e.coverage[r] = true
			e.data = data
		}
	}
	return e
}

// Serialize cold reads so concurrent renderers cannot inflate the same
// collection repeatedly. Eviction never changes bytes held by a document.
func (p *CJKProvider) program(f Face) program {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, e := range p.recent {
		if e.face == f {
			copy(p.recent[1:i+1], p.recent[:i])
			p.recent[0] = e
			return e
		}
	}
	e := loadProgram(f)
	p.keep(e)
	return e
}

func (p *CJKProvider) keep(e program) {
	const maxBytes = 64 << 20
	if cap(e.data) > maxBytes {
		return
	}
	remain := maxBytes - cap(e.data)
	next := []program{e}
	for _, other := range p.recent {
		if len(next) >= 16 || cap(other.data) > remain {
			break
		}
		remain -= cap(other.data)
		next = append(next, other)
	}
	p.recent = next
}

// The low bits of OS/2.fsType encode the permitted embedding level.
// Unknown permissions, preview-only, restricted, bitmap-only and
// no-subsetting faces are not used for editable form appearances.
func allowsSubset(os2 []byte) bool {
	if len(os2) < 10 {
		return false
	}
	flags := binary.BigEndian.Uint16(os2[8:])
	return flags == 0 || flags == 8
}
