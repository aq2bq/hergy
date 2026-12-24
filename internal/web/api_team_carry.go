package web

import (
	"github.com/aq2bq/hergy/internal/settings/resource"
)

func (s *Server) resourceDraftInput(in apiIn) (resource.DraftInput, *apiErr) {
	out := resource.DraftInput{Place: in.Place.At(s.cat.Base()), Name: in.Name, CarryRoles: in.CarryRoles, CarryProfiles: in.CarryProfiles, New: in.New, StarterRoles: in.StarterRoles, StarterProfile: in.StarterProfile}
	if in.Base != nil {
		from, bad := s.withProjectInput(in.Base.Project)
		if bad != nil {
			return out, bad
		}
		out.Base = &resource.DraftBase{Catalog: from.cat, Place: in.Base.Place.At(from.cat.Base()), Name: in.Base.Name}
	}
	return out, nil
}
