package statefile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aq2bq/hergy/internal/staffing"
)

func startRelationRun(t *testing.T, store Store, raw string) staffing.Run {
	t.Helper()
	gen, err := store.Begin(testName(t, raw), testLaunch(t))
	if err != nil {
		t.Fatal(err)
	}
	return staffing.Run{Instance: raw, Launch: gen}
}

func relationFile(t *testing.T, store Store) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.RelationsPath())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestRelationsInvalidateAndPrunePreviousGeneration(t *testing.T) {
	for _, oldDown := range []bool{false, true} {
		label := "restart"
		if oldDown {
			label = "v0.18.2 down then restart"
		}
		t.Run(label, func(t *testing.T) {
			store := At(filepath.Join(t.TempDir(), "teams"))
			studio := startRelationRun(t, store, "studio")
			audit := startRelationRun(t, store, "audit")
			if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: studio, B: audit}); err != nil {
				t.Fatal(err)
			}
			before := relationFile(t, store)
			if oldDown {
				// v0.18.2 Finish removes the matching registration and leaves relations.json alone.
				if err := store.EndGeneration(testName(t, "studio"), studio.Launch); err != nil {
					t.Fatal(err)
				}
				if active, err := store.Relations(); err != nil || len(active.Of(audit)) != 0 {
					t.Fatalf("relations after old down = %v, %v", active.All(), err)
				}
			}
			restarted := startRelationRun(t, store, "studio")
			active, err := store.Relations()
			if err != nil || len(active.All()) != 0 || !bytes.Equal(before, relationFile(t, store)) {
				t.Fatalf("relations after restart = %v, %v", active.All(), err)
			}
			if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: studio, B: audit}); err == nil {
				t.Fatal("stale observation could link the previous launch")
			}
			if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: restarted, B: audit}); err != nil {
				t.Fatal(err)
			}
			if raw := relationFile(t, store); bytes.Contains(raw, []byte(studio.Launch)) {
				t.Fatalf("stale row remains on disk: %s", raw)
			}
		})
	}
}

func TestFinishRetiresRelations(t *testing.T) {
	store := At(filepath.Join(t.TempDir(), "teams"))
	studio := startRelationRun(t, store, "studio")
	audit := startRelationRun(t, store, "audit")
	design := startRelationRun(t, store, "design")
	for _, rel := range []staffing.Relation{
		{Kind: staffing.ParentChild, A: studio, B: audit},
		{Kind: staffing.Pair, A: audit, B: design},
	} {
		if err := store.Link(rel); err != nil {
			t.Fatal(err)
		}
	}
	name := testName(t, studio.Instance)
	reg := requireState(t, store, name)
	outcome, _ := reg.Staffing().PlanDown().CheckClosed(nil, time.Time{}, time.Time{})
	if result, err := store.Finish(name, studio.Launch, outcome, func() error { return nil }); err != nil || result.RelationErr != nil {
		t.Fatalf("finish: %+v, %v", result, err)
	}
	active, err := store.Relations()
	if err != nil || len(active.Of(audit)) != 1 || len(active.Of(studio)) != 0 {
		t.Fatalf("relations after finish = %v, %v", active.All(), err)
	}
	if raw := relationFile(t, store); bytes.Contains(raw, []byte(studio.Launch)) {
		t.Fatalf("retired row remains on disk: %s", raw)
	}
	for _, live := range []staffing.Run{audit, design} {
		if got := requireState(t, store, testName(t, live.Instance)).Run(); got != live {
			t.Fatalf("finish changed the surviving launch: %v", got)
		}
	}
}

func TestRelationsLeaveUnreadableFilesUntouched(t *testing.T) {
	for _, damaged := range []string{"registration", "relations"} {
		t.Run(damaged, func(t *testing.T) {
			store := At(filepath.Join(t.TempDir(), "teams"))
			studio := startRelationRun(t, store, "studio")
			audit := startRelationRun(t, store, "audit")
			design := startRelationRun(t, store, "design")
			link := staffing.Relation{Kind: staffing.Pair, A: studio, B: audit}
			if err := store.Link(link); err != nil {
				t.Fatal(err)
			}
			path := store.RelationsPath()
			if damaged == "registration" {
				path = store.Path(testName(t, "audit"))
				// Even when A is missing, an unreadable B is an error.
				if err := store.End(testName(t, "studio")); err != nil {
					t.Fatal(err)
				}
			}
			broken := []byte("{")
			if err := os.WriteFile(path, broken, 0o600); err != nil {
				t.Fatal(err)
			}
			before := relationFile(t, store)
			if _, err := store.Relations(); err == nil {
				t.Fatal("read accepted an unreadable file")
			}
			if err := store.Link(staffing.Relation{Kind: staffing.Pair, A: audit, B: design}); err == nil {
				t.Fatal("write accepted an unreadable file")
			}
			if !bytes.Equal(before, relationFile(t, store)) {
				t.Fatal("relation file changed after a failed read")
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(broken, after) {
				t.Fatalf("damaged file changed: %q, %v", after, err)
			}
		})
	}
}

func TestRelationConcurrentProcesses(t *testing.T) {
	if dir := os.Getenv("HERGY_TEST_RELATION_PROCESS"); dir != "" {
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		store := At(dir)
		a := requireState(t, store, testName(t, "studio")).Run()
		b := requireState(t, store, testName(t, os.Getenv("HERGY_TEST_RELATION_PEER"))).Run()
		err := store.Link(staffing.Relation{Kind: staffing.Pair, A: a, B: b})
		if err == nil {
			os.Exit(0)
		}
		var refusal staffing.LinkRefusal
		if errors.As(err, &refusal) && refusal.Reason == staffing.RelationLimit {
			os.Exit(10)
		}
		t.Fatal(err)
	}

	store := At(filepath.Join(t.TempDir(), "teams"))
	studio := startRelationRun(t, store, "studio")
	for _, peer := range []string{"audit", "watch"} {
		startRelationRun(t, store, peer)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close(); _ = writer.Close() }()
	var processes []*exec.Cmd
	var logs [2]bytes.Buffer
	for i, peer := range []string{"audit", "watch"} {
		process := exec.Command(os.Args[0], "-test.run=^TestRelationConcurrentProcesses$")
		process.Env = append(os.Environ(), "HERGY_TEST_RELATION_PROCESS="+store.dir, "HERGY_TEST_RELATION_PEER="+peer)
		process.Stdin, process.Stdout, process.Stderr = reader, &logs[i], &logs[i]
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = process.Process.Kill(); _ = process.Wait() })
		processes = append(processes, process)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	var successes, refused int
	for i, process := range processes {
		switch err := process.Wait(); err {
		case nil:
			successes++
		default:
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 10 {
				refused++
			} else {
				t.Errorf("process %d: %v\n%s", i, err, logs[i].String())
			}
		}
	}
	active, err := store.Relations()
	if successes != 1 || refused != 1 || err != nil || len(active.Of(studio)) != 1 {
		t.Fatalf("successes=%d refusals=%d relations=%v err=%v", successes, refused, active.All(), err)
	}
}

func TestRelationsWriterCleansTempAfterRenameFailure(t *testing.T) {
	store := At(filepath.Join(t.TempDir(), "teams"))
	if err := os.Mkdir(store.RelationsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	var failure *os.LinkError
	err := store.writeRelations(nil)
	if !errors.As(err, &failure) || failure.Op != "rename" || failure.New != store.RelationsPath() {
		t.Fatalf("expected failed rename, got %v", err)
	}
	if matches, err := filepath.Match(filepath.Join(filepath.Dir(store.dir), ".relations-*"), failure.Old); err != nil || !matches {
		t.Fatalf("temporary path = %q, %v", failure.Old, err)
	}
	if _, err := os.Stat(failure.Old); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary file left after failed rename: %v", err)
	}
}

func TestLinkParentForStartupRequiresTheReservedChild(t *testing.T) {
	store := At(filepath.Join(t.TempDir(), "teams"))
	parent := startRelationRun(t, store, "studio")
	childName := testName(t, "audit")
	gen, err := store.Reserve(childName, testLaunch(t), "", staffing.LaunchDown{})
	if err != nil {
		t.Fatal(err)
	}
	child := staffing.Run{Instance: childName.String(), Launch: gen}
	relation := staffing.Relation{Kind: staffing.ParentChild, A: parent, B: child}
	if err := store.Link(relation); err == nil {
		t.Fatal("ordinary link accepted a reservation")
	}
	if err := store.LinkParentForStartup(child, parent); err == nil {
		t.Fatal("startup link accepted a reserved parent")
	}
	if err := store.LinkParentForStartup(parent, child); err != nil {
		t.Fatal(err)
	}
	relations, err := store.Relations()
	if got, linked := relations.Between(parent, child); err != nil || !linked || got != relation {
		t.Fatalf("relation during startup = %+v, %t, %v", got, linked, err)
	}
	if err := store.RetireStartupRelations(childName, gen); err != nil {
		t.Fatal(err)
	}
	if raw := relationFile(t, store); string(raw) != "[]\n" {
		t.Fatalf("failed startup left relation rows: %s", raw)
	}
	if err := store.Publish(childName, gen); err != nil {
		t.Fatal(err)
	}
	if err := store.LinkParentForStartup(parent, child); err == nil {
		t.Fatal("startup link accepted a published child")
	}
}
