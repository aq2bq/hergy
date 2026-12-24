// Package rexadapter turns Rex reads into Recovery observations.
package rexadapter

import (
	"regexp"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
	"github.com/aq2bq/hergy/internal/staffing"
)

type resumeRecord struct {
	Chosen, Trusted bool
	Command         []string
	Reason          string `json:"untrusted_reason"`
}

func readResumeRecords(read func(string, any) error) ([]resumeRecord, error) {
	var result struct{ Records []resumeRecord }
	err := read("program_resume_records", &result)
	return result.Records, err
}

// ChosenConversation supplies the Rex observation for Staffing's selection.
func ChosenConversation(read func(string, any) error, kind agentkind.Kind) staffing.ResumeObservation {
	records, err := readResumeRecords(read)
	if err != nil {
		return staffing.ResumeObservation{ReadError: err}
	}
	driver := agentcli.Lookup(kind)
	for _, record := range records {
		if record.Chosen {
			if id := driver.ReportedSession(record.Command); id != "" {
				return staffing.ResumeObservation{Chosen: staffing.ConversationRef(id)}
			}
		}
	}
	return staffing.ResumeObservation{}
}

var rexReason = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ResumeReason returns the diagnostic Rex gives for its chosen record.
func ResumeReason(read func(string, any) error) rexrules.Reason {
	records, err := readResumeRecords(read)
	if err != nil {
		return ""
	}
	for _, record := range records {
		if record.Chosen && !record.Trusted {
			if rexReason.MatchString(record.Reason) {
				return rexrules.Reason(record.Reason)
			}
			return "untrusted"
		}
	}
	return ""
}
