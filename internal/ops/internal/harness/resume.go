package harness

var resumeArgument = map[string]string{
	"claude":   "--resume",
	"codex":    "resume",
	"opencode": "--session",
}

// SupportsResume reports whether kind accepts a native session selector.
func SupportsResume(kind string) bool {
	_, supported := resumeArgument[kind]
	return supported
}

// ResumeArgs returns the arguments to prepend for a native session, or nil
// if kind does not support resume.
func ResumeArgs(kind, id string) []string {
	if arg, supported := resumeArgument[kind]; supported {
		return []string{arg, id}
	}
	return nil
}
