package statefile

import "github.com/aq2bq/hergy/internal/staffing"

const (
	startupComplete       = "complete"
	startupPartial        = "partial"
	startupCancelled      = "cancelled"
	receiptConfirmed      = "confirmed"
	receiptUnconfirmed    = "unconfirmed"
	receiptRefused        = "refused"
	replacingPane         = 1
	cleanupPending        = 2
	replaced              = 3
	startingAfterPaneLoss = 4
)

func saveStartupResult(result staffing.StartupResult) string {
	switch result {
	case staffing.StartupComplete:
		return startupComplete
	case staffing.StartupPartial:
		return startupPartial
	case staffing.StartupCancelled:
		return startupCancelled
	default:
		return string(result)
	}
}

func readStartupResult(saved string) staffing.StartupResult {
	switch saved {
	case startupComplete:
		return staffing.StartupComplete
	case startupPartial:
		return staffing.StartupPartial
	case startupCancelled:
		return staffing.StartupCancelled
	default:
		return staffing.StartupResult(saved)
	}
}

func saveReceiptResult(result staffing.ReceiptResult) string {
	switch result {
	case staffing.ReceiptConfirmed:
		return receiptConfirmed
	case staffing.ReceiptUnconfirmed:
		return receiptUnconfirmed
	case staffing.ReceiptRefused:
		return receiptRefused
	default:
		return string(result)
	}
}

func readReceiptResult(saved string) staffing.ReceiptResult {
	switch saved {
	case receiptConfirmed:
		return staffing.ReceiptConfirmed
	case receiptUnconfirmed:
		return staffing.ReceiptUnconfirmed
	case receiptRefused:
		return staffing.ReceiptRefused
	default:
		return staffing.ReceiptResult(saved)
	}
}

// The saved stage numbers are fixed independently of the domain's enum order.
func saveReplacementStage(stage staffing.ReplacementStage) uint8 {
	switch stage {
	case staffing.ReplacingPane:
		return replacingPane
	case staffing.CleanupPending:
		return cleanupPending
	case staffing.Replaced:
		return replaced
	case staffing.StartingAfterPaneLoss:
		return startingAfterPaneLoss
	default:
		return uint8(stage)
	}
}

func readReplacementStage(saved uint8) staffing.ReplacementStage {
	switch saved {
	case replacingPane:
		return staffing.ReplacingPane
	case cleanupPending:
		return staffing.CleanupPending
	case replaced:
		return staffing.Replaced
	case startingAfterPaneLoss:
		return staffing.StartingAfterPaneLoss
	default:
		return staffing.ReplacementStage(saved)
	}
}
