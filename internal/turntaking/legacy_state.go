package turntaking

import (
	"maps"
	"slices"
	"time"
)

// LegacyState is the old name-keyed wire shape. Roster is supplied by Staffing
// at import and is not part of the turns file.
type LegacyState struct {
	Team          string                     `json:"team"`
	Holder        string                     `json:"holder"`
	Since         time.Time                  `json:"since"`
	From          string                     `json:"from,omitempty"`
	Why           string                     `json:"why,omitempty"`
	Opened        map[string][]LegacyOpening `json:"opened,omitempty"`
	Started       map[string]time.Time       `json:"started,omitempty"`
	Told          map[string]LegacyTell      `json:"told,omitempty"`
	Asked         map[string]LegacyQuestion  `json:"asked,omitempty"`
	Rested        map[string]LegacyRest      `json:"rested,omitempty"`
	Pending       map[string][]LegacyMessage `json:"pending,omitempty"`
	Handed        map[string]int             `json:"handed,omitempty"`
	HandedReports map[string]time.Time       `json:"handed_reports,omitempty"`
	Waiting       map[string]LegacyStop      `json:"waiting,omitempty"`
	Signaled      map[string]time.Time       `json:"signaled,omitempty"`
	Roster        LegacyRoster               `json:"-"`
}

// LegacyOpening is one delivered opening in the v0.17 file.
type LegacyOpening struct {
	By string    `json:"by"`
	At time.Time `json:"at"`
}

// LegacyTell contains the last tell projected for a sender.
type LegacyTell struct {
	At time.Time `json:"at"`
	To string    `json:"to"`
}

// LegacyQuestion is a question already shown to its member.
type LegacyQuestion struct {
	Seq        int       `json:"seq"`
	At         time.Time `json:"at"`
	Text       string    `json:"text"`
	Candidates []string  `json:"candidates"`
	Waiting    []string  `json:"waiting,omitempty"`
}

// LegacyRest is the old reader’s evidence for a possible folded tell.
type LegacyRest struct {
	Seq  int       `json:"seq"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// LegacyMessage keeps a message in the v0.17 box format.
type LegacyMessage struct {
	From   string    `json:"from"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
	Direct bool      `json:"direct,omitempty"`
}

// LegacyStop contains the old reader’s pending stop evidence.
type LegacyStop struct {
	Seq        int       `json:"seq"`
	At         time.Time `json:"at"`
	ReportedAt time.Time `json:"reported_at,omitzero"`
}

// HandoffInference describes how a handoff was identified.
type HandoffInference uint8

// Handoff provenance distinguishes direct records and legacy inference.
const (
	// NoHandoffInference marks a handoff recorded directly by the new watcher.
	NoHandoffInference HandoffInference = iota
	// LegacyHandoffInference preserves a legacy relationship without claiming invocation identity.
	LegacyHandoffInference
)

// Undelivered sets the legacy display after a failed terminal input.
func (st *LegacyState) Undelivered(at time.Time) {
	st.Holder, st.Since, st.Why = "human", at, string(DeliveryUndelivered)
}

// Unanswered records that hergy's question could not be put to name: the ask
// is forgotten, the human holds the turn, and the state says why.
func (st *LegacyState) Unanswered(name string, at time.Time) {
	delete(st.Asked, name)
	st.Holder, st.From, st.Since, st.Why = "human", name, at, string(Unanswered)
}

// Waits is who waits for whose answer, as "a → b" lines: one per pair of
// members with an opening that has not ended. Status and the screens show it.
func (st *LegacyState) Waits() []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(st.Opened)) {
		seen := map[string]bool{}
		for _, o := range st.Opened[name] {
			if o.By != "human" && !seen[o.By] {
				out = append(out, o.By+" → "+name)
				seen[o.By] = true
			}
		}
	}
	return out
}
