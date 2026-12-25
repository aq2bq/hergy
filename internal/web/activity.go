package web

import (
	"context"

	"github.com/aq2bq/hergy/internal/display"
)

// The activity screen's answer (spec-activity 3). The screen draws every row,
// every sentence in it and every count from these shapes, and it writes no time
// and no length of its own: the reading behind them is internal/app's, which is
// the only layer that touches Rex and gy (6 A1, V1).

// Activity is how the screen reads the teams running in this project. The
// reading is handed in, so the screen and its tests do not start Rex: hergy
// serve builds one in internal/app and hands it to New.
type Activity interface {
	// List is GET /api/activity: the running teams, in the order of
	// activity.Sort, and the band's two numbers.
	List(ctx context.Context) display.ActivityList
	// Board supplies the same reading in Activity card order.
	Board(ctx context.Context) display.ActivityList
	// One is GET /api/activity/{team}: one team's opened part. ok is false for
	// a team that is not running, which the handler answers as a 404.
	One(ctx context.Context, name string) (display.ActivityDoc, bool)
	// StopTargets is what stopping one team closes, as the stop itself closes it:
	// the member names and the number of worker panes (r-ccf8, ac-ddb6). ok is
	// false for a team that is not running.
	StopTargets(name string) (members []string, workers int, ok bool)
}

// noActivity is the reading of a server built without one: nothing is running
// and nothing is wrong, so the screen says there is no team running (2.7). It is
// what a test that is not about the activity gets, and it is the same answer as
// a Rex that reports no team.
type noActivity struct{}

func (noActivity) List(_ context.Context) display.ActivityList {
	return display.ActivityList{Items: []display.ActivityItem{}, Rex: display.ActivityNote{OK: true}}
}

func (a noActivity) Board(ctx context.Context) display.ActivityList { return a.List(ctx) }

func (noActivity) One(context.Context, string) (display.ActivityDoc, bool) {
	return display.ActivityDoc{}, false
}

func (noActivity) StopTargets(string) ([]string, int, bool) { return nil, 0, false }
