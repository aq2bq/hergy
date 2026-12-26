package prose

import "testing"

func TestTitleAndCountLeaveTextIntact(t *testing.T) {
	for _, tc := range []struct {
		text, title string
		count       int
	}{
		{"# 題\r\n本文", "題", 6},
		{"\n# 次の行", "fallback", 6},
		{"##\t題", "題", 4},
		{"#hashtag", "#hashtag", 8},
		{"", "fallback", 0},
		{"😀 e\u0301", "😀 e\u0301", 4},
	} {
		d := Document{Text: tc.text}
		if d.Title("fallback") != tc.title || d.Chars() != tc.count {
			t.Errorf("%q: title=%q count=%d", tc.text, d.Title("fallback"), d.Chars())
		}
		if d.Text != tc.text {
			t.Fatal("text changed")
		}
	}
}
