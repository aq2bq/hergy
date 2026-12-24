package statefile_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	tt "github.com/aq2bq/hergy/internal/turntaking"
	turnstore "github.com/aq2bq/hergy/internal/turntaking/statefile"
)

func atSecond(n int, kind, member, from, text string) event {
	at := epoch.Add(time.Duration(n) * time.Second)
	return event{At: at, WrittenAt: at, Kind: kind, Member: member, From: from, Text: text}
}

func TestMissingHookStartsAnotherTurn(t *testing.T) {
	for _, scenario := range []string{"A", "B", "C", "D"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t)
			main, model := oldEngine(), f.newEngine()
			do := func(e event) {
				step := f.advance(t, e)
				f.apply(&main, e, step)
				f.apply(&model, e, step)
			}
			dev := model.next.Member(f.refs["dev"].Member)
			do(atSecond(1, "tell", "dev", "lead", "x"))
			x := model.next.Handoffs()[0]
			do(atSecond(3, "working", "dev", "", ""))
			first := dev.Agent().CurrentTurn()
			do(atSecond(6, "idle", "dev", "", ""))
			begin := 9
			if scenario == "D" {
				do(atSecond(18, "pulse", "dev", "", ""))
				if x.State() != tt.ReturnedToOutside || model.next.DisplayTurn().Why != tt.EndUnconfirmed {
					t.Fatal("D: unseen end should return the handoff after grace")
				}
				begin = 21
			}
			var y tt.Handoff
			if scenario != "C" {
				do(atSecond(begin-1, "tell", "dev", "spec", "y"))
				y = model.next.Handoffs()[1]
			}
			do(atSecond(begin, "working", "dev", "", ""))
			second := dev.Agent().CurrentTurn()
			if second == first || first.State() != tt.TurnEndedUnseen {
				t.Fatalf("scenario %s: a new working reading did not end the first turn", scenario)
			}
			if scenario == "B" {
				e := atSecond(12, "delayed turn-done", "dev", "", "result x")
				e.WrittenAt = atSecond(6, "idle", "dev", "", "").At
				do(e)
				if x.Turn() != first || x.Turn().Reply() != "result x" || y.Turn() != second || dev.Question() != nil {
					t.Fatal("B: late hook did not resolve x independently from the current turn")
				}
				list := model.next.RollbackQuestions()
				if len(list) != 1 || list[0].Member != "dev" || list[0].Reply != "result x" ||
					!slices.Equal(list[0].Waiting, []string{"lead"}) {
					t.Fatalf("queued question missing from rollback notice: %v", list)
				}
				var old turnstore.LegacyState
				must(t, json.Unmarshal(model.json(t, f.projection), &old))
				want := []turnstore.LegacyOpening{{By: "lead", At: atSecond(1, "", "", "", "").At}, {By: "spec", At: atSecond(8, "", "", "", "").At}}
				if len(old.Asked) != 0 || len(old.Pending) != 0 || !slices.Equal(old.Opened["dev"], want) {
					t.Fatalf("O1 should carry the original openings only: %+v", old)
				}
			}
			reply := "result y"
			if scenario == "C" {
				reply = "result human"
			}
			do(atSecond(30, "turn-done", "dev", "", reply))
			do(atSecond(31, "idle", "dev", "", ""))
			switch scenario {
			case "A", "C":
				if delta := differences(t, main.json(t, f.projection), model.json(t, f.projection)); len(delta) != 0 {
					t.Fatalf("scenario %s: legacy projection differs: %+v", scenario, delta)
				}
				var a, b turnstore.LegacyState
				must(t, json.Unmarshal(main.json(t, f.projection), &a))
				must(t, json.Unmarshal(model.json(t, f.projection), &b))
				if a.Asked["dev"].Text != reply || b.Asked["dev"].Text != reply ||
					!slices.Equal(a.Asked["dev"].Waiting, b.Asked["dev"].Waiting) {
					t.Fatalf("scenario %s: old and new asked different senders: %+v / %+v", scenario, a.Asked["dev"], b.Asked["dev"])
				}
			case "B":
				if x.Turn() != first || first.Reply() != "result x" || y.Turn() != second || second.Reply() != reply {
					t.Fatal("B: the two replies did not stay with their own requests")
				}
			case "D":
				if x.State() != tt.ReturnedToOutside || y.Turn() != second || second.Reply() != reply {
					t.Fatal("D: x returned outside and must not take y's reply")
				}
			}
		})
	}
}
