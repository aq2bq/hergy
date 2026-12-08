package protocol

// SeenSession is the native session reference reported by Herdr. It is not
// yet a session belonging to a Hergy run.
type SeenSession struct{ source, agent, kind, value string }

func sessionFrom(raw any) SeenSession {
	object, _ := raw.(map[string]any)
	source, _ := object["source"].(string)
	agent, _ := object["agent"].(string)
	kind, _ := object["kind"].(string)
	value, _ := object["value"].(string)
	return SeenSession{source, agent, kind, value}
}

// Parts returns the fields in Herdr's reference, including any empty fields.
func (s SeenSession) Parts() (source, agent, kind, value string) {
	return s.source, s.agent, s.kind, s.value
}
