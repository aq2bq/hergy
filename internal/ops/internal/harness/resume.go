package harness

var resumeArgument = map[string]string{
	"claude":   "--resume",
	"codex":    "resume",
	"opencode": "--session",
}

// ResumeArgs returns the arguments to prepend for a native session, or nil
// if kind does not support resume.
func ResumeArgs(kind, id string) []string {
	if arg, supported := resumeArgument[kind]; supported {
		return []string{arg, id}
	}
	return nil
}
