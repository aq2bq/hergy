package protocol

import "github.com/aq2bq/hergy/internal/ops/internal/terminal"

// SeenSession is a native session reference observed by herdr.
type SeenSession = terminal.SeenSession

func sessionFrom(raw any) SeenSession {
	object, _ := raw.(map[string]any)
	source, _ := object["source"].(string)
	agent, _ := object["agent"].(string)
	kind, _ := object["kind"].(string)
	value, _ := object["value"].(string)
	return terminal.ObserveSession(source, agent, kind, value)
}
