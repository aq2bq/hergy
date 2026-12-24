// Package rexid preserves the frozen v0.17 writer's original import path.
// Remove it with that writer when the legacy compatibility window closes.
package rexid

import "github.com/aq2bq/hergy/internal/rexclient/rexid"

// Session identifies a Rex session.
type Session = rexid.Session

// Window identifies a Rex window.
type Window = rexid.Window

// Block identifies a Rex block.
type Block = rexid.Block

// ParseSession validates a full Rex session ID.
func ParseSession(raw string) (Session, error) { return rexid.ParseSession(raw) }

// ParseWindow validates a full Rex window ID.
func ParseWindow(raw string) (Window, error) { return rexid.ParseWindow(raw) }

// ParseBlock validates a full Rex block ID.
func ParseBlock(raw string) (Block, error) { return rexid.ParseBlock(raw) }
