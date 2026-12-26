// Package startrequest holds the start selection shared by the parser and team instance operation.
package startrequest

import (
	"github.com/aq2bq/hergy/internal/domain/name"
	"github.com/aq2bq/hergy/internal/domain/place"
)

// Request describes which team instance to start and how to start its members.
type Request struct {
	Template         name.TemplateName
	Name             string
	Parent           name.InstanceName
	Destination      place.StartDestination
	Dry              bool
	Resume           bool
	ResumeOverrides  []ResumeOverride
	Timeout          int
	TimeoutSpecified bool
}

// ResumeOverride selects a member's conversation. An empty ID starts a fresh one.
type ResumeOverride struct {
	Member string
	ID     string
}

// Flag is the option that supplied the selection.
func (o ResumeOverride) Flag() string {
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
	return []string{"--" + o.Flag(), value}
}
