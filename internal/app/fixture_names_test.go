package app

import (
	domainname "github.com/aq2bq/hergy/internal/domain/name"
)

func fixtureMemberName(s string) domainname.MemberName {
	n, e := domainname.ParseMemberName(s)
	if e != nil {
		panic(e)
	}
	return n
}

func fixtureRunningTeam(s string) domainname.InstanceRef {
	return domainname.InstanceFromObservation(fixtureSeen(s))
}

func fixtureSeen(s string) domainname.Seen { return domainname.Observe(s) }

func fixtureDemoTeam() domainname.InstanceName {
	n, e := domainname.ParseInstanceName("demo")
	if e != nil {
		panic(e)
	}
	return n
}

func fixtureSeenList(ss []string) []domainname.Seen {
	out := make([]domainname.Seen, len(ss))
	for i, s := range ss {
		out[i] = fixtureSeen(s)
	}
	return out
}
