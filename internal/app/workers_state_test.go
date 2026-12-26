package app

import (
	"os"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
	domainplace "github.com/aq2bq/hergy/internal/domain/place"
	staffingfile "github.com/aq2bq/hergy/internal/staffing/statefile"

	"github.com/aq2bq/hergy/internal/app/teststate"
)

func TestWorkerMetadataDoesNotTrustUnreadableState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	project, _ := domainplace.NewProject(t.TempDir())
	name, _ := domainname.ParseInstanceName("demo")
	if err := teststate.Write(teststate.Instance{Name: "demo", Template: "demo", Project: project.String()}); err != nil {
		t.Fatal(err)
	}
	store, err := staffingfile.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(name), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	state, _, _ := store.Read(name)
	if hirers, names := hirersIn(state.Staffing()); len(hirers) != 0 || len(names) != 0 {
		t.Fatalf("unreadable run supplied metadata: %v %v", hirers, names)
	}
	if _, known := staffingfile.InstanceStartedAt(project, "demo"); known {
		t.Fatal("unreadable run supplied a start time")
	}
	if _, known := staffingfile.WorkerHiredAt(project, "demo", "demo-scroll"); known {
		t.Fatal("unreadable run supplied a hire time")
	}
}
