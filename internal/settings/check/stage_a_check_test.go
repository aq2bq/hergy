package check

import domainname "github.com/aq2bq/hergy/internal/domain/name"

func fixtureMemberName(s string) domainname.MemberName {
	n, e := domainname.ParseMemberName(s)
	if e != nil {
		panic(e)
	}
	return n
}
func fixtureTemplateName(s string) domainname.TemplateName {
	n, _ := domainname.ParseTemplateName(s)
	return n
}

func fixtureNaming(s string) domainname.Naming {
	d, _ := domainname.ParseTemplateName(s)
	return domainname.TemplateNames(d)
}

func fixtureNamingList(ss []string) []domainname.Naming {
	out := make([]domainname.Naming, len(ss))
	for i, s := range ss {
		out[i] = fixtureNaming(s)
	}
	return out
}
