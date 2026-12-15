package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPhotoperiodTicksEightToEighteen(t *testing.T) {
	c := defaultConfig()
	c.Light = 8
	c.Dark = 18
	c.End = 48
	ref := time.Date(2026, 10, 16, 8, 0, 0, 0, time.UTC)
	ticks := phaseAxisTicks(ref, c)
	want := []float64{0, 10, 24, 34, 48}
	if len(ticks) != len(want) {
		t.Fatal(ticks)
	}
	for i, w := range want {
		near(t, ticks[i].Elapsed, w, 1e-10)
	}
	ref = time.Date(2026, 10, 16, 15, 34, 18, 0, time.UTC)
	c.End = 24
	ticks = phaseAxisTicks(ref, c)
	near(t, ticks[0].Elapsed, 2+25./60+42./3600, 1e-10)
	near(t, ticks[1].Elapsed, 16+25./60+42./3600, 1e-10)
	if ticks[0].Clock != "18:00" || ticks[0].Phase != "Dark" || ticks[1].Clock != "08:00" {
		t.Fatal(ticks)
	}
}
func TestBoxQuartilesAndAnimalUnit(t *testing.T) {
	s := boxSummary(0, []float64{1, 2, 3, 4, 100})
	near(t, *s.Q1, 2, 1e-12)
	near(t, *s.Median, 3, 1e-12)
	near(t, *s.Q3, 4, 1e-12)
	near(t, *s.Low, 1, 1e-12)
	near(t, *s.High, 4, 1e-12)
	d := requireDemo(t)
	r := defaultBoxRequest()
	r.Metrics = []string{"vo2", "vco2", "rer", "ee", "feed", "drink"}
	r.Config.Rolling = 12
	a, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Graphs) != 6 {
		t.Fatal(len(a.Graphs))
	}
	for _, g := range a.Graphs {
		if len(g.Phases) != 3 {
			t.Fatal(g)
		}
		for _, p := range g.Phases {
			if len(p.Subjects) != 12 || p.Groups[0].N != 6 || p.Groups[1].N != 6 {
				t.Fatal("readings were treated as animals", p)
			}
		}
		if strings.Contains(g.SVG, "<image") {
			t.Fatal("raster box plot")
		}
		dec := xml.NewDecoder(strings.NewReader(g.SVG))
		for {
			_, e := dec.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				t.Fatal(e)
			}
		}
	}
	r.Config.Rolling = 1
	b, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *a.Graphs[2].Phases[0].Stats.P, *b.Graphs[2].Phases[0].Stats.P, 1e-12)
}
func TestBoxQualityRulesAndExport(t *testing.T) {
	d := rangeFixture()
	r := defaultBoxRequest()
	r.Config = rangeConfig()
	r.Metrics = []string{"rer", "feed"}
	r.Period = "Overall"
	a, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, a.Graphs[0].Phases[0].Subjects[0].Value, .9, 1e-12)
	near(t, a.Graphs[1].Phases[0].Subjects[0].Value, 4, 1e-12)
	b, e := boxBundle(d, a)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	names := map[string]bool{}
	for _, f := range z.File {
		names[f.Name] = true
	}
	for _, n := range []string{"boxplots/rer.svg", "boxplots/rer.pdf", "box_subject_means.csv", "box_statistics.csv", "box_summaries.csv", "settings.json", "exclusions/feed.csv"} {
		if !names[n] {
			t.Fatal(n)
		}
	}
}
func demoRunPlan(d *Dataset) RunToolsConfig {
	c := defaultRunTools()
	c.Light = 8
	c.Dark = 18
	c.SubjectMap = map[string]string{}
	for _, s := range d.Subjects {
		if s.Run == "R02" {
			for _, base := range d.Subjects {
				if base.Run == "R01" && base.Cage == s.Cage {
					c.SubjectMap[s.ID] = base.ID
				}
			}
		}
	}
	return c
}
func TestCombineRunsPreservesIdentityAndClock(t *testing.T) {
	d := requireDemo(t)
	before, _ := json.Marshal(d.Records)
	c := demoRunPlan(d)
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Subjects) != 12 || len(out.Records) != len(d.Records) || p.OutputAnimals != 12 {
		t.Fatal(p)
	}
	a, b := time.Time{}, time.Time{}
	for _, r := range out.Records {
		if r.Run == "R01" && a.IsZero() {
			a = r.Time
		}
		if r.Run == "R02" && b.IsZero() {
			b = r.Time
			if sourceTime(r).Day() != 5 {
				t.Fatal("source time lost", r)
			}
		}
	}
	if !a.Equal(b) {
		t.Fatal(a, b)
	}
	after, _ := json.Marshal(d.Records)
	if !bytes.Equal(before, after) {
		t.Fatal("source records mutated")
	}
	cfg := defaultConfig()
	cfg.End = 72
	analysis, e := analyse(out, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if analysis.Config.Align != "absolute" {
		t.Fatal("prepared runs were aligned twice")
	}
}
func TestContinuousCountsAndOverlapPolicies(t *testing.T) {
	d := requireDemo(t)
	c := demoRunPlan(d)
	c.Mode = "continuous"
	c.Stitch = "append"
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Subjects) != 6 || len(out.Records) != len(d.Records) || p.OutputAnimals != 6 {
		t.Fatal(p)
	}
	for _, r := range out.Records {
		if r.Run == "R02" {
			if r.Time.Day() != 4 || sourceTime(r).Day() != 5 {
				t.Fatal(r.Time, sourceTime(r))
			}
			break
		}
	}
	// Move the second raw run to overlap the first completely.
	for i := range d.Records {
		if d.Records[i].Run == "R02" {
			d.Records[i].Time = d.Records[i].Time.Add(-96 * time.Hour)
		}
	}
	for i := range d.Runs {
		if d.Runs[i].ID == "R02" {
			a, _ := time.Parse("2006-01-02 15:04:05", d.Runs[i].Start)
			b, _ := time.Parse("2006-01-02 15:04:05", d.Runs[i].End)
			d.Runs[i].Start = stamp(a.Add(-96 * time.Hour))
			d.Runs[i].End = stamp(b.Add(-96 * time.Hour))
		}
	}
	c.Stitch = "calendar"
	c.Overlap = "error"
	if _, _, e = prepareRuns(d, c); e == nil {
		t.Fatal("overlap accepted without policy")
	}
	for _, policy := range []string{"first", "last"} {
		c.Overlap = policy
		o, p, e := prepareRuns(d, c)
		if e != nil {
			t.Fatal(e)
		}
		if len(o.Records) != len(d.Records)/2 || len(o.Subjects) != 6 || p.OverlapRows != len(d.Records)/2 {
			t.Fatal(policy, p)
		}
		for _, r := range o.Records {
			if (policy == "first" && r.Run != "R01") || (policy == "last" && r.Run != "R02") {
				t.Fatal(policy, r.Run)
			}
		}
	}
	c.SubjectMap = map[string]string{}
	if _, _, e = prepareRuns(d, c); e == nil {
		t.Fatal("continuous without identity mapping")
	}
}
func TestSplitExportsAndSourceTimeRoundTrip(t *testing.T) {
	d := requireDemo(t)
	c := demoRunPlan(d)
	c.Mode = "split"
	c.SplitRun = "R01"
	c.Segments = []SplitSegment{{"First", 0, 24}, {"Second", 24, 48}, {"Third", 48, 72}}
	c.ActiveSplit = 1
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Subjects) != 6 || len(out.Records) != 864 || len(p.Splits) != 3 || p.InputAnimals != 6 {
		t.Fatal(p)
	}
	if out.Records[0].Time.Day() != 1 || sourceTime(out.Records[0]).Day() != 2 {
		t.Fatal(out.Records[0])
	}
	rows, subs, _, _, e := parseFile("prepared.csv", preparedCSV(out, "interval"), "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 864 || len(subs) != 6 {
		t.Fatal(len(rows), len(subs))
	}
	if sourceTime(rows[0]).Day() != 2 {
		t.Fatal("roundtrip source date lost")
	}
	b, e := runBundle(d, c)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	n := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "split_") && strings.HasSuffix(f.Name, ".csv") {
			n++
		}
	}
	if n != 3 {
		t.Fatal(n)
	}
}
func TestContinuousCounterBoundaries(t *testing.T) {
	d := &Dataset{}
	for run := 1; run <= 2; run++ {
		text := fmt.Sprintf("Box,Animal No.,Weight [g]\n1,1,25\n\nDate,Time,Animal No.,Box,RER,Feed1,Drink1\n10/%d/2026,08:00,1,1,.8,%d,%d\n10/%d/2026,08:01,1,1,.8,%d,%d\n", 15+run, run*10, run*20, 15+run, run*10+1, run*20+1)
		if e := addFile(d, fmt.Sprintf("r%d.csv", run), []byte(text), "MDY"); e != nil {
			t.Fatal(e)
		}
	}
	c := defaultRunTools()
	c.Mode = "continuous"
	c.IntakeMode = "cumulative"
	c.SubjectMap = map[string]string{"R02:1": "R01:1"}
	o, _, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	cfg := defaultConfig()
	cfg.Metric = "feed"
	cfg.IntakeMode = "cumulative"
	cfg.End = 26
	a, e := analyse(o, cfg)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *a.Means[0].Overall, 1, 1e-12)
	if a.Means[0].N != 2 {
		t.Fatal(a.Means[0])
	}
}
func TestFeatureHTTPRoutesAndReset(t *testing.T) {
	d := requireDemo(t)
	app := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	call := func(path string, v any) *httptest.ResponseRecorder {
		t.Helper()
		b, _ := json.Marshal(v)
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/"+path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		app.handler(w, r)
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		return w
	}
	c := demoRunPlan(d)
	c.Mode = "continuous"
	call("run-preview", c)
	if len(app.dataset().Subjects) != 12 {
		t.Fatal("preview mutated active data")
	}
	call("run-apply", c)
	if len(app.dataset().Subjects) != 6 {
		t.Fatal("apply not committed")
	}
	call("run-reset", map[string]int{})
	if len(app.dataset().Subjects) != 12 {
		t.Fatal("reset failed")
	}
	r := defaultBoxRequest()
	r.FilterSnapshotID = stageTimeForTest(t, app, r.Config)
	call("boxplots", r)
}
