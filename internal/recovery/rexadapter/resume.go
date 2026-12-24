// Package rexadapter turns Rex reads into Recovery observations.
package rexadapter

import (
	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
	"github.com/aq2bq/hergy/internal/recovery"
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

// ResumeReason returns the diagnostic for Rex's chosen records.
func ResumeReason(read func(string, any) error) rexrules.Reason {
	records, err := readResumeRecords(read)
	if err != nil {
		return ""
	}
	facts := make(recovery.ResumeRecords, 0, len(records))
	for _, record := range records {
		facts = append(facts, recovery.ResumeRecord{Chosen: record.Chosen, Trusted: record.Trusted, Reason: record.Reason})
	}
	return rexrules.Reason(facts.Diagnostic())
}
