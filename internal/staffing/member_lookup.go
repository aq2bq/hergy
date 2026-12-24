package staffing

// FindMemberStart finds the first matching start by its full or short name.
func FindMemberStart(starts []MemberStart, name string) (*MemberStart, bool) {
	for i := range starts {
		if starts[i].Name.String() == name || starts[i].Short.String() == name {
			return &starts[i], true
		}
	}
	return nil, false
}

// WorkerNameCollision finds the first current worker whose name a start reuses.
func (l *Launch) WorkerNameCollision(starts []MemberStart) (string, bool) {
	for _, worker := range l.Hires() {
		for _, member := range starts {
			if worker.Name == member.Name.String() {
				return worker.Name, true
			}
		}
	}
	return "", false
}
