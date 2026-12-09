package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-pdf/fpdf"
)

var chartFamilies = []string{"Arial", "Times New Roman", "Courier New", "Microsoft YaHei", "SimSun", "Noto Sans SC"}

func fontFamily(s string) string {
	if s == "" {
		return "Arial"
	}
	return s
}
func validFontFamily(s string) bool {
	for _, name := range chartFamilies {
		if fontFamily(s) == name {
			return true
		}
	}
	return false
}
func svgFontFamily(s string) string {
	return html.EscapeString(fontFamily(s) + ", Microsoft YaHei, Noto Sans CJK SC, sans-serif")
}

type chartFontChoice struct {
	Requested, Actual, Source string
	Fallback                  bool
	data                      []byte
	has                       func(rune) bool
}

var fontCache sync.Map

// Native Windows font files are read in place, never redistributed. Portable
// exports keep the embedded CJK font as a per-glyph fallback.
func chooseChartFont(family string) *chartFontChoice {
	family = fontFamily(family)
	if found, ok := fontCache.Load(family); ok {
		return found.(*chartFontChoice)
	}
	choice := &chartFontChoice{Requested: family, Actual: "Noto Sans SC", Source: "embedded CJK fallback", Fallback: family != "Noto Sans SC", data: chartFont}
	files := map[string][]string{"Arial": {"arial.ttf"}, "Times New Roman": {"times.ttf"}, "Courier New": {"cour.ttf"}, "Microsoft YaHei": {"msyh.ttf", "msyh.ttc"}, "SimSun": {"simsun.ttf", "simsun.ttc"}}
	windows := os.Getenv("WINDIR")
	if windows == "" {
		windows = `C:\Windows`
	}
	for _, file := range files[family] {
		if data, e := os.ReadFile(filepath.Join(windows, "Fonts", file)); e == nil {
			if data, e = firstCollectionFont(data); e == nil && fontHasGlyph(data) != nil {
				choice.data, choice.Actual, choice.Source, choice.Fallback = data, family, "Windows system font", false
				break
			}
		}
	}
	// Linux is used for automated validation. These are declared substitutes,
	// not copies of Arial/Times/Courier or misleading PDF font renames.
	if choice.Fallback {
		file := map[string]string{"Arial": "LiberationSans-Regular.ttf", "Times New Roman": "LiberationSerif-Regular.ttf", "Courier New": "LiberationMono-Regular.ttf"}[family]
		for _, dir := range []string{"/usr/share/fonts/truetype/liberation2", "/usr/share/fonts/truetype/liberation"} {
			if file == "" {
				break
			}
			if data, e := os.ReadFile(filepath.Join(dir, file)); e == nil && fontHasGlyph(data) != nil {
				choice.data, choice.Actual, choice.Source = data, strings.TrimSuffix(file, "-Regular.ttf"), "local compatible substitute"
				break
			}
		}
	}
	choice.has = fontHasGlyph(choice.data)
	actual, _ := fontCache.LoadOrStore(family, choice)
	return actual.(*chartFontChoice)
}

// fpdf consumes standalone TrueType fonts. TTC table offsets are absolute to
// the collection; move the first face's directory to byte zero, retaining the
// original shared table offsets and bytes. Checksums do not affect fpdf's parser.
func firstCollectionFont(data []byte) ([]byte, error) {
	if len(data) < 12 {
		return nil, fmt.Errorf("invalid font")
	}
	if string(data[:4]) != "ttcf" {
		return data, nil
	}
	if len(data) < 16 || binary.BigEndian.Uint32(data[8:12]) == 0 {
		return nil, fmt.Errorf("empty collection")
	}
	off := int(binary.BigEndian.Uint32(data[12:16]))
	if off < 12 || off+12 > len(data) {
		return nil, fmt.Errorf("invalid collection offset")
	}
	n := int(binary.BigEndian.Uint16(data[off+4 : off+6]))
	end := off + 12 + n*16
	if end > len(data) {
		return nil, fmt.Errorf("invalid collection directory")
	}
	out := bytes.Clone(data)
	copy(out, data[off:end])
	return out, nil
}

// cmap formats 4 and 12 cover the Windows TrueType fonts offered by the UI.
func fontHasGlyph(data []byte) func(rune) bool {
	if len(data) < 12 {
		return nil
	}
	n := int(binary.BigEndian.Uint16(data[4:6]))
	if 12+n*16 > len(data) {
		return nil
	}
	var cmap []byte
	for i := 0; i < n; i++ {
		dir := data[12+i*16 : 12+(i+1)*16]
		if string(dir[:4]) != "cmap" {
			continue
		}
		off, size := int(binary.BigEndian.Uint32(dir[8:12])), int(binary.BigEndian.Uint32(dir[12:16]))
		if off < 0 || size < 4 || off > len(data) || size > len(data)-off {
			return nil
		}
		cmap = data[off : off+size]
	}
	if len(cmap) < 4 {
		return nil
	}
	var tables [][]byte
	for i := 0; i < int(binary.BigEndian.Uint16(cmap[2:4])); i++ {
		j := 4 + i*8
		if j+8 > len(cmap) {
			return nil
		}
		platform := binary.BigEndian.Uint16(cmap[j : j+2])
		if platform != 0 && platform != 3 {
			continue
		}
		off := int(binary.BigEndian.Uint32(cmap[j+4 : j+8]))
		if off < 0 || off+4 > len(cmap) {
			continue
		}
		t := cmap[off:]
		format := binary.BigEndian.Uint16(t[:2])
		size := int(binary.BigEndian.Uint16(t[2:4]))
		if format == 12 {
			if len(t) < 16 {
				continue
			}
			size = int(binary.BigEndian.Uint32(t[4:8]))
		}
		if size <= len(t) && (format == 4 && size >= 16 || format == 12 && size >= 16) {
			tables = append(tables, t[:size])
		}
	}
	if len(tables) == 0 {
		return nil
	}
	return func(r rune) bool {
		for _, t := range tables {
			if binary.BigEndian.Uint16(t[:2]) == 12 {
				n := int(binary.BigEndian.Uint32(t[12:16]))
				if n > (len(t)-16)/12 {
					continue
				}
				lo, hi := 0, n
				for lo < hi {
					m := (lo + hi) / 2
					j := 16 + m*12
					start, end := binary.BigEndian.Uint32(t[j:j+4]), binary.BigEndian.Uint32(t[j+4:j+8])
					if uint32(r) < start {
						hi = m
					} else if uint32(r) > end {
						lo = m + 1
					} else {
						return binary.BigEndian.Uint32(t[j+8:j+12])+uint32(r)-start != 0
					}
				}
			} else if r <= 0xffff {
				n := int(binary.BigEndian.Uint16(t[6:8])) / 2
				if 16+n*8 > len(t) {
					continue
				}
				for i := 0; i < n; i++ {
					end := binary.BigEndian.Uint16(t[14+2*i : 16+2*i])
					if uint16(r) > end {
						continue
					}
					start := binary.BigEndian.Uint16(t[16+2*n+2*i : 18+2*n+2*i])
					if uint16(r) < start {
						break
					}
					delta := binary.BigEndian.Uint16(t[16+4*n+2*i : 18+4*n+2*i])
					pos := 16 + 6*n + 2*i
					offset := int(binary.BigEndian.Uint16(t[pos : pos+2]))
					if offset == 0 {
						return uint16(r)+delta != 0
					}
					j := pos + offset + 2*(int(r)-int(start))
					if j+2 <= len(t) {
						g := binary.BigEndian.Uint16(t[j : j+2])
						if g != 0 {
							return g+delta != 0
						}
					}
					break
				}
			}
		}
		return false
	}
}

func newPDFPainter(p *fpdf.Fpdf, family string) pdfPainter {
	choice := chooseChartFont(family)
	p.AddUTF8FontFromBytes("Chart", "", choice.data)
	p.AddUTF8FontFromBytes("ChartFallback", "", chartFont)
	return pdfPainter{p: p, font: choice}
}

func fontMetadata(family string) map[string]interface{} {
	f := chooseChartFont(family)
	return map[string]interface{}{"requested": f.Requested, "PDF_font": f.Actual, "PDF_font_source": f.Source, "fallback_used": f.Fallback, "missing_glyph_fallback": "Noto Sans SC", "SVG": "requested system font with CJK fallback"}
}
