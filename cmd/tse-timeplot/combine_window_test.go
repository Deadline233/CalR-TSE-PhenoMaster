package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func combineWindowFixture(t *testing.T, newerFirst bool) *Dataset {
	t.Helper()
	d := &Dataset{}
	starts := []time.Time{time.Date(2026, 10, 16, 8, 0, 0, 0, time.UTC), time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}
	lengths := []int{30, 27}
	order := []int{0, 1}
	if newerFirst {
		order = []int{1, 0}
	}
	for _, run := range order {
		var b strings.Builder
		b.WriteString("Box,Animal No.,Weight [g]\n1,1,24\n2,2,26\n\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),Feed,Drink\n,,,,[ml/h],[ml/h],,[kcal/h],[g],[ml]\n")
		for animal := 1; animal <= 2; animal++ {
			for hour := 0; hour <= lengths[run]; hour++ {
				at := starts[run].Add(time.Duration(hour) * time.Hour)
				fmt.Fprintf(&b, "%s,%s,%d,%d,%d,80,0.8,0.4,0.01,0.02\n", at.Format("01/02/2006"), at.Format("15:04:05"), animal, animal, 100+animal+hour)
			}
		}
		if e := addFile(d, fmt.Sprintf("run_%d.csv", run+1), []byte(b.String()), "MDY"); e != nil {
			t.Fatal(e)
		}
	}
	return d
}
func TestCombineMaximumOverlapUsesOlderDateAndInclusiveEndpoints(t *testing.T) {
	d := combineWindowFixture(t, true)
	before, _ := json.Marshal(d)
	out, p, e := prepareRuns(d, defaultRunTools())
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Subjects) != 4 || len(out.Records) != 112 || p.InputRows != 118 || p.CroppedRows != 6 {
		t.Fatal(p)
	}
	if p.Window.AnchorDate != "2026-10-16" || p.Window.Selected.Start != "2026-10-16 09:00:00" || p.Window.Selected.End != "2026-10-17 12:00:00" {
		t.Fatal(p.Window)
	}
	near(t, p.Window.Selected.Hours, 27, 1e-12)
	if p.Window.Selected.Duration != "27h" {
		t.Fatal(p.Window)
	}
	endpointRows := 0
	for _, r := range out.Records {
		if r.Run == "R01" && sourceTime(r).Month() != time.November {
			t.Fatal("original date lost", r)
		}
		if r.Time.Equal(mustTime("2026-10-17 12:00:00")) {
			endpointRows++
		}
	}
	if endpointRows != 4 {
		t.Fatal("final endpoint removed", endpointRows)
	}
	// R01 is newer but was imported first. Its date moves; the older R02 stays.
	if p.Changes[0].ShiftHours != -35*24 || p.Changes[1].ShiftHours != 0 {
		t.Fatal(p.Changes)
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(before, after) {
		t.Fatal("source mutated")
	}
}
func TestCombineCustomCalendarWindowDistinguishesRequestedAndObserved(t *testing.T) {
	d := combineWindowFixture(t, false)
	c := defaultRunTools()
	c.CombineRange = "custom"
	c.CustomStart = "2026-10-16T10:30"
	c.CustomEnd = "2026-10-17T11:00:00"
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Records) != 100 || p.CroppedRows != 18 {
		t.Fatal(p)
	}
	near(t, p.Window.Selected.Hours, 24.5, 1e-12)
	if p.Window.Actual.Start != "2026-10-16 11:00:00" || p.Window.Actual.End != "2026-10-17 11:00:00" {
		t.Fatal(p.Window)
	}
	for _, r := range out.Records {
		if r.Time.Before(mustTime("2026-10-16 10:30:00")) || r.Time.After(mustTime("2026-10-17 11:00:00")) {
			t.Fatal(r)
		}
	}
	c.CustomStart = "2026-10-16T08:00"
	c.CustomEnd = "2026-10-17T14:00"
	out, p, e = prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Records) != 118 || p.CroppedRows != 0 {
		t.Fatal("custom extent should retain both complete runs", p)
	}
}
func TestCombineWindowValidationAndNoOverlapMetadata(t *testing.T) {
	d := combineWindowFixture(t, false)
	c := defaultRunTools()
	c.Runs = []RunChoice{{ID: "R01", Use: true, Start: 0, End: 31, Order: 1}, {ID: "R02", Use: true, Start: 0, End: 28, Offset: 72, Order: 2}}
	if _, _, e := prepareRuns(d, c); e == nil {
		t.Fatal("non-overlap accepted")
	}
	_, p, e := prepareRunsInternal(d, c, true)
	if e != nil || p.Window.Overlap != nil || p.Window.Extent == nil || p.WindowError == "" {
		t.Fatal(p, e)
	}
	c.CombineRange = "custom"
	c.CustomStart = p.Window.Extent.Start
	c.CustomEnd = p.Window.Extent.End
	if out, _, e := prepareRuns(d, c); e != nil || len(out.Records) != 118 {
		t.Fatal(e)
	}
	c = defaultRunTools()
	c.CombineRange = "custom"
	for _, pair := range [][2]string{{"", ""}, {"wrong", "2026-10-17T12:00"}, {"2026-10-17T12:00", "2026-10-16T12:00"}, {"2026-10-16T08:00", "2026-10-16T08:30"}} {
		c.CustomStart, c.CustomEnd = pair[0], pair[1]
		if _, _, e := prepareRuns(d, c); e == nil {
			t.Fatal("invalid or empty run window accepted", pair)
		}
	}
	c.CustomStart, c.CustomEnd = "", ""
	_, p, e = prepareRunsInternal(d, c, true)
	if e != nil || p.Window.Overlap == nil || p.Window.Selected != nil {
		t.Fatal(p, e)
	}
}
func TestCombineCSVRoundTripAndProcessingReport(t *testing.T) {
	d := combineWindowFixture(t, false)
	c := defaultRunTools()
	for _, s := range d.Subjects {
		c.Assignments = append(c.Assignments, Assignment{ID: s.ID, Group: map[string]int{"1": 0, "2": 1}[s.Animal], Mass: s.Mass})
	}
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	data, exportErr := preparedCSVExport(out, c.IntakeMode, processingExportFormat(*out.Plan))
	if exportErr != nil {
		t.Fatal(exportErr)
	}
	rows, subjects, _, _, e := parseFile("combined.csv", data, "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 112 || len(subjects) != 4 {
		t.Fatal(len(rows), len(subjects))
	}
	foundSource := false
	for _, r := range rows {
		if sourceTime(r).Month() == time.November && r.Time.Month() == time.October {
			foundSource = true
		}
	}
	if !foundSource {
		t.Fatal("round trip lost original date")
	}
	report := string(runProcessingReport(d, out, *out.Plan, p))
	for _, want := range []string{"最大重叠时间合并", "2026-10-16 09:00:00", "2026-10-17 12:00:00", "27h", "结果总行数：112", "裁剪剔除总行数：6", "每间隔增量", "Source.DateTime", d.Runs[0].SHA256} {
		if !strings.Contains(report, want) {
			t.Fatal("missing audit detail", want)
		}
	}
	b, e := runBundle(d, c)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	names := map[string]bool{}
	rootCSVs := 0
	for _, f := range z.File {
		names[f.Name] = true
		if strings.HasSuffix(f.Name, ".csv") && !strings.Contains(f.Name, "/") {
			rootCSVs++
		}
		if f.Name == "combined.csv" {
			v, _ := io.ReadAll(mustOpen(t, f))
			if !bytes.Equal(v, data) {
				t.Fatal("bundle differs from CSV")
			}
		}
	}
	if rootCSVs != 1 || !names["combined.csv"] || !names["processing_report.txt"] || !names["combined_plan.json"] {
		t.Fatal(names)
	}
}
func mustOpen(t *testing.T, f *zip.File) io.ReadCloser {
	t.Helper()
	r, e := f.Open()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { r.Close() })
	return r
}
func TestCombineNewHTTPExportsDoNotMutateActiveData(t *testing.T) {
	d := combineWindowFixture(t, false)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	c := defaultRunTools()
	call := func(path string, c RunToolsConfig) *httptest.ResponseRecorder {
		b, _ := json.Marshal(c)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/"+path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		a.handler(w, r)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w
	}
	for _, path := range []string{"run-window", "run-preview", "run-csv", "run-report", "run-bundle"} {
		call(path, c)
		if len(a.dataset().Records) != 118 {
			t.Fatal("read-only route mutated active data", path)
		}
	}
	w := call("run-csv", c)
	if !strings.Contains(w.Header().Get("Content-Disposition"), "combined.csv") {
		t.Fatal(w.Header())
	}
	w = call("run-report", c)
	if !strings.Contains(w.Body.String(), "结果总行数：112") {
		t.Fatal(w.Body.String())
	}
	c.CombineRange = "custom"
	c.CustomStart = "2026-10-16T10:30"
	c.CustomEnd = "2026-10-17T11:00"
	call("run-apply", c)
	if len(a.dataset().Records) != 100 {
		t.Fatal("apply did not use custom range")
	}
	call("run-reset", c)
	if len(a.dataset().Records) != 118 {
		t.Fatal("reset failed")
	}
}
