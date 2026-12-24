package statefile_test

import (
	"path/filepath"

	"github.com/aq2bq/hergy/internal/display/status/screenlog"
	"github.com/aq2bq/hergy/internal/recovery"
	recoveryfile "github.com/aq2bq/hergy/internal/recovery/statefile"
)

func recoveryAtomicWrites(stateDir string) []atomicWriteCase {
	return []atomicWriteCase{
		{
			name:   "recovery",
			caller: "recovery/statefile.Save",
			path:   filepath.Join(stateDir, "recovery", "demo.json"),
			prefix: ".recovery-",
			write: func() error {
				return recoveryfile.Save(recoveryfile.Path(stateDir, "demo"), recovery.Record{
					Generation: "generation", Instance: "instance",
				})
			},
		},
		{
			name:   "screens",
			caller: "display/status/screenlog.Log.Write",
			path:   filepath.Join(stateDir, "screens.json"),
			prefix: "screens.json.",
			write: func() error {
				log, err := screenlog.Open()
				if err != nil {
					return err
				}
				return log.Write(map[string]screenlog.Entry{"demo-lead": {Hash: screenlog.Hash("sample")}})
			},
		},
	}
}
