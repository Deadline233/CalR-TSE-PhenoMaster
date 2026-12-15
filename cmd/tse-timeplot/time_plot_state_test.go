package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func stateRoundTrip(t *testing.T, d *Dataset, c Config) (*Analysis, *Dataset, *Analysis, []byte) {
	t.Helper()
	out, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	b, _, e := buildTimeCSV(&FilterSnapshot{Source: d, Config: out.Config, PlotConfig: out.TimeRequest, Rows: out.Readings, Info: &DataSourceInfo{SnapshotID: "test"}})
	if e != nil {
		t.Fatal(e)
	}
	round := &Dataset{}
	if e = addFile(round, "restored.csv", b, "DMY"); e != nil {
		t.Fatal(e)
	}
	if ok, err := restoreTimePlotImport(round); err != nil || !ok {
		t.Fatal(ok, err)
	}
	got, e := analyseTimePlots(round, round.TimeState.Config)
	if e != nil {
		t.Fatal(e)
	}
	if len(got.TimePlots) != len(out.TimePlots) {
		t.Fatal("graph count changed")
	}
	for i, graph := range out.TimePlots {
		if graph.SVG != got.TimePlots[i].SVG || graph.Error != got.TimePlots[i].Error {
			for j := 0; j < len(graph.SVG) && j < len(got.TimePlots[i].SVG); j++ {
				if graph.SVG[j] != got.TimePlots[i].SVG[j] {
					endA, endB := j+220, j+220
					if endA > len(graph.SVG) {
						endA = len(graph.SVG)
					}
					if endB > len(got.TimePlots[i].SVG) {
						endB = len(got.TimePlots[i].SVG)
					}
					t.Logf("first difference at %d: before %s after %s", j, graph.SVG[j:endA], got.TimePlots[i].SVG[j:endB])
					break
				}
			}
			dir := t.TempDir()
			_ = os.WriteFile(filepath.Join(dir, "before.svg"), []byte(graph.SVG), 0600)
			_ = os.WriteFile(filepath.Join(dir, "after.svg"), []byte(got.TimePlots[i].SVG), 0600)
			t.Fatalf("%s SVG changed on reimport: before %d bytes after %d bytes; %s", graph.Metric, len(graph.SVG), len(got.TimePlots[i].SVG), dir)
		}
	}
	return out, round, got, b
}

func TestTimePlotStateExactSVGRestoration(t *testing.T) {
	for _, mode := range []string{"group", "individual"} {
		for _, align := range []string{"clock", "elapsed", "absolute"} {
			t.Run(mode+"/"+align, func(t *testing.T) {
				d, c := sharedFilterFixture(t)
				c.PlotMode, c.Align = mode, align
				c.PlotMetrics = []string{"vo2", "vco2", "rer", "ee", "feed", "drink"}
				c.Start, c.End, c.BinMinutes, c.Rolling = 2.25, 22.75, 17.5, 3
				c.RollMode = "trailing"
				c.MissingMode = "linear"
				c.MaxGapBins = 2
				c.Title = "中文, \"Title\"\nsecond line"
				c.XLabel = "Elapsed hours"
				c.YLabel = "Custom axis"
				c.YMin, c.YMax = ptr(-.2), ptr(120)
				c.FontFamily = "Courier New"
				c.Width, c.Height, c.FontSize, c.LineWidth = 1100, 610, 19, 3.1
				c.Light, c.Dark = 6.5, 19.25
				c.ShowSEM = false
				c.ShowGrid = true
				c.ShowDark = false
				c.PhaseTicks = false
				c.GroupNames = [2]string{"对照, A", "处理\"B"}
				c.Colors = [2]string{"#17AABB", "#BBAA17"}
				c.ShowIndividual = mode == "group"
				c.SampleAnalysis = true
				for i, s := range d.Subjects {
					g := s.Group
					if i == 3 {
						g = -1
					}
					c.Assignments = append(c.Assignments, Assignment{ID: s.ID, Group: g, Mass: s.Mass})
				}
				c.AnimalCurves = []AnimalCurve{{ID: d.Subjects[0].ID, Color: "#118833"}, {ID: d.Subjects[2].ID, Color: "#AA2288"}}
				_, round, _, b := stateRoundTrip(t, d, c)
				if round.TimeState.Config.Title != c.Title || round.TimeState.Config.IntakeMode != c.IntakeMode || round.TimeState.Config.Start != c.Start || round.TimeState.Config.YMin == nil || *round.TimeState.Config.YMin != *c.YMin {
					t.Fatal("settings did not survive")
				}
				if !bytes.Contains(b, []byte("TimePlot.FontFamily,Courier New")) || !bytes.Contains(b, []byte("TimePlot.Start,2.25")) {
					t.Fatal("readable header missing")
				}
				if round.Subjects[3].Group != -1 || round.Subjects[0].ID != d.Subjects[0].ID {
					t.Fatal("Non or animal identity changed")
				}
			})
		}
	}
}

func TestTimePlotStateMultipleRunsAndMissingFirstPoint(t *testing.T) {
	for _, align := range []string{"clock", "elapsed", "absolute"} {
		t.Run(align, func(t *testing.T) {
			d := cropLongFixture(t)
			for i := range d.Records {
				r := &d.Records[i]
				if r.Run == "R02" {
					r.Time = r.Time.Add(3 * time.Hour)
				}
				if r.Time.Equal(mustTime(d.Runs[0].Start)) {
					r.Values["rer"] = 1.8
				}
			}
			c := defaultConfig()
			c.Align = align
			c.IntakeMode = "per-run"
			c.Start = 0
			c.End = 23
			c.BinMinutes = 30
			c.Rolling = 2
			c.FilterRERRange = true
			c.RemoveOutliers = true
			c.Offsets = map[string]float64{"R02": 1.25}
			c.PlotMetrics = []string{"rer", "feed"}
			c.Title = "Custom multirun"
			stateRoundTrip(t, d, c)
		})
	}
}

func TestTimePlotStatePaddedSettingsAndZeroStaticMass(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.Title = "对照组, \"绘图参数\""
	c.PlotMetrics = []string{"rer", "feed"}
	c.YMax = ptr(2)
	for i, s := range d.Subjects {
		mass := s.Mass
		if i == 0 {
			mass = 0 // The source still contains measured Weight readings.
		}
		c.Assignments = append(c.Assignments, Assignment{ID: s.ID, Group: s.Group, Mass: mass})
	}
	before, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	b, _, e := buildTimeCSV(&FilterSnapshot{Source: d, Config: before.Config, PlotConfig: before.TimeRequest, Rows: before.Readings})
	if e != nil {
		t.Fatal(e)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	for i, row := range rows {
		if len(row) == 0 || !strings.HasPrefix(row[0], "TimePlot.") {
			continue
		}
		if row[1] == "" {
			rows[i] = row[:1] // A writer can omit a trailing blank value.
		} else {
			rows[i] = append(row, "", " ", "")
		}
	}
	for name, input := range map[string][]byte{"original": b, "padded": csvBytes(rows)} {
		t.Run(name, func(t *testing.T) {
			restored := &Dataset{}
			if err := addFile(restored, "TSE_TimePlot_cleaned.csv", input, "DMY"); err != nil {
				t.Fatal(err)
			}
			if ok, err := restoreTimePlotImport(restored); err != nil || !ok {
				t.Fatal(ok, err)
			}
			if restored.Subjects[0].Mass != 0 || restored.TimeState.Config.Assignments[0].Mass != 0 {
				t.Fatal("dynamic Weight replaced the saved zero static mass")
			}
			if got, want := timePlotSettingsKey(restored.TimeState.Config), timePlotSettingsKey(c); got != want {
				t.Fatal("the complete Time plots configuration changed after import")
			}
			after, err := analyseTimePlots(restored, restored.TimeState.Config)
			if err != nil {
				t.Fatal(err)
			}
			for i, graph := range before.TimePlots {
				if after.TimePlots[i].SVG != graph.SVG {
					t.Fatalf("%s graph changed after import", graph.Metric)
				}
			}
		})
	}
}

func TestTimePlotStateEveryConfigFieldAndInvalidHeaders(t *testing.T) {
	d, c := sharedFilterFixture(t)
	_, _, _, b := stateRoundTrip(t, d, c)
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	keys := map[string]bool{}
	for _, row := range rows {
		if len(row) > 0 {
			keys[row[0]] = true
		}
	}
	typ := reflect.TypeOf(Config{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Tag.Get("json") != "-" && !keys["TimePlot."+f.Name] {
			t.Fatal("Config field not saved", f.Name)
		}
	}
	for _, change := range []string{"missing", "bad_boolean", "nonfinite", "bad_version", "bad_json", "duplicate", "extra_value"} {
		t.Run(change, func(t *testing.T) {
			copyRows := make([][]string, len(rows))
			for i, row := range rows {
				copyRows[i] = append([]string(nil), row...)
			}
			for i, row := range copyRows {
				if len(row) < 2 {
					continue
				}
				switch change {
				case "missing":
					if row[0] == "TimePlot.Rolling" {
						copyRows = append(copyRows[:i], copyRows[i+1:]...)
						goto changed
					}
				case "bad_boolean":
					if row[0] == "TimePlot.ShowGrid" {
						row[1] = "maybe"
						goto changed
					}
				case "nonfinite":
					if row[0] == "TimePlot.BinMinutes" {
						row[1] = "NaN"
						goto changed
					}
				case "bad_version":
					if row[0] == "TimePlot.Schema" {
						row[1] = "2"
						goto changed
					}
				case "extra_value":
					if row[0] == "TimePlot.Schema" {
						copyRows[i] = append(row, "", "unexpected value")
						goto changed
					}
				case "bad_json":
					if row[0] == "TimePlot.AnimalCurves" {
						row[1] = "[invalid"
						goto changed
					}
				case "duplicate":
					if row[0] == "TimePlot.Title" {
						copyRows = append(copyRows[:i], append([][]string{row}, copyRows[i:]...)...)
						goto changed
					}
				}
			}
		changed:
			if err := addFile(&Dataset{}, "bad.csv", csvBytes(copyRows), "DMY"); err == nil {
				t.Fatal("invalid saved settings accepted")
			}
		})
	}
}

func TestTimePlotStateStyleUpdatesRefreshCSVWithoutChangingFilter(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d}
	t.Cleanup(a.cleanupTimeCSV)
	out, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(d, out); e != nil {
		t.Fatal(e)
	}
	oldID, snapshot := out.TemporaryCSV.ID, out.DataSource.SnapshotID
	c.Title = "Updated input title"
	c.PlotMetrics = []string{"rer", "feed"}
	c.Rolling = 2
	c.Width = 1200
	out, e = analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(d, out); e != nil {
		t.Fatal(e)
	}
	if out.DataSource.SnapshotID != snapshot || out.TemporaryCSV.ID == oldID {
		t.Fatal("style cache or filter reuse incorrect")
	}
	_, b, e := a.prepareTimeCSV(timeCSVRequest{FilterSnapshotID: snapshot})
	if e != nil {
		t.Fatal(e)
	}
	round := &Dataset{}
	if e = addFile(round, "last.csv", b, "DMY"); e != nil {
		t.Fatal(e)
	}
	if _, e = restoreTimePlotImport(round); e != nil {
		t.Fatal(e)
	}
	if round.TimeState.Config.Title != c.Title || round.TimeState.Config.Rolling != 2 || round.TimeState.Config.Width != 1200 || !reflect.DeepEqual(round.TimeState.Config.PlotMetrics, c.PlotMetrics) {
		t.Fatal("cached original/per-metric settings overwrote latest full drawing")
	}
	encoded, _ := json.Marshal(round.TimeState.Config)
	if strings.Contains(string(encoded), "Updated input title ·") {
		t.Fatal("multi-metric suffix compounded")
	}
}

func TestTimePlotStateAppliedRunsAndAllNon(t *testing.T) {
	for _, mode := range []string{"combine", "crop"} {
		t.Run(mode, func(t *testing.T) {
			tools := defaultCropTools()
			tools.Mode = mode
			tools.RunWindows = []RunWindowChoice{laterCropChoice()}
			d, _, e := prepareRuns(cropLongFixture(t), tools)
			if e != nil {
				t.Fatal(e)
			}
			c := defaultConfig()
			c.IntakeMode = d.Plan.IntakeMode
			c.Start = 1.5
			c.End = 22.25
			c.BinMinutes = 30
			c.Rolling = 3
			c.PlotMetrics = []string{"rer", "feed"}
			stateRoundTrip(t, d, c)
		})
	}
	t.Run("all_Non", func(t *testing.T) {
		d, c := sharedFilterFixture(t)
		c.Title = "留存绘图设置"
		c.Start = 1.25
		c.End = 20.75
		c.FontFamily = "Courier New"
		for _, s := range d.Subjects {
			c.Assignments = append(c.Assignments, Assignment{ID: s.ID, Group: -1, Mass: s.Mass})
		}
		a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
		t.Cleanup(a.cleanupTimeCSV)
		w := filterHTTP(t, a, "time-edits-complete", c)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		_, b, e := a.prepareTimeCSV(timeCSVRequest{FilterSnapshotID: a.filterSnapshot.Info.SnapshotID})
		if e != nil {
			t.Fatal(e)
		}
		round := &Dataset{}
		if e = addFile(round, "Non.csv", b, "DMY"); e != nil {
			t.Fatal(e)
		}
		if _, e = restoreTimePlotImport(round); e != nil {
			t.Fatal(e)
		}
		if round.TimeState.Config.Title != c.Title || round.TimeState.Config.Start != c.Start || round.TimeState.Config.FontFamily != c.FontFamily {
			t.Fatal("all-Non settings lost")
		}
		for _, s := range round.Subjects {
			if s.Group != -1 {
				t.Fatal("Non re-included")
			}
		}
	})
}
