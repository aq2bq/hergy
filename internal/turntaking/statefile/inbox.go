package statefile

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"

	"github.com/aq2bq/hergy/internal/statefile"
	"github.com/aq2bq/hergy/internal/turntaking"
)

// InboxDir is the durable input queue of a receiving team instance.
func InboxDir(stateDir, instance string) string {
	return filepath.Join(stateDir, "turns", instance+".inbox")
}

type savedInboxItem struct {
	Address   staffing.TeamAddress `json:"from"`
	Sender    savedMemberRef       `json:"sender"`
	Recipient savedMemberRef       `json:"recipient"`
	At        time.Time            `json:"at"`
	Text      string               `json:"text"`
}

// WriteInbox deposits one accepted message atomically.
func WriteInbox(dir string, message turntaking.TeamMessage) error {
	row := savedInboxItem{Address: message.Address, Sender: saveMemberRef(message.Sender),
		Recipient: saveMemberRef(message.Recipient), At: message.At, Text: message.Text}
	return writeNote(dir, row, message.At, rand.Text())
}

// InboxItem carries a message and the file to remove after saving its outcome.
type InboxItem struct {
	Message turntaking.TeamMessage
	path    string
}

// Remove acknowledges an inbox item whose final state has been saved.
func (item InboxItem) Remove() error {
	if err := os.Remove(item.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// ReadInbox reads committed messages without removing them.
func ReadInbox(dir string) ([]InboxItem, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items []InboxItem
	var problems []error
	for _, entry := range entries {
		file := entry.Name()
		if entry.IsDir() || filepath.Ext(file) != ".json" || file[0] == '.' {
			continue
		}
		path := filepath.Join(dir, file)
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			// A watcher may acknowledge the file while status reads the inbox.
			continue
		}
		var row savedInboxItem
		if err == nil {
			err = json.Unmarshal(raw, &row)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("read inbox item %s: %w", file, err))
			continue
		}
		items = append(items, InboxItem{path: path, Message: turntaking.TeamMessage{
			Address: row.Address, Sender: row.Sender.restore(), Recipient: row.Recipient.restore(), At: row.At, Text: row.Text,
		}})
	}
	return items, errors.Join(problems...)
}

// TryWatchInbox claims the exclusive inbox reader lease if it is free.
func TryWatchInbox(dir string) (*os.File, error) { return statefile.TryLock(dir + ".lock") }

// InboxWatching checks the inbox reader lease without creating it.
func InboxWatching(dir string) (bool, error) {
	f, err := os.OpenFile(dir+".lock", os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	return statefile.Locked(f), nil
}
