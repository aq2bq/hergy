package agentcli

import "context"

// SessionEnvironment carries the profile context used to read a native session
// or transcript.
type SessionEnvironment struct {
	Cwd  string
	Args []string
	Env  map[string]string
}

// Resume binds the native storage check to the arguments that open a session.
type Resume interface {
	Find(context.Context, SessionEnvironment, []string) (map[string]bool, error)
	Args(string) []string
}

type nativeResume struct {
	option string
	find   func(context.Context, SessionEnvironment, []string) (map[string]bool, error)
}

func (r nativeResume) Find(ctx context.Context, start SessionEnvironment, ids []string) (map[string]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return r.find(ctx, start, ids)
}

func (r nativeResume) Args(id string) []string { return []string{r.option, id} }

// Resume reports whether the driver can find and resume native sessions.
func (d Driver) Resume() (Resume, bool) { return d.resume, d.resume != nil }
