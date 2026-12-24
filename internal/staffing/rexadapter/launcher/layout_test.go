package launcher

import (
	"errors"
	"testing"
)

func TestWatcherStripSharesAvailableRows(t *testing.T) {
	unavailable := errors.New("rows unavailable")
	for _, tc := range []struct {
		rows int
		err  error
		want float64
	}{
		{24, nil, 19.0 / 24},
		{10, nil, 0.85},
		{24, unavailable, 0.85},
		{11, nil, 6.0 / 11},
	} {
		if got := membersShare(tc.rows, tc.err); got != tc.want {
			t.Errorf("share(%d, %v) = %v, want %v", tc.rows, tc.err, got, tc.want)
		}
	}
	for _, tc := range []struct {
		rows, tab int
		want      float64
	}{
		{6, 24, 2.0 / 24},
		{4, 24, 0},
		{3, 24, 0},
		{6, 0, 0},
		{6, -5, 0},
	} {
		if got := stripMove(tc.rows, tc.tab); got != tc.want {
			t.Errorf("move(%d, %d) = %v, want %v", tc.rows, tc.tab, got, tc.want)
		}
	}
}
