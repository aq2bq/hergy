// Package rexid holds complete identifiers returned by the Rex server.
package rexid

import (
	"fmt"
	"regexp"
	"strings"
)

type Session struct{ value string }
type Window struct{ value string }
type Block struct{ value string }

func (id Session) String() string { return id.value }
func (id Window) String() string  { return id.value }
func (id Block) String() string   { return id.value }

func ParseSession(raw string) (Session, error) {
	value, err := parse("session", raw)
	return Session{value}, err
}

func ParseWindow(raw string) (Window, error) {
	value, err := parse("window", raw)
	return Window{value}, err
}

func ParseBlock(raw string) (Block, error) {
	value, err := parse("block", raw)
	return Block{value}, err
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func parse(kind, raw string) (string, error) {
	id, ok := strings.CutPrefix(raw, kind+":")
	if !ok || !uuid.MatchString(id) {
		return "", fmt.Errorf("invalid Rex %s ID %q", kind, raw)
	}
	return raw, nil
}
