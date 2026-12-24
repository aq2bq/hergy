package rexclient

import (
	"errors"

	"github.com/aq2bq/hergy/internal/rexclient/rexid"
)

// LayoutNode is a block or split in the native Rex view.
type LayoutNode struct {
	Block string `json:"block_id"`
	Split *Split
}

// Split is a division between two Rex layout nodes.
type Split struct {
	Direction     string
	Ratio         float64
	Before, After *LayoutNode
}

// First finds the first block in the layout node.
func (n *LayoutNode) First() string {
	if n == nil {
		return ""
	}
	if n.Split == nil {
		return n.Block
	}
	return n.Split.Before.First()
}
func (n *LayoutNode) contains(block string) bool {
	return n != nil && (n.Block == block || (n.Split != nil && (n.Split.Before.contains(block) || n.Split.After.contains(block))))
}

// Border finds the innermost split at the requested block edge.
func (n *LayoutNode) Border(block, direction string) *Split {
	if n == nil || n.Split == nil || !n.contains(block) {
		return nil
	}
	if split := n.Split.Before.Border(block, direction); split != nil {
		return split
	}
	if split := n.Split.After.Border(block, direction); split != nil {
		return split
	}
	if direction == "down" && n.Split.Direction == "vertical" && n.Split.Before.contains(block) {
		return n.Split
	}
	return nil
}

// SessionView holds a Rex session and the layout it reported.
type SessionView struct {
	Session  string `json:"session_id"`
	Active   string `json:"active_window_id"`
	Revision uint64
	Label    string
	Windows  []WindowView
}

// WindowView holds a native Rex window and its layers.
type WindowView struct {
	ID     string `json:"window_id"`
	Focus  string `json:"focused_block_id"`
	Label  string
	Layers []struct {
		Layout LayoutNode
		Blocks []struct {
			ID    string `json:"block_id"`
			Label string
		}
	}
}

// ErrViewSession means the view is for a different session.
var ErrViewSession = errors.New("rex view session mismatch")

// Validate checks the session and all native identifiers in the layout.
func (view SessionView) Validate(id rexid.Session) error {
	if view.Session != id.String() {
		return ErrViewSession
	}
	for _, window := range view.Windows {
		if _, err := rexid.ParseWindow(window.ID); err != nil {
			return err
		}
		for _, layer := range window.Layers {
			for _, block := range layer.Blocks {
				if _, err := rexid.ParseBlock(block.ID); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
