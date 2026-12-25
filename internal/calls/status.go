package calls

import (
	"context"

	"github.com/HZamzami/tetra/internal/clock"
)

// SetStatus changes only the status of a saved call, as of now, and returns the
// status it had. It saves the call like the form does, so the log, the audit
// trail and the rules (an incident is closed with an outcome) are the same.
func (s *Service) SetStatus(ctx context.Context, actor Actor, id int64, status, outcome string, duplicateOf int64) (was string, err error) {
	f, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if f.Status == status {
		return f.Status, nil
	}
	in := f.Input()
	in.Status, in.StatusAt, in.Outcome, in.DuplicateOf = status, clock.TS(s.Now()), outcome, duplicateOf
	_, err = s.Save(ctx, actor, in)
	return f.Status, err
}

// Input is the saved call as the form would send it back unchanged. Steps
// already saved keep their times, so those are not repeated.
func (f Full) Input() Input {
	in := Input{
		ID: f.ID, Type: f.Type, Date: f.CallDate, Time: f.CallTime, OfficerID: f.OfficerUserID, Channel: f.Channel,
		CallerCode: f.CallerCode, CaseCode: f.CaseCode, Level: f.Level, Location: f.Location, Site: f.Site,
		Lat: f.Lat, Lng: f.Lng, Notes: f.Notes, Status: f.Status, MalikRef: f.MalikRef, Outcome: f.Outcome, Agencies: f.Agencies,
	}
	if f.PlaceID != nil {
		in.PlaceID = *f.PlaceID
	}
	if f.DuplicateOf != nil {
		in.DuplicateOf = *f.DuplicateOf
	}
	for _, p := range f.Parties {
		in.Requested, in.Responses = append(in.Requested, p.Code), append(in.Responses, p.Response)
	}
	for _, st := range f.Stations {
		x := Station{Name: st.Name, Prepared: st.Prepared, Arrived: st.Arrived, Source: st.Source}
		for _, u := range st.Units {
			x.Units = append(x.Units, Unit{Code: u.Code, Prepared: u.Prepared, Arrived: u.Arrived})
		}
		in.Stations = append(in.Stations, x)
	}
	return in
}
