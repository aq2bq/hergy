package ops

import staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

func oldDocs(receipt staffingfile.Receipt) map[string]string {
	return staffingfile.ToReceipt(receipt).DocumentTexts()
}
