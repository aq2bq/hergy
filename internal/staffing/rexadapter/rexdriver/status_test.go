package rexdriver

import (
	"testing"

	"github.com/aq2bq/hergy/internal/rexclient"
)

func TestRexProgramStatusOrder(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  int
	}{
		{"blocked", 4},
		{"working", 3},
		{"error", 2},
		{"idle", 1},
		{"done", 1},
		{"future", 0},
		{"", 0},
	} {
		if got := rank(rexclient.ParseStatus(tc.state)); got != tc.want {
			t.Errorf("rank(%q) = %d, want %d", tc.state, got, tc.want)
		}
	}
}
