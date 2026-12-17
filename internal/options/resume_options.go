package options

import (
	"strings"

	"github.com/aq2bq/hergy/internal/i18n"
)

// ResumeOverride is an unresolved member selection. An empty ID selects a fresh
// conversation. The team operation resolves the member against its definition.
type ResumeOverride struct {
	Member string
	ID     string
}

func (o ResumeOverride) flag() string {
	if o.ID == "" {
		return "fresh"
	}
	return "resume-from"
}

// Args passes the selection unchanged to another hergy up invocation.
func (o ResumeOverride) Args() []string {
	value := o.Member
	if o.ID != "" {
		value += "=" + o.ID
	}
	return []string{"--" + o.flag(), value}
}

func setResumeFrom(o *Options, value string) error {
	member, id, ok := strings.Cut(value, "=")
	member, id = strings.TrimSpace(member), strings.TrimSpace(id)
	if !ok || member == "" || id == "" {
		return i18n.Errorf("error.flag_needs_value", "resume-from")
	}
	o.ResumeOverrides = append(o.ResumeOverrides, ResumeOverride{Member: member, ID: id})
	return nil
}

func setFresh(o *Options, value string) error {
	member := strings.TrimSpace(value)
	if member == "" {
		return i18n.Errorf("error.flag_needs_value", "fresh")
	}
	o.ResumeOverrides = append(o.ResumeOverrides, ResumeOverride{Member: member})
	return nil
}
