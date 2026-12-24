package options

import (
	"strings"

	"github.com/aq2bq/hergy/internal/staffing/startrequest"
)

func readResumeFrom(value string) (flagValue, error) {
	member, id, ok := strings.Cut(value, "=")
	member, id = strings.TrimSpace(member), strings.TrimSpace(id)
	if !ok || member == "" || id == "" {
		return flagValue{}, problem("error.flag_needs_value", "resume-from")
	}
	return flagValue{resume: startrequest.ResumeOverride{Member: member, ID: id}}, nil
}

func readFresh(value string) (flagValue, error) {
	member := strings.TrimSpace(value)
	if member == "" {
		return flagValue{}, problem("error.flag_needs_value", "fresh")
	}
	return flagValue{resume: startrequest.ResumeOverride{Member: member}}, nil
}
