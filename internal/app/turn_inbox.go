package app

import (
	"fmt"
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
	for _, item := range items {
		if w.watch.Instance().ReceiveTeamMessage(item.Message) ||
			w.watch.Instance().TeamMessageState(item.Message) == turntaking.InboxFinished {
			w.inboxDirty = true
		}
	}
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

func (w *turnWatcher) finishInbox() {
	waiting := w.inboxItems[:0]
	for _, item := range w.inboxItems {
		switch w.watch.Instance().TeamMessageState(item.Message) {
		case turntaking.InboxStale:
			if item.Message.Recipient.Launch == w.generation {
				fmt.Fprintln(w.out, item.Message.Text)
				fmt.Fprint(w.out, i18n.Tf("turns.to_human_undelivered", item.Message.Address, item.Message.Recipient.Name,
					i18n.T("error.team_tell_recipient_left")))
			}
			fallthrough
		case turntaking.InboxFinished:
			if err := item.Remove(); err != nil {
				fmt.Fprint(w.out, i18n.Tf("turns.save_error", err.Error()))
				w.retryInbox()
				waiting = append(waiting, item)
			}
		default:
			waiting = append(waiting, item)
		}
	}
	w.inboxItems = waiting
}
