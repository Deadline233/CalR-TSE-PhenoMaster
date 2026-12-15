package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"mime/multipart"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

func continuityCSV(start time.Time, hours float64, base float64, cumulative bool) []byte {
	var b strings.Builder
	b.WriteString("Box,Animal No.,Weight [g]\n1,101,25\n2,102,26\n\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),Feed,Drink,Weight,Group\n")
	for animal := 1; animal <= 2; animal++ {
		for i := 0; i <= int(hours*4); i++ {
			at := start.Add(time.Duration(i) * 15 * time.Minute)
			feed := .1 + base*.01
			if cumulative {
				feed = float64(i) * .1
			}
			fmt.Fprintf(&b, "%s,%s,%d,%d,%g,80,%g,.4,%.12g,.2,%d,%d\n", at.Format("2006-01-02"), at.Format("15:04:05"), 100+animal, animal, base+float64(i), .75+float64(animal)*.01+base*.001, feed, 24+animal, animal-1)
		}
	}
	return []byte(b.String())
}
func continuityFixture(t *testing.T, gapMinutes, secondHours float64, cumulative bool) (*Dataset, ContinuousRequest) {
	t.Helper()
	d := &Dataset{}
	start := mustTime("2026-11-01 08:00:00")
	for i, entry := range []struct {
		start       time.Time
		hours, base float64
	}{{start, 2, 10}, {start.Add(2 * time.Hour).Add(time.Duration(gapMinutes * float64(time.Minute))), secondHours, 20}} {
		if e := addFile(d, fmt.Sprintf("run%d.csv", i+1), continuityCSV(entry.start, entry.hours, entry.base, cumulative), "YMD"); e != nil {
			t.Fatal(e)
		}
		if cumulative {
			d.Runs[i].InputIntakeMode = "cumulative"
		} else {
			d.Runs[i].InputIntakeMode = "interval"
		}
	}
	c := defaultContinuousRequest()
	c.FirstRun = "R01"
	c.SecondRun = "R02"
	c.SameAnimalsConfirmed = true
	c.SourceHash = sourceFingerprint(d)
	return d, c
}

func TestContinuousShortGapAndBoundaryCases(t *testing.T) {
	for _, entry := range []struct {
		gap             float64
		points, discard int
	}{{0, 0, 2}, {1, 0, 0}, {15, 0, 0}, {30, 2, 0}, {59, 6, 0}, {60, 6, 0}} {
		t.Run(fmt.Sprint(entry.gap), func(t *testing.T) {
			d, c := continuityFixture(t, entry.gap, 2, false)
			before, _ := json.Marshal(d)
			out, p, e := prepareContinuous(d, c)
			if e != nil || !p.Ready {
				t.Fatal(p, e)
			}
			if p.Rule != "mark_short_gap" || p.InterruptRows != entry.points || p.DiscardedSecondRows != entry.discard || len(out.Runs) != 1 || len(out.Subjects) != 2 {
				t.Fatal(p)
			}
			if p.OutputRows != p.InputRows+entry.points-entry.discard {
				t.Fatal("row accounting", p)
			}
			for _, s := range out.Subjects {
				if s.ID != "R01:101" && s.ID != "R01:102" {
					t.Fatal("identity changed", s)
				}
				if s.Cage != "1" && s.Cage != "2" {
					t.Fatal("BOX renumbered")
				}
			}
			for _, r := range out.Records {
				if r.ContinuousInterrupt && len(r.Values) != 0 {
					t.Fatal("断点不应有测量值", r)
				}
			}
			b, e := continuousCSV(out, p)
			if e != nil {
				t.Fatal(e)
			}
			round := &Dataset{}
			if e = addFile(round, "continuous.csv", b, "DMY"); e != nil {
				t.Fatal(e)
			}
			interrupts := 0
			for _, r := range round.Records {
				if r.ContinuousInterrupt {
					interrupts++
				}
			}
			if interrupts != entry.points {
				t.Fatal("CSV lost interrupt marks")
			}
			after, _ := json.Marshal(d)
			if !bytes.Equal(before, after) {
				t.Fatal("source mutated")
			}
		})
	}
}

func TestContinuousLongGapClockCropAndIntake(t *testing.T) {
	d, c := continuityFixture(t, 53*60, 48, true)
	out, p, e := prepareContinuous(d, c)
	if e != nil || !p.Ready {
		t.Fatal(p, e)
	}
	if p.Rule != "stitch_at_clock_time" || p.SecondCutoff != "2026-11-04 10:00:00" || p.ShiftHours != -72 || p.InterruptRows != 0 || p.DiscardedSecondRows != 154 {
		t.Fatal(p)
	}
	near(t, p.Result.Hours, 31, 1e-12)
	found := false
	for _, r := range out.Records {
		if r.Subject == "R01:101" && r.SourceRun == "R02" {
			if !found {
				if stamp(r.Time) != "2026-11-01 10:15:00" || stamp(r.OriginalTime) != "2026-11-04 10:15:00" {
					t.Fatal("wrong stitch", r)
				}
				near(t, r.Values["feed"], .1, 1e-10)
				found = true
			}
		}
	}
	if !found {
		t.Fatal("no second segment")
	}
	// Source counters are differenced before prefix cutting; cumulative export
	// reconstitutes the one continuous logical run and retains exact increments.
	out.Plan.ExportDateOrder = "YMD"
	out.Plan.ExportFeedMode = "cumulative"
	b, e := continuousCSV(out, p)
	if e != nil {
		t.Fatal(e)
	}
	round := &Dataset{}
	if e = addFile(round, "saved.csv", b, "AUTO"); e != nil {
		t.Fatal(e)
	}
	interval := intervalSourceDataset(round, "per-run")
	for i, r := range interval.Records {
		v, ok := out.Records[i].Values["feed"]
		got, exists := r.Values["feed"]
		if ok != exists || ok && math.Abs(v-got) > 1e-10 {
			t.Fatal("intake changed on reimport", i, v, got)
		}
	}
}

func TestContinuousValidationStopsIncongruentRuns(t *testing.T) {
	for _, name := range []string{"reversed", "overlap", "cage", "animal", "missing_cage", "duplicate_cage", "short_second", "unconfirmed", "stale"} {
		t.Run(name, func(t *testing.T) {
			d, c := continuityFixture(t, 90, 48, false)
			switch name {
			case "reversed":
				c.FirstRun, c.SecondRun = c.SecondRun, c.FirstRun
			case "overlap":
				d.Runs[1].Start = "2026-11-01 09:00:00"
				c.SourceHash = sourceFingerprint(d)
			case "cage":
				d.Subjects[2].Cage = "9"
			case "animal":
				d.Subjects[2].Animal = "999"
			case "missing_cage":
				d.Subjects = d.Subjects[:3]
			case "duplicate_cage":
				d.Subjects[3].Cage = "1"
			case "short_second":
				d.Runs[1].End = stamp(mustTime(d.Runs[1].Start).Add(24 * time.Hour))
				c.SourceHash = sourceFingerprint(d)
			case "unconfirmed":
				c.SameAnimalsConfirmed = false
			case "stale":
				c.SourceHash = "stale"
			}
			out, p, e := prepareContinuous(d, c)
			if e == nil && p.Ready || out != nil {
				t.Fatal("invalid continuity accepted", p, e)
			}
			if name == "unconfirmed" && !p.AutomaticChecksPassed {
				t.Fatal("identity confirmation incorrectly hides automatic match results")
			}
		})
	}
}

func TestCropAnyTwoValuesAndSingleRunMode(t *testing.T) {
	d, _ := continuityFixture(t, 30, 2, false)
	for _, basis := range []string{"start_end", "start_duration", "end_duration"} {
		t.Run(basis, func(t *testing.T) {
			c := defaultCropTools()
			c.Runs = []RunChoice{{ID: "R01", Use: true, Start: 0, End: runDuration(d.Runs[0]), Order: 1}}
			c.CombineRange = "overlap"
			hours := 1.
			v := RunWindowChoice{Run: "R01", Basis: basis}
			switch basis {
			case "start_end":
				v.Start, v.End = "2026-11-01T09:00:00", "2026-11-01T10:00:00"
			case "start_duration":
				v.Start, v.DurationHours = "2026-11-01T09:00:00", &hours
			case "end_duration":
				v.End, v.DurationHours = "2026-11-01T10:00:00", &hours
			}
			c.RunWindows = []RunWindowChoice{v}
			out, p, e := prepareRuns(d, c)
			if e != nil {
				t.Fatal(e)
			}
			if out.Plan.CombineRange != "custom" || out.Plan.Alignment != "absolute" || len(out.Records) != 10 || !p.Ready {
				t.Fatal(out.Plan, p)
			}
			for _, r := range out.Records {
				if r.Time.Before(mustTime("2026-11-01 09:00:00")) || r.Time.After(mustTime("2026-11-01 10:00:00")) {
					t.Fatal("wrong crop")
				}
			}
		})
	}
	for _, v := range []RunWindowChoice{{Start: "2026-11-01T09:00:00"}, {Start: "2026-11-01T09:00:00", DurationHours: ptr(-1)}, {Start: "2026-11-01T09:00:00", End: "2026-11-01T10:00:00", DurationHours: ptr(2)}} {
		if _, e := normalizeCropWindow(v); e == nil {
			t.Fatal("invalid two-value window accepted", v)
		}
	}
}

func postCropBatch(t *testing.T, a *app, files map[string][]byte, mode string) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	if mode != "" {
		_ = form.WriteField("importMode", mode)
	}
	i := 0
	for name, data := range files {
		i++
		_ = form.WriteField(fmt.Sprintf("dateOrder%d", i), "YMD")
		_ = form.WriteField(fmt.Sprintf("intake%d", i), "interval")
		f, e := form.CreateFormFile("files", name)
		if e != nil {
			t.Fatal(e)
		}
		_, _ = f.Write(data)
	}
	_ = form.Close()
	r := httptest.NewRequest("POST", "http://"+a.host+"/"+a.token+"/api/crop-import", &b)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	a.handler(w, r)
	return w
}
func TestCropBatchesAppendAtomicallyAndReplaceExplicitly(t *testing.T) {
	a := &app{host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	first := continuityCSV(mustTime("2026-11-01 08:00:00"), 2, 10, false)
	second := continuityCSV(mustTime("2026-11-02 08:00:00"), 2, 20, false)
	third := continuityCSV(mustTime("2026-11-03 08:00:00"), 2, 30, false)
	if w := postCropBatch(t, a, map[string][]byte{"first.csv": first}, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	old := a.sourceDataset()
	oldBytes, _ := json.Marshal(old.Records)
	if w := postCropBatch(t, a, map[string][]byte{"second.csv": second, "third.csv": third}, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if len(a.data.Runs) != 3 || len(a.data.Subjects) != 6 || len(a.data.Records) != 54 {
		t.Fatal("batch replaced earlier runs")
	}
	after, _ := json.Marshal(old.Records)
	if !bytes.Equal(after, oldBytes) {
		t.Fatal("append mutated old dataset")
	}
	for _, data := range []map[string][]byte{{"duplicate.csv": first}, {"new.csv": continuityCSV(mustTime("2026-11-04 08:00:00"), 2, 40, false), "bad.csv": []byte("bad,data\n")}} {
		before := a.data
		copyInputs := map[string][]byte{}
		for k, v := range before.Inputs {
			copyInputs[k] = v
		}
		if w := postCropBatch(t, a, data, ""); w.Code != 400 {
			t.Fatal("invalid append accepted")
		}
		if a.data != before || !reflect.DeepEqual(before.Inputs, copyInputs) {
			t.Fatal("failed batch changed source")
		}
	}
	if w := postCropBatch(t, a, map[string][]byte{"new.csv": third}, "replace"); w.Code != 200 || len(a.data.Runs) != 1 {
		t.Fatal("explicit replacement failed", w.Body.String())
	}
}

func TestContinuousInterruptAndTimeCSVRestoration(t *testing.T) {
	d, c := continuityFixture(t, 30, 2, false)
	for i := range d.Records {
		r := &d.Records[i]
		if r.Subject == "R02:101" && stamp(r.Time) == d.Runs[1].Start {
			delete(r.Values, "feed")
		}
	}
	out, p, e := prepareContinuous(d, c)
	if e != nil || !p.Ready {
		t.Fatal(p, e)
	}
	for _, r := range out.Records {
		if r.ContinuousInterrupt && len(r.Values) != 0 {
			t.Fatal("interrupt rows must stay empty", r)
		}
	}
	plot := defaultConfig()
	plot.End = p.Result.Hours + .25
	plot.BinMinutes = 15
	plot.Rolling = 2
	plot.PlotMetrics = []string{"rer", "feed"}
	_, round, _, _ := stateRoundTrip(t, out, plot)
	count := 0
	for _, r := range round.Records {
		if r.ContinuousInterrupt {
			count++
		}
	}
	if count != p.InterruptRows {
		t.Fatal("Time CSV lost continuous interrupt flags")
	}
}

func TestCropAppendKeepsRestoredRunNumberNamespace(t *testing.T) {
	d := &Dataset{}
	first := continuityCSV(mustTime("2026-11-01 08:00:00"), 2, 10, false)
	if e := addFile(d, "first.csv", first, "YMD"); e != nil {
		t.Fatal(e)
	}
	d.Runs[0].ID = "R05"
	for i := range d.Subjects {
		d.Subjects[i].Run = "R05"
		d.Subjects[i].ID = strings.Replace(d.Subjects[i].ID, "R01:", "R05:", 1)
	}
	for i := range d.Records {
		d.Records[i].Run = "R05"
		d.Records[i].Subject = strings.Replace(d.Records[i].Subject, "R01:", "R05:", 1)
	}
	c := defaultConfig()
	c.End = 2.25
	c.BinMinutes = 15
	out, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	b, e := cleanedSnapshotCSV(&FilterSnapshot{Source: d, Config: out.Config, PlotConfig: out.TimeRequest, Rows: out.Readings})
	if e != nil {
		t.Fatal(e)
	}
	round := &Dataset{}
	if e = addFile(round, "saved.csv", b, "DMY"); e != nil {
		t.Fatal(e)
	}
	if _, e = restoreTimePlotImport(round); e != nil {
		t.Fatal(e)
	}
	a := &app{data: round, source: round, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	second := continuityCSV(mustTime("2026-11-02 08:00:00"), 2, 20, false)
	if w := postCropBatch(t, a, map[string][]byte{"second.csv": second}, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if len(a.data.Runs) != 2 || a.data.Runs[0].ID != "R05" || a.data.Runs[1].ID != "R06" {
		t.Fatal("restored Run IDs collide", a.data.Runs)
	}
}
