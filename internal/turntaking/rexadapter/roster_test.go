package rexadapter

import (
	"testing"

	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func TestTargetPrefersRexObservationThenTemplateAndWorker(t *testing.T) {
	bandInJapanese(t)
	teamInstance, err := domainname.ParseInstanceName("demo")
	if err != nil {
		t.Fatal(err)
	}
	lead, err := domainname.ParseMemberName("lead")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		rex, short, want string
		member           domainname.MemberName
	}{
		{"already-running", "lead", "already-running", lead},
		{"", "lead", "demo-lead", lead},
		{"", "scroll", "demo-scroll", domainname.MemberName{}},
		{"", "1", "", domainname.MemberName{}},
	} {
		target, err := Target(teamInstance, domainname.Observe(tc.rex), tc.member, tc.short)
		if tc.want == "" {
			if target != nil || err == nil {
				t.Errorf("invalid recipient %q became %v, %v", tc.short, target, err)
			}
		} else if err != nil || target == nil || target.String() != tc.want {
			t.Errorf("recipient %q = %v, %v, want %s", tc.short, target, err, tc.want)
		}
	}
}
