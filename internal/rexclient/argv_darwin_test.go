package rexclient

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestDarwinArgsKeepEmptyAndSpacedValuesAndStopBeforeEnvironment(t *testing.T) {
	raw := binary.NativeEndian.AppendUint32(nil, 4)
	raw = append(raw, "/path/tool\x00\x00tool\x00--flag\x00two words\x00\x00TOKEN=secret\x00"...)
	got, err := darwinArgv(raw)
	if err != nil || !slices.Equal(got, []string{"tool", "--flag", "two words", ""}) {
		t.Fatalf("process argv boundaries = %q, %v", got, err)
	}
}
