package agentkind_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/aq2bq/hergy/internal/domain/agentkind"
)

func TestKindUsesTheSameJSONEncodingAsString(t *testing.T) {
	const name = "custom<agent>"
	var got, want bytes.Buffer
	withKind := json.NewEncoder(&got)
	withString := json.NewEncoder(&want)
	withKind.SetEscapeHTML(false)
	withString.SetEscapeHTML(false)
	if err := withKind.Encode(agentkind.FromProfile(name)); err != nil {
		t.Fatal(err)
	}
	if err := withString.Encode(name); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatalf("kind = %q, string = %q", got.Bytes(), want.Bytes())
	}
	kind := agentkind.FromRecord(name)
	if err := json.Unmarshal([]byte("null"), &kind); err != nil || kind.String() != name {
		t.Fatalf("decoding null = %q, %v", kind, err)
	}
}
