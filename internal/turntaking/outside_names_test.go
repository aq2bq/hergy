package turntaking

import "testing"

func TestIsHumanReadsTheAnswerWords(t *testing.T) {
	for _, word := range []string{"人間", "human", "Human", " 外側 ", "outside"} {
		if !NamesOutside(word) {
			t.Errorf("NamesOutside(%q) = false, want true", word)
		}
	}
	for _, word := range []string{"lead", "humans", "", "誰にも"} {
		if NamesOutside(word) {
			t.Errorf("NamesOutside(%q) = true, want false", word)
		}
	}
}
