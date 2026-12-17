package ingest

import (
	"strconv"
	"strings"

	"github.com/ledongthuc/pdf"
)

// Some PDF fonts put ligatures and small caps on low character codes and
// name them in the font's /Differences array: in the Antarctic Treaty
// Secretariat PDFs, MinionPro maps 25..31 to f_f_l f_l f_t f_f_i f_i f_f T_h,
// and the MetaPro heading fonts map 8..31 to small caps (a.sc) and lining
// digits (zero.lf). The PDF library resolves glyph names through a fixed
// table that lacks these names, so the raw code (a control character) comes
// through, e.g. "rati\x1dcation" for "ratification".
//
// fixGlyphs maps each such control character back using the glyph name in
// the font that drew it. GetPlainText and Content decode the same strings
// in the same order, so the n-th control character in the page text is the
// n-th control glyph in Content, which carries its font.

// fixGlyphs repairs control characters in text extracted from page p.
func fixGlyphs(p pdf.Page, text string) (out string) {
	if !hasFixable(text) {
		return text
	}
	defer func() {
		if recover() != nil {
			out = text // leave it to Normalize, which drops control characters
		}
	}()

	fonts := map[string]map[rune]string{} // base font -> code -> text
	for _, name := range p.Fonts() {
		f := p.Font(name)
		fonts[stripSubset(f.BaseFont())] = differences(f.V.Key("Encoding").Key("Differences"))
	}

	var seq []string // replacement for each control glyph, in order
	for _, t := range p.Content().Text {
		for _, r := range t.S {
			if fixable(r) {
				seq = append(seq, fonts[stripSubset(t.Font)][r])
			}
		}
	}
	return replaceControls(text, seq, majority(p, fonts))
}

// replaceControls replaces the n-th fixable control character in text with
// seq[n]. If the counts differ, alignment is unsafe and fallback (a
// per-code mapping) is used instead.
func replaceControls(text string, seq []string, fallback map[rune]string) string {
	n := 0
	for _, r := range text {
		if fixable(r) {
			n++
		}
	}
	aligned := n == len(seq)
	var b strings.Builder
	i := 0
	for _, r := range text {
		if !fixable(r) {
			b.WriteRune(r)
			continue
		}
		if aligned {
			b.WriteString(seq[i])
		} else {
			b.WriteString(fallback[r])
		}
		i++
	}
	return b.String()
}

// majority maps each code to the glyph text most fonts on the page give it.
func majority(p pdf.Page, fonts map[string]map[rune]string) map[rune]string {
	votes := map[rune]map[string]int{}
	for _, m := range fonts {
		for code, s := range m {
			if votes[code] == nil {
				votes[code] = map[string]int{}
			}
			votes[code][s]++
		}
	}
	out := map[rune]string{}
	for code, v := range votes {
		best, bestN := "", 0
		for s, c := range v {
			// Prefer ligatures (multi-letter) on ties: they come from body text.
			if c > bestN || (c == bestN && len(s) > len(best)) {
				best, bestN = s, c
			}
		}
		out[code] = best
	}
	return out
}

// fixable reports whether r is a control code a font may have reassigned.
// Tab, newline and carriage return are left alone.
func fixable(r rune) bool {
	return r < 0x20 && r != '\t' && r != '\n' && r != '\r'
}

func hasFixable(s string) bool {
	for _, r := range s {
		if fixable(r) {
			return true
		}
	}
	return false
}

// differences reads a /Differences array into code -> text for control codes.
func differences(d pdf.Value) map[rune]string {
	m := map[rune]string{}
	if d.Kind() != pdf.Array {
		return m
	}
	code := 0
	for i := 0; i < d.Len(); i++ {
		v := d.Index(i)
		if v.Kind() == pdf.Integer {
			code = int(v.Int64())
			continue
		}
		if r := rune(code); fixable(r) {
			m[r] = GlyphText(v.Name())
		}
		code++
	}
	return m
}

var glyphNames = map[string]string{
	"zero": "0", "one": "1", "two": "2", "three": "3", "four": "4",
	"five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
	"fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "ffl": "ffl",
	"space": " ", "hyphen": "-", "period": ".", "comma": ",", "colon": ":",
	"semicolon": ";", "parenleft": "(", "parenright": ")", "quoteright": "’",
	"quoteleft": "‘", "quotedblleft": "“", "quotedblright": "”",
	"endash": "–", "emdash": "—", "ampersand": "&", "slash": "/",
}

// GlyphText turns a PostScript glyph name into text: "f_f_i" -> "ffi",
// "T_h" -> "Th", "a.sc" -> "a", "zero.lf" -> "0", "uni00E9" -> "é".
// Unknown names give "".
func GlyphText(name string) string {
	if i := strings.IndexByte(name, '.'); i > 0 {
		name = name[:i] // drop variant suffix: .sc, .lf, .alt, ...
	}
	var b strings.Builder
	for _, part := range strings.Split(name, "_") {
		switch {
		case len(part) == 1:
			b.WriteString(part)
		case glyphNames[part] != "":
			b.WriteString(glyphNames[part])
		case strings.HasPrefix(part, "uni") && len(part) == 7:
			if r, err := strconv.ParseUint(part[3:], 16, 32); err == nil {
				b.WriteRune(rune(r))
			}
		default:
			return ""
		}
	}
	return b.String()
}

// stripSubset removes a font subset tag: "TSACPM+MinionPro-Regular" ->
// "MinionPro-Regular". Content reports names without it.
func stripSubset(name string) string {
	if i := strings.IndexByte(name, '+'); i == 6 {
		return name[i+1:]
	}
	return name
}
