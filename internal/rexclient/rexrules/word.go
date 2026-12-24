package rexrules

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Word is a literal, a list of alternative literals, or a Rex argument matcher.
type Word struct {
	literal string
	choices []string
	match   string
	prefix  string
	dir     string
	unknown bool
}

// Literal matches one exact argument.
func Literal(value string) Word { return Word{literal: value} }

// Name matches a Rex name such as a team or an attempt identifier.
func Name() Word { return Word{match: "name"} }

// UUID matches the session identifier used by native harnesses.
func UUID() Word { return Word{match: "uuid"} }

// UnmarshalJSON reads a Rex command word without rejecting unfamiliar matchers.
func (w *Word) UnmarshalJSON(data []byte) error {
	switch {
	case len(data) == 0:
		w.unknown = true
	case data[0] == '"':
		w.unknown = json.Unmarshal(data, &w.literal) != nil
	case data[0] == '[':
		w.unknown = json.Unmarshal(data, &w.choices) != nil
	default:
		w.readMatcher(data)
	}
	return nil
}

func (w *Word) readMatcher(data []byte) {
	var matcher map[string]string
	if json.Unmarshal(data, &matcher) != nil {
		w.unknown = true
		return
	}
	for key := range matcher {
		if key != "match" && key != "prefix" && key != "dir" {
			w.unknown = true
		}
	}
	w.match, w.prefix, w.dir = matcher["match"], matcher["prefix"], matcher["dir"]
	switch w.match {
	case "name", "id", "uuid":
		w.unknown = w.unknown || w.dir != ""
	case "any":
		w.unknown = w.unknown || w.prefix != "" || w.dir != ""
	case "under":
		w.unknown = w.unknown || w.prefix != "" || !filepath.IsAbs(expandHome(w.dir))
	default:
		w.unknown = true
	}
}

var (
	nameWord = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@:/-]{0,254}$`)
	idWord   = regexp.MustCompile(`^[A-Za-z0-9_]{1,128}$`)
	uuidWord = regexp.MustCompile(`(?i)^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)
)

func (w Word) matches(value, cwd string, detected bool) bool {
	text, ok := strings.CutPrefix(value, w.prefix)
	if !ok {
		return false
	}
	switch w.match {
	case "name":
		return nameWord.MatchString(text) && !strings.Contains(text, "/.")
	case "id":
		return idWord.MatchString(text)
	case "uuid":
		return uuidWord.MatchString(text)
	case "any":
		return detected && text != "" && !strings.HasPrefix(text, "-")
	case "under":
		return under(text, cwd, expandHome(w.dir), detected)
	case "":
		if len(w.choices) > 0 {
			return slices.Contains(w.choices, text)
		}
		return text == w.literal
	}
	return false
}

func under(value, cwd, dir string, detected bool) bool {
	if value == "" || slices.Contains(strings.Split(value, "/"), "..") {
		return false
	}
	if detected && !filepath.IsAbs(value) {
		value = filepath.Join(cwd, value)
	}
	return filepath.Clean(value) != filepath.Clean(dir) && within(value, dir)
}
