package staffing

import "github.com/aq2bq/hergy/internal/domain/name"

// DownRecordScope determines which registration protects the watch records.
type DownRecordScope uint8

// These scopes distinguish legacy, unregistered, and registered cleanup.
const (
	LegacyDownRecords DownRecordScope = iota
	UnregisteredDownRecords
	RegisteredDownRecords
)

// DownRecords identifies the registration to check before removing turn and
// recovery records. Older names that cannot be registered have no such check.
func (l *Launch) DownRecords(observedName string) (DownRecordScope, name.InstanceName) {
	if l != nil && l.Ref() != "" {
		return RegisteredDownRecords, l.Name()
	}
	teamInstance, err := name.ParseInstanceName(observedName)
	if err != nil {
		return LegacyDownRecords, name.InstanceName{}
	}
	return UnregisteredDownRecords, teamInstance
}
