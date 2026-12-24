package statefile_test

import (
	"path/filepath"
	"time"

	"github.com/aq2bq/hergy/internal/turntaking"
	turnfile "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func turnAtomicWrites(stateDir string) []atomicWriteCase {
	const team = "demo"
	const noteFile = "123000000000-recipient.json"
	at := time.Unix(123, 0).UTC()
	path := filepath.Join(stateDir, "turns", team+".json")
	return []atomicWriteCase{
		{
			name: "turns model", caller: "turntaking/statefile.writeTurns", path: path, prefix: ".turns-",
			write: func() error {
				return turnfile.Write(turnfile.Path(stateDir, team), team, turntaking.NewTeam("launch"))
			},
		},
		{
			name: "turns legacy", caller: "turntaking/statefile.writeTurns", path: path, prefix: ".turns-",
			write: func() error {
				return turnfile.WriteLegacy(turnfile.Path(stateDir, team), &turnfile.LegacyState{Team: team, Holder: "human"})
			},
		},
		{
			name: "tell note", path: filepath.Join(stateDir, "turns", team+".tells", noteFile),
			prefix: ".note-", keepsTemp: true,
			write: func() error {
				return turnfile.WriteTell(turnfile.TellDir(stateDir, team), turnfile.Tell{To: "recipient", At: at})
			},
		},
		{
			name: "hook signal", path: filepath.Join(stateDir, "turns", team+".signals", noteFile),
			prefix: ".note-", keepsTemp: true,
			write: func() error {
				return turnfile.WriteSignal(turnfile.SignalDir(stateDir, team), turnfile.Signal{Member: "recipient", At: at})
			},
		},
	}
}
