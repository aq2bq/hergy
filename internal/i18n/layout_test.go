package i18n

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// displayWidth counts a full-width character as two columns, the way a
// terminal draws it.
func displayWidth(s string) int {
	n := 0
	for _, r := range s {
		switch {
		case r >= 0x1100 && r <= 0x115f, // Hangul Jamo
			r >= 0x2e80 && r <= 0xa4cf, // CJK radicals, punctuation, kana, ideographs
			r >= 0xac00 && r <= 0xd7a3, // Hangul syllables
			r >= 0xf900 && r <= 0xfaff, // CJK compatibility ideographs
			r >= 0xfe30 && r <= 0xfe4f, // CJK compatibility forms
			r >= 0xff00 && r <= 0xff60, // full-width forms
			r >= 0xffe0 && r <= 0xffe6:
			n += 2
		default:
			n++
		}
	}
	return n
}

// secondColumn is where the second column of a table row starts, in display
// columns, or -1 for a line that is not a table row. A row is indented two
// spaces and has a gap of two or more spaces after its first cell.
func secondColumn(line string) int {
	if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
		return -1
	}
	body := line[2:]
	i := strings.Index(body, "  ")
	if i < 0 {
		return -1
	}
	rest := strings.TrimLeft(body[i:], " ")
	if rest == "" {
		return -1
	}
	return displayWidth(line[:len(line)-len(rest)])
}

// TestHelpAndCheatColumnsLineUp: the second column of --help lines up across
// the whole text, and in the cheatsheet within each section, counting a
// full-width character as two columns.
func TestHelpAndCheatColumnsLineUp(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		raw, err := os.ReadFile("locales/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var texts map[string]string
		if err := json.Unmarshal(raw, &texts); err != nil {
			t.Fatal(err)
		}
		checkColumns(t, lang, "usage", texts["usage"], false)
		checkColumns(t, lang, "cheat.people", texts["cheat.people"], true)
	}
}

func checkColumns(t *testing.T, lang, key, text string, perSection bool) {
	t.Helper()
	want := -1
	for line := range strings.SplitSeq(text, "\n") {
		if line == "" && perSection {
			want = -1
			continue
		}
		col := secondColumn(line)
		if col < 0 {
			continue
		}
		if want < 0 {
			want = col
			continue
		}
		if col != want {
			t.Errorf("%s %s: the second column starts at %d, want %d:\n%s", lang, key, col, want, line)
		}
	}
}

// TestWidthMatchesTheLayoutCheck: Width is what --help uses to pad a column,
// and displayWidth is the rule the layout tests measure with. The two must agree.
func TestWidthMatchesTheLayoutCheck(t *testing.T) {
	for _, s := range []string{
		"", "hergy new", "チームテンプレート", "<チームテンプレート>", "--timeout <ミリ秒>", "（全角のかっこ）",
		"한글", "ｱｲｳ", "ＡＢＣ", "-C, --dir <ディレクトリ>", "￥", "mixed 日本語 and ASCII",
	} {
		if got, want := Width(s), displayWidth(s); got != want {
			t.Errorf("Width(%q) = %d, the layout check counts %d", s, got, want)
		}
	}
}

// TestWidthAtEveryBoundary: every range Width counts as two columns is asked at
// both ends, with the rune just outside it. A change to a bound is then a
// different width, not a number a mutation run can move without a test failing
// (nightly's i18n mutants lived on these bounds).
func TestWidthAtEveryBoundary(t *testing.T) {
	cases := []struct {
		r    rune
		want int
	}{
		{0x10FF, 1}, {0x1100, 2}, {0x115F, 2}, {0x1160, 1}, // Hangul Jamo
		{0x2E7F, 1}, {0x2E80, 2}, {0xA4CF, 2}, {0xA4D0, 1}, // CJK radicals, kana, ideographs
		{0xABFF, 1}, {0xAC00, 2}, {0xD7A3, 2}, {0xD7A4, 1}, // Hangul syllables
		{0xF8FF, 1}, {0xF900, 2}, {0xFAFF, 2}, {0xFB00, 1}, // CJK compatibility
		{0xFE2F, 1}, {0xFE30, 2}, {0xFE4F, 2}, {0xFE50, 1}, // CJK compatibility forms
		{0xFEFF, 1}, {0xFF00, 2}, {0xFF60, 2}, {0xFF61, 1}, // full-width forms
		{0xFFDF, 1}, {0xFFE0, 2}, {0xFFE6, 2}, {0xFFE7, 1}, // full-width signs
		{'a', 1}, {'あ', 2}, {'한', 2}, {0x1F600, 1}, // beyond every range
	}
	for _, one := range cases {
		if got := Width(string(one.r)); got != one.want {
			t.Errorf("Width(%U) = %d, want %d", one.r, got, one.want)
		}
	}
}
