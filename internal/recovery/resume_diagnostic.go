package recovery

import "regexp"

// ResumeDiagnostic is a reason a command cannot be restored by Rex.
type ResumeDiagnostic string

// ResumeRecord supplies the trust observation for a reported command.
type ResumeRecord struct {
	Chosen, Trusted bool
	Reason          string
}

// ResumeRecords keeps the resume records in the order Rex reported them.
type ResumeRecords []ResumeRecord

var diagnosticCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// Diagnostic takes the first chosen untrusted record. Only reason codes may
// be shown to the user.
func (records ResumeRecords) Diagnostic() ResumeDiagnostic {
	for _, record := range records {
		if record.Chosen && !record.Trusted {
			if diagnosticCode.MatchString(record.Reason) {
				return ResumeDiagnostic(record.Reason)
			}
			return "untrusted"
		}
	}
	return ""
}

// ResumeInstallation describes the observed state of the managed rules.
type ResumeInstallation string

// These installation states can explain a managed command mismatch.
const (
	RulesMissing  ResumeInstallation = "missing"
	RulesBroken   ResumeInstallation = "broken"
	RulesOutdated ResumeInstallation = "outdated"
	RulesUnloaded ResumeInstallation = "unloaded"
)

// ResumeCheck compares the local rule decision to the server's observation.
type ResumeCheck struct {
	File, Server       ResumeDiagnostic
	Flags              []string
	Uncertain, Managed bool
}

// Warning reports which observation explains a resume failure.
func (c ResumeCheck) Warning(incomplete bool, install ResumeInstallation) (ResumeDiagnostic, []string) {
	switch {
	case incomplete:
		return "config_incomplete", nil
	case c.Uncertain || c.File == "":
		return c.Server, nil
	case c.Managed && (c.File == "no_rule" || c.File == "flag_not_listed"):
		switch install {
		case RulesMissing:
			return "rules_missing", c.Flags
		case RulesBroken:
			return "rules_broken", c.Flags
		case RulesOutdated:
			return "rules_outdated", c.Flags
		case RulesUnloaded:
			return "rules_unloaded", c.Flags
		}
	}
	return c.File, c.Flags
}
