package settings

import (
	"errors"
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func TestPromptExecutableFallsBackWhenThePathCannotBeRead(t *testing.T) {
	if got := PromptExecutable("", nil); got != "hergy" {
		t.Errorf("empty path = %q", got)
	}
	if got := PromptExecutable("/unusable", errors.New("unreadable")); got != "hergy" {
		t.Errorf("failed read = %q", got)
	}
	if got := PromptExecutable("/bin/custom", nil); got != "/bin/custom" {
		t.Errorf("read path = %q", got)
	}
}

func TestPromptRunNameRetainsAnExplicitName(t *testing.T) {
	definition, err := domainname.ParseDefinitionName("definition")
	if err != nil {
		t.Fatal(err)
	}
	if got := PromptRunName(definition, ""); got != "definition" {
		t.Errorf("default run name = %q", got)
	}
	if got := PromptRunName(definition, "run"); got != "run" {
		t.Errorf("explicit run name = %q", got)
	}
}
