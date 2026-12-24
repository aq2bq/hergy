package source

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/document"
)

func TestDependenciesIncludePathsThatDidNotExist(t *testing.T) {
	role := document.Doc{Path: filepath.Join(t.TempDir(), "role.yaml")}
	trace := Track(Disk{})
	if trace.IsFile(role) || !trace.Current(make(FileChecks)) {
		t.Fatal("an unchanged missing role should be reusable")
	}
	if err := os.WriteFile(role.Path, []byte("new role\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if trace.Current(make(FileChecks)) {
		t.Fatal("creating a previously missing file did not invalidate the build")
	}
}
