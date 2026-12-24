package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	harness "github.com/aq2bq/hergy/internal/agentcli"
	"github.com/aq2bq/hergy/internal/rexclient/rexrules"
)

func TestManagedRexLuaGolden(t *testing.T) {
	here := harness.Here{Bin: "/fixture/bin/hergy", StateDir: "/fixture/state/hergy"}
	got := rexrules.Lua(managedRexRuleSet(here))
	want, err := os.ReadFile(filepath.Join("testdata", "hergy.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("managed hergy.lua differs from snapshot\ngot:\n%s\nwant:\n%s", got, want)
	}
}
