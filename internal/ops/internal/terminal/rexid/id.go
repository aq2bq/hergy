// Package rexid forwards the Rex identifier types during the boundary split.
package rexid

import "github.com/aq2bq/hergy/internal/rexclient/rexid"

type Session = rexid.Session
type Window = rexid.Window
type Block = rexid.Block

func ParseSession(raw string) (Session, error) { return rexid.ParseSession(raw) }
func ParseWindow(raw string) (Window, error)   { return rexid.ParseWindow(raw) }
func ParseBlock(raw string) (Block, error)     { return rexid.ParseBlock(raw) }
