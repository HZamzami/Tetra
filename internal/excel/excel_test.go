package excel

import (
	"bytes"
	"testing"

	"github.com/HZamzami/tetra/internal/calls"
)

func TestExportImportRoundTrip(t *testing.T) {
	if len(Headers) != 31 || Headers[24] != "وردية المحطة" {
		t.Fatalf("legacy 25 columns must stay first; got %d headers", len(Headers))
	}
	closed := "2026-06-04 15:00:00"
	dur := int64(42)
	rows := []calls.Call{{
		ID: 7, CallDate: "2026-06-04", CallTime: "14:05:09", OfficerName: "عماد نجدية", WriterName: "راني جمل",
		Channel: "قناة 1 كدانة عام", CallerCode: "سلامة 3", RequestedCode: "أمن 1 | عين 2", CaseCode: "9.1",
		CaseDesc: "التماس كهربائي", Level: "5 متوسط", Location: "منى", Log: "سطر 1\nسطر 2",
		Status: "مغلق", MalikRef: "123", ClosedAt: &closed, DurationSec: &dur, Shift: "ب",
		PlaceCode: "17/404", PlaceLabel: "شاخص 17/404", PlaceZone: "منطقة ج", PlaceBlock: "مربع 80", Site: "عند البوابة", Outcome: "resolved",
	}}
	var buf bytes.Buffer
	if err := Export(&buf, rows); err != nil {
		t.Fatal(err)
	}
	recs, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 {
		t.Fatalf("want 1 record, got %d", len(recs))
	}
	for _, h := range Headers {
		if _, ok := recs[0].Values[h]; !ok {
			t.Errorf("header %q missing after round trip", h)
		}
	}
	r := recs[0]
	if r.Get("رمز المطلوب") != "أمن 1 | عين 2" || r.Get("وصف النداء") != "سطر 1\nسطر 2" ||
		r.Get("وردية المحطة") != "ب" || r.Get("مدة المكالمة (ثانية)") != "42" {
		t.Errorf("values changed: %+v", r.Values)
	}
}

func TestParseDateTime(t *testing.T) {
	for in, want := range map[string]string{
		"46173.554155092592": "2026-05-31 13:17:59", "46177.99999999": "2026-06-05 00:00:00",
		"46177": "2026-06-04", "04/06/2026 14:30": "2026-06-04 14:30:00", "2026-06-04": "2026-06-04", "نص": "", "": "",
	} {
		if got, ok := ParseDateTime(in); got != want || ok != (want != "") {
			t.Errorf("ParseDateTime(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	if d, ok := ParseDate("46177"); !ok || d != "2026-06-04" {
		t.Errorf("serial date: %q %v", d, ok)
	}
	if d, ok := ParseDate("04/06/2026"); !ok || d != "2026-06-04" {
		t.Errorf("dd/mm/yyyy: %q", d)
	}
	if tm, ok := ParseTime("0.5"); !ok || tm != "12:00:00" {
		t.Errorf("fraction: %q", tm)
	}
	if tm, ok := ParseTime("9:05"); !ok || tm != "09:05:00" {
		t.Errorf("clock: %q", tm)
	}
}
