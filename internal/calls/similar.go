package calls

import "context"

// SimilarGroup is open calls that may report the same thing as the one being
// written, with the reason they were picked.
type SimilarGroup struct {
	Why       string
	SamePlace bool
	Calls     []Call
}

// Similar returns open calls that share the place, the case code or the caller
// with a call, the strongest reason first. Each call is listed once, and the
// call itself (id) never is.
func (s *Service) Similar(ctx context.Context, id, placeID int64, code, caller string) ([]SimilarGroup, error) {
	open, err := s.List(ctx, ListFilter{Status: "active", Limit: 300})
	if err != nil {
		return nil, err
	}
	const most = 6
	groups := []SimilarGroup{{Why: "في الموقع نفسه", SamePlace: true}, {Why: "بالرمز نفسه"}, {Why: "من المتصل نفسه"}}
	for _, c := range open {
		if c.ID == id {
			continue
		}
		switch {
		case placeID != 0 && c.PlaceID != nil && *c.PlaceID == placeID:
			groups[0].Calls = append(groups[0].Calls, c)
		case code != "" && c.CaseCode == code:
			groups[1].Calls = append(groups[1].Calls, c)
		case caller != "" && c.CallerCode == caller:
			groups[2].Calls = append(groups[2].Calls, c)
		}
	}
	var out []SimilarGroup
	left := most
	for _, g := range groups {
		if n := min(len(g.Calls), left); n > 0 {
			g.Calls, left = g.Calls[:n], left-n
			out = append(out, g)
		}
	}
	return out, nil
}
