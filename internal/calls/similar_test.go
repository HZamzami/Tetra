package calls_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/directory"
)

func TestSimilar(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	place := func(code string) int64 {
		p, ok := e.svc.Places().Find(code, "منى")
		if !ok {
			t.Fatal(code + " not in the place list")
		}
		return p.ID
	}
	save := func(caller, code, at, status string) int64 {
		in := base(e, directory.TypeIncident, code)
		in.CallerCode, in.PlaceID, in.Level, in.Status = caller, place(at), "1 ضعيف", status
		if status == calls.StatusClosed {
			in.Outcome = "false_alarm"
		}
		return mustSave(t, e, in).ID
	}
	here, there := "17/404", "5/202"
	open := "مفتوح"
	own := save("مالك 2", "9.1", here, open)
	samePlace := save("أمن 1", "4.5", here, open)
	sameCode := save("أمن 1", "9.1", there, open)
	sameCaller := save("مالك 2", "4.5", there, open)
	save("مالك 2", "9.1", here, calls.StatusClosed)

	show := func(id, placeID int64, code, caller string) string {
		gs, err := e.svc.Similar(ctx, id, placeID, code, caller)
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, g := range gs {
			fmt.Fprintf(&b, "%s:", g.Why)
			for _, c := range g.Calls {
				fmt.Fprintf(&b, " %d", c.ID)
			}
			b.WriteString("; ")
		}
		return b.String()
	}
	want := fmt.Sprintf("في الموقع نفسه: %d; بالرمز نفسه: %d; من المتصل نفسه: %d; ", samePlace, sameCode, sameCaller)
	if got := show(own, place(here), "9.1", "مالك 2"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := show(0, 0, "", ""); got != "" {
		t.Errorf("a blank call has nothing similar, got %s", got)
	}
}

func TestMalikRefInHistory(t *testing.T) {
	e := setup(t)
	in := lateIncident(e)
	in.MalikRef = ""
	f := mustSave(t, e, in)
	in.ID, in.NewNotes, in.MalikRef = f.ID, nil, "61388"
	mustSave(t, e, in)
	audit, err := e.d.Q.ListCallAudit(context.Background(), &f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d := audit[len(audit)-1].Detail; !strings.Contains(d, "رقم بلاغ مالك: 61388") {
		t.Errorf("audit: %s", d)
	}
}
