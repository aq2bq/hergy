package app

import (
	"fmt"
	"slices"
	"time"

	"github.com/aq2bq/hergy/internal/i18n"
	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func (w *turnWatcher) claimInbox() error {
	lock, err := turnfile.TryWatchInbox(w.inbox)
	if err == nil {
		w.inboxLock = lock
	}
	return err
}

func (w *turnWatcher) closeInbox() {
	if w.inboxLock != nil {
		_ = w.inboxLock.Close()
		w.inboxLock = nil
	}
}

func (w *turnWatcher) retryInbox() { w.inboxRetry = w.clock().Add(time.Second) }

func (w *turnWatcher) resumeInbox() error {
	w.inboxRetry = time.Time{}
	if w.inbox == "" || w.inboxLock != nil {
		return nil
	}
	if err := w.claimInbox(); err != nil {
		w.retryInbox()
		return err
	}
	if w.inboxLock == nil {
		w.retryInbox()
		return nil
	}
	// The previous reader may have saved a terminal receipt since this
	// watcher last loaded the checkpoint.
	if err := w.load(); err != nil {
		w.closeInbox()
		w.retryInbox()
		return err
	}
	return nil
}

// takeInbox runs under the recipient's name lock, before any input effects.
func (w *turnWatcher) takeInbox() error {
	items, err := turnfile.ReadInbox(w.inbox)
	if err != nil {
		fmt.Fprint(w.out, i18n.Tf("turns.read_error", "inbox", err.Error()))
		w.retryInbox()
	}
	w.inboxItems = items
	w.inboxDirty = w.watch.Instance().ReceiveTeamMessages(inboxMessages(items)) || w.inboxDirty
	if w.inboxDirty {
		if err := w.watch.Save(w.team.String()); err != nil {
			w.retryInbox()
			return err
		}
		w.inboxDirty = false
	}
	w.finishInbox()
	return nil
}

func inboxMessages(items []turnfile.InboxItem) []turntaking.TeamMessage {
	messages := make([]turntaking.TeamMessage, len(items))
	for i, item := range items {
		messages[i] = item.Message
	}
	return messages
}

func (w *turnWatcher) finishInbox() {
	for _, removal := range w.watch.Instance().InboxRemovals(inboxMessages(w.inboxItems)) {
		item := w.inboxItems[removal.Index]
		if removal.RecipientLeft {
			fmt.Fprintln(w.out, item.Message.Text)
			fmt.Fprint(w.out, i18n.Tf("turns.to_human_undelivered", item.Message.Address, item.Message.Recipient.Name,
				i18n.T("error.team_tell_recipient_left")))
		}
		if err := item.Remove(); err != nil {
			fmt.Fprint(w.out, i18n.Tf("turns.save_error", err.Error()))
			w.retryInbox()
		} else {
			w.inboxItems[removal.Index] = turnfile.InboxItem{}
		}
	}
	w.inboxItems = slices.DeleteFunc(w.inboxItems, func(item turnfile.InboxItem) bool { return item == (turnfile.InboxItem{}) })
}
