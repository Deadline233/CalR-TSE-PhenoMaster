package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func cropLongFixture(t *testing.T) *Dataset {
	t.Helper()
	d := &Dataset{}
	for run, span := range []int{48, 24} {
		start := time.Date(2026, 11, 1+run*9, 8, 0, 0, 0, time.UTC)
		var b strings.Builder
		b.WriteString("Box,Animal No.,Weight [g]\n1,1,25\n2,2,26\n\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),Feed,Drink,Weight,Group\n")
		for animal := 1; animal <= 2; animal++ {
			for hour := 0; hour <= span; hour++ {
				at := start.Add(time.Duration(hour) * time.Hour)
				fmt.Fprintf(&b, "%s,%s,%d,%d,%d,80,.8,.4,%.12g,%.12g,%.12g,%d\n", at.Format("2006-01-02"), at.Format("15:04:05"), animal, animal, 100+100*run+hour, float64(hour)*.1, float64(hour)*.2, 25+float64(animal-1)-float64(hour)*.001, animal-1)
			}
		}
		if e := addFile(d, fmt.Sprintf("run%d.csv", run+1), []byte(b.String()), "YMD"); e != nil {
			t.Fatal(e)
		}
		d.Runs[run].InputIntakeMode = "cumulative"
	}
	return d
}
func laterCropChoice() RunWindowChoice {
	return RunWindowChoice{Run: "R01", Start: "2026-11-02T08:00:00", End: "2026-11-03T08:00:00", Confirmed: true}
}

func TestRunOverviewOriginalDurationsGapsAndUnion(t *testing.T) {
	d := cropLongFixture(t)
	o := makeRunOverview(d)
	if o.RunCount != 2 || o.Rows != 148 || o.Animals != 4 {
		t.Fatal(o)
	}
	near(t, o.TotalRunHours, 72, 1e-12)
	near(t, o.UnionRunHours, 72, 1e-12)
	near(t, o.Calendar.Hours, 240, 1e-12)
	if len(o.Gaps) != 1 {
		t.Fatal(o.Gaps)
	}
	near(t, o.Gaps[0].GapHours, 168, 1e-12)
	if o.Runs[0].UniqueTimestamps != 49 || o.Runs[0].IntervalMinutes != 60 {
		t.Fatal(o.Runs)
	}
	// Overlap is the intersection, not an absolute negative endpoint gap.
	shifted := *d
	shifted.Runs = append([]Run(nil), d.Runs...)
	shifted.Runs[1].Start = "2026-11-02 08:00:00"
	shifted.Runs[1].End = "2026-11-03 08:00:00"
	o = makeRunOverview(&shifted)
	near(t, o.UnionRunHours, 48, 1e-12)
	near(t, o.Gaps[0].OverlapHours, 24, 1e-12)
}

func TestOverlapRequiresExplicitDayChoiceForCropAndCombine(t *testing.T) {
	for _, mode := range []string{"crop", "combine"} {
		t.Run(mode, func(t *testing.T) {
			d := cropLongFixture(t)
			before, _ := json.Marshal(d)
			c := defaultCropTools()
			c.Mode = mode
			_, p, e := prepareRunsInternal(d, c, true)
			if e != nil {
				t.Fatal(e)
			}
			if p.Ready || !p.NeedsSelection || p.WindowError == "" || len(p.Window.RunSelections) != 2 {
				t.Fatal(p)
			}
			long := p.Window.RunSelections[0]
			if !long.Required || long.Confirmed || long.DayCandidateCount != 2 || len(long.Candidates) != 2 {
				t.Fatal(long)
			}
			near(t, p.Window.Overlap.Hours, 24, 1e-12)
			if _, _, e = prepareRuns(d, c); e == nil {
				t.Fatal("missing day choice silently selected first day")
			}
			c.RunWindows = []RunWindowChoice{laterCropChoice()}
			out, p, e := prepareRuns(d, c)
			if e != nil {
				t.Fatal(e)
			}
			if !p.Ready || p.NeedsSelection || len(out.Records) != 100 || p.CroppedRows != 48 {
				t.Fatal(p)
			}
			for _, r := range out.Records {
				if r.Run == "R01" && r.Time.Equal(mustTime("2026-11-01 08:00:00")) {
					near(t, r.Values["vo2"], 124, 1e-12)
					if sourceTime(r) != mustTime("2026-11-02 08:00:00") {
						t.Fatal("wrong source day", r)
					}
					if mode == "crop" {
						near(t, r.Values["feed"], .1, 1e-10)
					}
				}
			}
			if mode == "crop" {
				for _, s := range out.Subjects {
					if s.Cage != s.Animal {
						t.Fatal("Crop renumbered BOX", s)
					}
				}
				if out.Plan.IntakeMode != "interval" {
					t.Fatal(out.Plan)
				}
			} else if len(p.BoxRenumbering) != 4 {
				t.Fatal("Combine lost BOX mapping")
			}
			after, _ := json.Marshal(d)
			if !bytes.Equal(before, after) {
				t.Fatal("source modified")
			}
		})
	}
}

func TestRunTimeSelectionRejectsInvalidWindowsAndStaleInputs(t *testing.T) {
	d := cropLongFixture(t)
	c := defaultCropTools()
	for _, tc := range []struct {
		name   string
		change func(*RunToolsConfig)
	}{
		{"unconfirmed", func(c *RunToolsConfig) {
			v := laterCropChoice()
			v.Confirmed = false
			c.RunWindows = []RunWindowChoice{v}
		}},
		{"wrong length", func(c *RunToolsConfig) {
			v := laterCropChoice()
			v.End = "2026-11-03T07:00:00"
			c.RunWindows = []RunWindowChoice{v}
		}},
		{"out of source", func(c *RunToolsConfig) {
			v := laterCropChoice()
			v.Start = "2026-11-03T08:00:00"
			v.End = "2026-11-04T08:00:00"
			c.RunWindows = []RunWindowChoice{v}
		}},
		{"wrong phase", func(c *RunToolsConfig) {
			v := laterCropChoice()
			v.Start = "2026-11-01T09:00:00"
			v.End = "2026-11-02T09:00:00"
			c.RunWindows = []RunWindowChoice{v}
		}},
		{"stale source", func(c *RunToolsConfig) { c.SourceHash = "stale" }},
		{"unknown run", func(c *RunToolsConfig) { v := laterCropChoice(); v.Run = "R99"; c.RunWindows = []RunWindowChoice{v} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cc := c
			tc.change(&cc)
			if _, _, e := prepareRuns(d, cc); e == nil {
				t.Fatal("invalid source window accepted")
			}
		})
	}
	c.Alignment = "elapsed"
	v := laterCropChoice()
	v.Start = "2026-11-01T09:00:00"
	v.End = "2026-11-02T09:00:00"
	c.RunWindows = []RunWindowChoice{v}
	if _, _, e := prepareRuns(d, c); e != nil {
		t.Fatal("elapsed selection should support deliberate phase change", e)
	}
}

func TestCropIndependentCustomWindowsAndOriginalCSV(t *testing.T) {
	d := cropLongFixture(t)
	c := defaultCropTools()
	c.CombineRange = "custom"
	c.RunWindows = []RunWindowChoice{{Run: "R01", Start: "2026-11-02T10:00:00", End: "2026-11-02T18:00:00", Confirmed: true}, {Run: "R02", Start: "2026-11-10T11:00:00", End: "2026-11-10T17:00:00", Confirmed: true}}
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Records) != 32 {
		t.Fatal(len(out.Records))
	}
	original := cropOriginalDates(out, p)
	if original.Runs[0].Start != "2026-11-02 10:00:00" || original.Runs[1].Start != "2026-11-10 11:00:00" {
		t.Fatal(original.Runs)
	}
	one, e := cropRunDataset(original, "R01")
	if e != nil {
		t.Fatal(e)
	}
	b, exportErr := preparedCSVExport(one, "interval", processingExportFormat(*out.Plan))
	if exportErr != nil {
		t.Fatal(exportErr)
	}
	rows, subjects, run, _, e := parseFile("cropped.csv", b, "R01", "DMY")
	if e != nil || len(rows) != 18 || len(subjects) != 2 || run.Start != "2026-11-02 10:00:00" {
		t.Fatal(e, len(rows), run)
	}
	near(t, rows[0].Values["feed"], .1, 1e-10)
	packed, e := cropBundle(d, out, p)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if e != nil {
		t.Fatal(e)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, _ := f.Open()
		files[f.Name], _ = io.ReadAll(r)
		r.Close()
	}
	for _, name := range []string{"cropped_R01.csv", "cropped_R02.csv", "processing_report.txt", "crop_plan.json", "run_spans.csv", "run_gaps.csv", "original_ranges.svg", "cropped_ranges.svg", "analysis_ranges.svg"} {
		if len(files[name]) == 0 {
			t.Fatal("missing", name)
		}
	}
	if !bytes.Equal(b, files["cropped_R01.csv"]) {
		t.Fatal("separate CSV differs from bundle")
	}
	for name, source := range d.Inputs {
		if !bytes.Equal(source, files["input/"+name]) {
			t.Fatal("input bytes changed")
		}
	}
}

func TestCropAPIApplyResetsFilterAndPreservesSource(t *testing.T) {
	d := cropLongFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	cfg := defaultConfig()
	cfg.End = 24
	stageTimeForTest(t, a, cfg)
	c := defaultCropTools()
	c.SourceHash = sourceFingerprint(d)
	w := filterHTTP(t, a, "crop-window", c)
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("NeedsSelection")) {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, route := range []string{"crop-preview", "crop-apply", "crop-csv", "crop-report", "crop-bundle"} {
		if w := filterHTTP(t, a, route, c); w.Code != 400 {
			t.Fatal("missing choice allowed", route, w.Code)
		}
	}
	c.RunWindows = []RunWindowChoice{laterCropChoice()}
	w = filterHTTP(t, a, "crop-apply", c)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if a.filterSnapshot != nil || a.data == d || a.source != d || len(a.data.Runs) != 2 {
		t.Fatal("crop apply state invalid")
	}
	var view struct {
		Config     Config
		SourceHash string
	}
	_ = json.Unmarshal(w.Body.Bytes(), &view)
	near(t, view.Config.End, 24, 1e-12)
	if view.Config.IntakeMode != "interval" || view.SourceHash != sourceFingerprint(d) {
		t.Fatal(view)
	}
	w = filterHTTP(t, a, "crop-reset", map[string]string{"SourceHash": sourceFingerprint(d)})
	if w.Code != 200 || a.data != d || a.filterSnapshot != nil {
		t.Fatal(w.Code)
	}
}
