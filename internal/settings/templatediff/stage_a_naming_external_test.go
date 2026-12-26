package templatediff_test

import domainname "github.com/aq2bq/hergy/internal/domain/name"

func fixtureDemoNaming() domainname.Naming {
	d, _ := domainname.ParseTemplateName("demo")
	return domainname.TemplateNames(d)
}
