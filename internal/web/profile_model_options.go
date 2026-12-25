package web

import (
	"net/http"
	"sync"
	"time"

	"github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

const profileModelTTL = 5 * time.Minute

type profileModelOptions struct {
	agentcli.ProfileChoices
	Unavailable bool `json:"unavailable,omitempty"`
}

type profileModelLookup struct {
	read    func() (agentcli.ProfileChoices, error)
	mu      sync.Mutex
	option  profileModelOptions
	expires time.Time
	pending *profileModelRead
}

type profileModelRead struct {
	done   chan struct{}
	option profileModelOptions
}

func (m *profileModelLookup) options() profileModelOptions {
	m.mu.Lock()
	if time.Now().Before(m.expires) {
		option := m.option
		m.mu.Unlock()
		return option
	}
	if pending := m.pending; pending != nil {
		m.mu.Unlock()
		<-pending.done
		return pending.option
	}
	pending := &profileModelRead{done: make(chan struct{})}
	m.pending = pending
	m.mu.Unlock()

	choices, err := m.read()
	pending.option = profileModelOptions{ProfileChoices: choices, Unavailable: err != nil}
	m.mu.Lock()
	if err == nil && (len(choices.Models) > 0 || len(choices.Efforts) > 0) {
		m.option = pending.option
		m.expires = time.Now().Add(profileModelTTL)
	}
	m.pending = nil
	close(pending.done)
	m.mu.Unlock()
	return pending.option
}

func profileModelReaders() map[string]*profileModelLookup {
	readers := make(map[string]*profileModelLookup)
	for _, kind := range agentcli.KindChoices() {
		driver := agentcli.Lookup(agentkind.FromProfile(kind.Name))
		readers[kind.Name] = &profileModelLookup{read: driver.ProfileChoices}
	}
	return readers
}

func (s *Server) profileModelOptions(w http.ResponseWriter, r *http.Request) {
	options := profileModelOptions{}
	if model := s.profileModels[r.PathValue("agent")]; model != nil {
		options = model.options()
	}
	writeJSON(w, http.StatusOK, options)
}
