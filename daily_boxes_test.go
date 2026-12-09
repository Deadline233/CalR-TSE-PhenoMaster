package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func dailyFixture(t *testing.T, hours int) *Dataset {
	t.Helper()
	var b strings.Builder
	b.WriteString("Box,Animal No.,Weight [g]\n")
	masses := []float64{23.4, 24.3, 22.7, 25.6, 23.1, 24.8, 26.2, 22.9}
	for i, m := range masses {
		fmt.Fprintf(&b, "%d,%d,%g\n", i+1, i+1, m)
	}
	b.WriteString("\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),Feed,Drink,Group\n,,,,[ml/h],[ml/h],,[kcal/h],[g],[ml],\n")
	ref := time.Date(2026, 11, 1, 15, 0, 0, 0, time.UTC)
	noise := []float64{-2, 1, 3, -1, 2, 4, -3, 1}
	for i, mass := range masses {
		group := i / 4
		for h := 0; h < hours; h++ {
			at := ref.Add(time.Duration(h) * time.Hour)
			day := h / 24
			rer := .7 + float64(i+1)*.01 + float64(day)*.02 + float64(h%24)*.001
			vo := 80 + 2*mass + float64(group)*8 + float64(day)*1.5 + noise[i] + float64(h%24)*.02
			fmt.Fprintf(&b, "%s,%s,%d,%d,%.8f,%.8f,%.8f,%.8f,%.8f,%.8f,%d\n", at.Format("2006-01-02"), at.Format("15:04:05"), i+1, i+1, vo, vo*rer, rer, vo*.005, .01+float64(i)*.0001+float64(h%24)*.00001, .02+float64(i)*.0002+float64(h%24)*.00002, group)
		}
	}
	d := &Dataset{}
	if e := addFile(d, "seven_days.csv", []byte(b.String()), "AUTO"); e != nil {
		t.Fatal(e)
	}
	return d
}
func dailyRequest() BoxRequest {
	r := defaultBoxRequest()
	r.Daily = true
	r.Period = "Phases"
	r.Config.Light = 8
	r.Config.Dark = 18
	r.Config.End = 168
	r.PAdjust = "BH"
	return r
}
func findDaySubject(t *testing.T, g BoxGraph, phase, id string) float64 {
	t.Helper()
	for _, p := range g.Phases {
		if p.Period == phase {
			for _, s := range p.Subjects {
				if s.ID == id {
					return s.Value
				}
			}
		}
	}
	t.Fatal("missing animal", phase, id)
	return 0
}
func TestDailyBoxesFollow15To15WindowsAndPoolSplitLight(t *testing.T) {
	d := dailyFixture(t, 168)
	r := dailyRequest()
	b, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if len(b.Windows) != 7 || len(b.Graphs) != 7 {
		t.Fatal(len(b.Windows), len(b.Graphs))
	}
	for i, g := range b.Graphs {
		if g.Window.Day != i+1 || g.Window.DurationHours != 24 || !g.Window.Complete || !g.Window.HasRecords || len(g.Phases) != 2 {
			t.Fatal(g.Window)
		}
		for _, p := range g.Phases {
			if len(p.Subjects) != 8 || p.Groups[0].N != 4 || p.Groups[1].N != 4 {
				t.Fatal("reading count used as sample size", p)
			}
		}
		near(t, findDaySubject(t, g, "Light", "R01:1"), .7243+float64(i)*.02, 1e-10)
		near(t, findDaySubject(t, g, "Dark", "R01:1"), .7195+float64(i)*.02, 1e-10)
		if g.Key != fmt.Sprintf("rer_day%02d", i+1) {
			t.Fatal(g.Key)
		}
		if !strings.Contains(g.SVG, fmt.Sprintf("Day %d", i+1)) {
			t.Fatal("missing day label")
		}
		near(t, g.MinY, b.Graphs[0].MinY, 1e-12)
		near(t, g.MaxY, b.Graphs[0].MaxY, 1e-12)
	}
	if b.Windows[0].StartTime != "2026-11-01 15:00:00" || b.Windows[0].EndTime != "2026-11-02 15:00:00" || b.Windows[6].EndTime != "2026-11-08 15:00:00" {
		t.Fatal(b.Windows)
	}
	// Daily means and model P values do not use rolling or time bins.
	r.Config.Rolling = 12
	r.Config.BinMinutes = 37
	other, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, other.Graphs[0].Phases[0].Subjects[0].Value, b.Graphs[0].Phases[0].Subjects[0].Value, 1e-12)
	near(t, *other.Graphs[0].Phases[0].Stats.P, *b.Graphs[0].Phases[0].Stats.P, 1e-12)
}
func TestDailyPartialOriginAndMissingDayAreExplicit(t *testing.T) {
	d := dailyFixture(t, 30)
	r := dailyRequest()
	r.Config.End = 30
	b, e := makeBoxReport(d, r)
	if e != nil || len(b.Windows) != 1 {
		t.Fatal(b, e)
	}
	r.IncludePartial = true
	b, e = makeBoxReport(d, r)
	if e != nil || len(b.Windows) != 2 || b.Windows[1].Complete || b.Windows[1].DurationHours != 6 {
		t.Fatal(b, e)
	}
	// A final boundary sample alone does not create an eighth complete day.
	d = dailyFixture(t, 169)
	r = dailyRequest()
	r.Config.End = 169
	b, e = makeBoxReport(d, r)
	if e != nil || len(b.Windows) != 7 {
		t.Fatal(b, e)
	}
	r.Config.Start = 6
	r.Config.End = 168
	b, e = makeBoxReport(d, r)
	if e != nil || len(b.Windows) != 6 || b.Windows[0].Day != 2 {
		t.Fatal(b, e)
	}
	r.IncludePartial = true
	b, e = makeBoxReport(d, r)
	if e != nil || b.Windows[0].DurationHours != 18 {
		t.Fatal(b, e)
	}
	r.IncludePartial = false
	r.DayOrigin = 6
	r.FirstDay = 1
	r.LastDay = 1
	b, e = makeBoxReport(d, r)
	if e != nil || b.Windows[0].StartTime != "2026-11-01 21:00:00" || b.Windows[0].EndTime != "2026-11-02 21:00:00" {
		t.Fatal(b, e)
	}
	d = dailyFixture(t, 168)
	kept := d.Records[:0]
	for _, row := range d.Records {
		h := row.Time.Sub(mustTime("2026-11-01 15:00:00")).Hours()
		if h < 48 || h >= 72 {
			kept = append(kept, row)
		}
	}
	d.Records = kept
	r = dailyRequest()
	b, e = makeBoxReport(d, r)
	if e != nil || len(b.Windows) != 7 || b.Windows[2].HasRecords {
		t.Fatal(b, e)
	}
	for _, p := range b.Graphs[2].Phases {
		if len(p.Subjects) != 0 || p.Stats.P != nil {
			t.Fatal("missing day filled with data", p)
		}
	}
}
func TestDailyQCIsSharedAcrossDaysAndSourceIsImmutable(t *testing.T) {
	d := dailyFixture(t, 168)
	ref := mustTime("2026-11-01 15:00:00")
	for i := range d.Records {
		h := d.Records[i].Time.Sub(ref).Hours()
		if d.Records[i].Subject == "R01:1" && h == 1 {
			d.Records[i].Values["rer"] = 2
		}
		if d.Records[i].Subject == "R01:8" && h == 26 {
			d.Records[i].Values["vo2"] += 1000
		}
	}
	before, _ := json.Marshal(d.Records)
	r := dailyRequest()
	r.Config.FilterRERRange = true
	r.Config.RemoveOutliers = true
	all, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	r.FirstDay = 1
	r.LastDay = 1
	one, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if len(one.Graphs[0].ExcludedTimepoints) != 2 || !reflect.DeepEqual(one.Graphs[0].ExcludedTimepoints, all.Graphs[0].ExcludedTimepoints) || len(one.Graphs[0].Excluded) != len(all.Graphs[0].Excluded) {
		t.Fatal("QC was recalculated for each day selection")
	}
	near(t, findDaySubject(t, one.Graphs[0], "Light", "R01:1"), (7.243-.711)/9, 1e-10)
	near(t, findDaySubject(t, all.Graphs[0], "Light", "R01:1"), findDaySubject(t, one.Graphs[0], "Light", "R01:1"), 1e-12)
	after, _ := json.Marshal(d.Records)
	if !bytes.Equal(before, after) {
		t.Fatal("daily analysis mutated source data")
	}
}
func TestDailyBHFamilyCountsPlannedMissingTests(t *testing.T) {
	r := &BoxReport{Request: BoxRequest{Daily: true, PAdjust: "BH"}, Graphs: []BoxGraph{
		{Metric: "rer", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.01)}}, {Stats: StatResult{P: ptr(.04)}}}},
		{Metric: "rer", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.03)}}, {}}},
		{Metric: "vo2", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.05)}}}},
	}}
	adjustDailyBoxP(r)
	near(t, *r.Graphs[0].Phases[0].AdjustedP, .04, 1e-12)
	near(t, *r.Graphs[0].Phases[1].AdjustedP, .04*4/3, 1e-12)
	near(t, *r.Graphs[1].Phases[0].AdjustedP, .04*4/3, 1e-12)
	near(t, *r.Graphs[2].Phases[0].AdjustedP, .05, 1e-12)
	if r.Graphs[1].Phases[1].AdjustedP != nil {
		t.Fatal("missing P was converted to a test")
	}
}
func TestDailyBoxCSVAndHTTPIndividualExportRetainFullFamily(t *testing.T) {
	d := dailyFixture(t, 168)
	r := dailyRequest()
	r.Metrics = []string{"rer", "vo2"}
	report, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	data, e := boxBundle(d, report)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		t.Fatal(e)
	}
	names := map[string]bool{}
	graphs, regressions := 0, 0
	meansRows := 0
	for _, f := range z.File {
		if names[f.Name] {
			t.Fatal("duplicate ZIP entry", f.Name)
		}
		names[f.Name] = true
		if strings.HasPrefix(f.Name, "regression/") && strings.HasSuffix(f.Name, ".pdf") {
			regressions++
		}
		if strings.HasPrefix(f.Name, "boxplots/") && strings.HasSuffix(f.Name, ".pdf") {
			graphs++
		}
		if f.Name == "box_subject_means.csv" {
			rc, e := f.Open()
			if e != nil {
				t.Fatal(e)
			}
			v, _ := io.ReadAll(rc)
			rc.Close()
			reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(v, []byte{0xef, 0xbb, 0xbf})))
			rows, e := reader.ReadAll()
			if e != nil {
				t.Fatal(e)
			}
			meansRows = len(rows) - 1
			if rows[0][1] != "day" || rows[1][1] != "1" {
				t.Fatal(rows[:2])
			}
		}
	}
	if graphs != 14 || regressions != 14 || !names["model_selection.svg"] || meansRows != 224 || !names["day_windows.csv"] || !names["boxplots/rer_day07.svg"] {
		t.Fatal(graphs, meansRows, names)
	}
	app := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	call := func(path string, r BoxRequest) *httptest.ResponseRecorder {
		b, _ := json.Marshal(r)
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/"+path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		app.handler(w, req)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w
	}
	r.FilterSnapshotID = stageTimeForTest(t, app, r.Config)
	call("box-days", r)
	r.Metrics = []string{"rer"}
	r.GraphKey = "rer_day01"
	w := call("box-svg", r)
	single, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *single.Graphs[0].Phases[0].AdjustedP, *report.Graphs[0].Phases[0].AdjustedP, 1e-12)
	if !strings.Contains(w.Body.String(), "Day 1") || !strings.Contains(w.Header().Get("Content-Disposition"), "rer_day01") {
		t.Fatal(w.Header())
	}
}
