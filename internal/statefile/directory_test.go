package statefile

import "testing"

func TestDefaultDirFollowsXDGStateHome(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/hergy-state")
	dir, err := DefaultDir()
	if err != nil {
		t.Fatalf("DefaultDir: %v", err)
	}
	if want := "/tmp/hergy-state/hergy"; dir != want {
		t.Fatalf("DefaultDir = %q, want %q", dir, want)
	}
}
