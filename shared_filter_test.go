package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func datasetViewForTest(t *testing.T, d *Dataset) ([]byte, Config) {
	t.Helper()
	a := &app{data: d, source: d}
	w := httptest.NewRecorder()
	a.view(w, d)
	var v struct{ Config Config }
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	return w.Body.Bytes(), v.Config
}

func stageTimeForTest(t *testing.T, a *app, c Config) string {
	t.Helper()
	c.Metric = a.dataset().Metrics[0].Key
	c.Rolling = 1
	c.PlotMode = "group"
	c.ShowIndividual = false
	c.AnimalCurves = nil
	c.AllMetricsQC = true
	out, e := analyse(a.dataset(), c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(a.dataset(), out); e != nil {
		t.Fatal(e)
	}
	return out.DataSource.SnapshotID
}

func sharedFilterFixture(t *testing.T) (*Dataset, Config) {
	t.Helper()
	var b strings.Builder
	b.WriteString("Box,Animal No.,Weight [g]\n1,1,25\n2,2,25.1\n3,3,25.2\n4,4,25.3\n\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),Feed,Drink,Weight,Group\n")
	start := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	for subject := 1; subject <= 4; subject++ {
		counter := 0.
		for i := 0; i <= 48; i++ {
			at := start.Add(time.Duration(i) * 30 * time.Minute)
			vo, rer, mass, increment := 100+float64(subject), .8, 25+float64(subject-1)*.1-float64(i)*.001, .1
			if subject == 1 {
				switch i {
				case 10:
					rer = 1.5
				case 12:
					vo = 900
				case 14:
					increment = 2
				case 16:
					mass = 50
				}
			}
			counter += increment
			fmt.Fprintf(&b, "%s,%s,%d,%d,%g,80,%g,.4,%.12g,%.12g,%.12g,%d\n", at.Format("2006-01-02"), at.Format("15:04:05"), subject, subject, vo, rer, counter, float64(i)*.25, mass, (subject-1)/2)
		}
	}
	d := &Dataset{}
	if e := addFile(d, "filter_fixture.csv", []byte(b.String()), "YMD"); e != nil {
		t.Fatal(e)
	}
	c := defaultConfig()
	c.End = 24
	c.Light = 8
	c.Dark = 18
	c.IntakeMode = "cumulative"
	c.FilterRERRange = true
	c.RemoveOutliers = true
	c.BinMinutes = 30
	return d, c
}

func filterHTTP(t *testing.T, a *app, path string, value any) *httptest.ResponseRecorder {
	t.Helper()
	body, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	a.handler(w, httptest.NewRequest("POST", "http://"+a.host+"/"+a.token+"/api/"+path, bytes.NewReader(body)))
	return w
}

func TestSharedFilterPrerequisiteRawOptInAndSourceValidation(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	b := defaultBoxRequest()
	b.Config = c
	q := defaultQCRequest()
	q.Config = c
	q.DietKcalPerG = 3.5
	q.MinCoveragePercent = 0
	q.EndpointN = 1
	for _, test := range []struct {
		path  string
		value any
	}{{"boxplots", b}, {"box-data-csv", b}, {"qc", q}, {"qc-csv", q}} {
		w := filterHTTP(t, a, test.path, test.value)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "Time plots") {
			t.Fatal(test.path, w.Code, w.Body.String())
		}
	}
	b.UseRawData = true
	q.UseRawData = true
	for _, test := range []struct {
		path  string
		value any
	}{{"boxplots", b}, {"qc", q}} {
		w := filterHTTP(t, a, test.path, test.value)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		var result struct{ DataSource DataSourceInfo }
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.DataSource.Mode != "raw" || !result.DataSource.Verified {
			t.Fatal(w.Body.String())
		}
		if !strings.Contains(w.Body.String(), `"RemoveOutliers":false`) || !strings.Contains(w.Body.String(), `"FilterRERRange":false`) {
			t.Fatal("raw override still filtered")
		}
	}
	w := filterHTTP(t, a, "render", c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var result Analysis
	if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	if result.DataSource == nil || result.DataSource.RemovedRows != 4 || result.DataSource.MaskedCells != 0 || result.DataSource.BoundaryRows != 4 ||
		result.Summary["RERRangeExcludedRows"] != 1 || result.Summary["ThreeSDExcludedRows"] != 3 {
		t.Fatal(result.DataSource)
	}
	id := result.DataSource.SnapshotID
	b.UseRawData = false
	b.FilterSnapshotID = id
	q.UseRawData = false
	q.FilterSnapshotID = id
	for _, test := range []struct {
		path  string
		value any
	}{{"boxplots", b}, {"box-data-csv", b}, {"qc", q}, {"qc-csv", q}} {
		w := filterHTTP(t, a, test.path, test.value)
		if w.Code != 200 {
			t.Fatal(test.path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), id) {
			t.Fatal("source identity missing", test.path)
		}
	}
	b.Config.Start = 1
	if w = filterHTTP(t, a, "boxplots", b); w.Code != 400 || !strings.Contains(w.Body.String(), "陈旧") {
		t.Fatal(w.Code, w.Body.String())
	}
	b.Config = c
	b.FilterSnapshotID = "forged"
	if w = filterHTTP(t, a, "boxplots", b); w.Code != 400 {
		t.Fatal("forged source accepted")
	}
	// A plotting-only change reuses the immutable filter identity.
	c.Rolling = 2
	c.Metric = "feed"
	w = filterHTTP(t, a, "render", c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var rerender Analysis
	_ = json.Unmarshal(w.Body.Bytes(), &rerender)
	if rerender.DataSource.SnapshotID != id {
		t.Fatal("plot-only change invalidated preprocessing")
	}
	c.RemoveOutliers = false
	w = filterHTTP(t, a, "render", c)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = filterHTTP(t, a, "qc", q); w.Code != 400 {
		t.Fatal("old filter snapshot still accepted")
	}
	if w = filterHTTP(t, a, "load-time-template", nil); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if a.filterSnapshot != nil {
		t.Fatal("loading the template did not clear preprocessing state")
	}
	if _, e := a.getFilterSnapshot(id); e == nil {
		t.Fatal("data replacement retained filter")
	}
}

func TestSharedFilterCSVUsesOriginalReadingsAndKeepsQCBarriers(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	before, _ := json.Marshal(d.Records)
	id := stageTimeForTest(t, a, c)
	snapshot, e := a.getFilterSnapshot(id)
	if e != nil {
		t.Fatal(e)
	}
	w := filterHTTP(t, a, "clean-csv", map[string]string{"FilterSnapshotID": id})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(w.Body.Bytes(), []byte{0xef, 0xbb, 0xbf})))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	main := -1
	for i, row := range rows {
		if idx(row, "Date") >= 0 {
			main = i
			break
		}
	}
	if main < 0 || len(rows[main+2:]) != 188 {
		t.Fatal("wrong cleaned row count", main, len(rows))
	}
	header := rows[main]
	for _, row := range rows[main+2:] {
		if value(row, idx(header, "Animal No.")) != "R01:1" {
			continue
		}
		clock := value(row, idx(header, "Time"))
		switch clock {
		case "13:00:00", "14:00:00", "15:00:00", "16:00:00":
			t.Fatal("row was retained despite a RER, gas, feed or mass rejection", clock)
		case "15:30:00":
			near(t, number(value(row, idx(header, "Feed"))), .1, 1e-10)
		}
	}
	parsed, subjects, _, _, e := parseFile("cleaned.csv", w.Body.Bytes(), "R01", "DMY")
	if e != nil || len(parsed) != 188 || len(subjects) != 4 {
		t.Fatal(e, len(parsed), len(subjects))
	}
	selected, cc, e := a.selectAnalysisData(c, false, id)
	if e != nil {
		t.Fatal(e)
	}
	q := defaultQCRequest()
	q.Config = cc
	q.DietKcalPerG = 3.5
	q.EndpointN = 1
	q.MinCoveragePercent = 0
	report, e := makeQCReport(selected, q)
	if e != nil {
		t.Fatal(e)
	}
	found := 0
	for _, interval := range report.Intervals {
		if interval.ID != "R01:1" {
			continue
		}
		if interval.StartHour == 5 || interval.EndHour == 5 || interval.StartHour == 6 || interval.EndHour == 6 {
			if interval.Included {
				t.Fatal("integrated across rejected EE endpoint", interval)
			}
			found++
		}
		if interval.EndHour == 7 && interval.Included {
			t.Fatal("integrated rejected food interval")
		}
		if interval.EndHour == 7.5 {
			near(t, *interval.FoodG, .1, 1e-10)
		}
	}
	if found != 4 {
		t.Fatal("rejected rows disappeared as integration barriers", found)
	}
	if report.Subjects[0].MassRecords != 45 {
		t.Fatal("QC ignored shared whole-row exclusions", report.Subjects[0].MassRecords)
	}
	// CSV and Box agree on per-animal retained measurements, without rerunning QC.
	b := defaultBoxRequest()
	b.Config = cc
	b.Metrics = []string{"rer", "feed"}
	b.Period = "Overall"
	box, e := makeBoxReport(selected, b)
	if e != nil {
		t.Fatal(e)
	}
	for _, graph := range box.Graphs {
		for _, s := range graph.Phases[0].Subjects {
			if s.ID == "R01:1" && s.N != map[string]int{"rer": 44, "feed": 43}[graph.Metric] {
				t.Fatal("downstream fitted a different mask", graph.Metric, s.N)
			}
		}
	}
	for _, graph := range box.Graphs {
		for _, subject := range graph.Phases[0].Subjects {
			var values []float64
			for _, row := range parsed {
				if row.SourceSubject == subject.ID {
					if value, ok := row.Values[graph.Metric]; ok {
						values = append(values, value)
					}
				}
			}
			if len(values) != subject.N {
				t.Fatal("CSV and Box retained counts differ", graph.Metric, subject.ID, len(values), subject.N)
			}
			near(t, mean(values), subject.Value, 1e-11)
		}
	}
	plotConfig := c
	plotConfig.AllMetricsQC = true
	plotConfig.PlotMode = "individual"
	plotConfig.AnimalCurves = []AnimalCurve{{ID: "R01:1", Color: "#123456"}}
	plotConfig.Rolling = 12
	plot, e := analyse(d, plotConfig)
	if e != nil {
		t.Fatal(e)
	}
	if len(plot.Imputations) == 0 {
		t.Fatal("fixture did not exercise plot interpolation")
	}
	if e = a.publishFilterSnapshot(d, plot); e != nil {
		t.Fatal(e)
	}
	if plot.DataSource.SnapshotID != id {
		t.Fatal("plot interpolation changed preprocessing identity")
	}
	afterPlot := filterHTTP(t, a, "clean-csv", map[string]string{"FilterSnapshotID": id})
	beforeAnimals, beforeMeasurements := resultCSVRows(t, w.Body.Bytes())
	afterAnimals, afterMeasurements := resultCSVRows(t, afterPlot.Body.Bytes())
	beforeTable, _ := json.Marshal([]any{beforeAnimals, beforeMeasurements})
	afterTable, _ := json.Marshal([]any{afterAnimals, afterMeasurements})
	if !bytes.Equal(beforeTable, afterTable) {
		t.Fatal("rolling/interpolation changed cleaned measurements")
	}
	if !bytes.Contains(afterPlot.Body.Bytes(), []byte("TimePlot.Rolling,12")) {
		t.Fatal("latest drawing settings not saved")
	}
	if snapshot.Info.KeptRows != 188 {
		t.Fatal(snapshot.Info)
	}
	after, _ := json.Marshal(d.Records)
	if !bytes.Equal(before, after) {
		t.Fatal("raw values were destructively changed")
	}
}

func TestSharedFilterClearedByCombineApplyAndReset(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	id := stageTimeForTest(t, a, c)
	w := filterHTTP(t, a, "run-apply", defaultRunTools())
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if a.filterSnapshot != nil {
		t.Fatal("Combine application kept the old filter")
	}
	if _, e := a.getFilterSnapshot(id); e == nil {
		t.Fatal("old snapshot accepted after Combine")
	}
	stageTimeForTest(t, a, c)
	w = filterHTTP(t, a, "run-reset", map[string]int{})
	if w.Code != 200 || a.filterSnapshot != nil {
		t.Fatal("reset kept the prepared dataset's filter", w.Code)
	}
}

func TestSharedFilterCSVReimportPreservesIntakeAndDeletedGaps(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	id := stageTimeForTest(t, a, c)
	s, _ := a.getFilterSnapshot(id)
	b, e := cleanedSnapshotCSV(s)
	if e != nil {
		t.Fatal(e)
	}
	reimported := &Dataset{}
	if e = addFile(reimported, "cleaned.csv", b, "DMY"); e != nil {
		t.Fatal(e)
	}
	if len(reimported.Records) != 188 || len(reimported.Subjects) != 4 || reimported.Runs[0].InputIntakeMode != "interval" {
		t.Fatal("cleaned file reimport lost its data contract", reimported.Runs)
	}
	c = defaultConfig()
	c.End, c.Light, c.Dark, c.BinMinutes = 24, 8, 18, 30
	c.IntakeMode, c.Metric = "per-run", "feed"
	out, e := analyse(reimported, c)
	if e != nil {
		t.Fatal(e)
	}
	var feed []float64
	for _, row := range out.Readings {
		if row.Subject == "R01:R01:1" && row.Good["feed"] {
			feed = append(feed, row.Values["feed"])
		}
	}
	if len(feed) != 43 {
		t.Fatal("reimport differenced cleaned intake twice", len(feed))
	}
	near(t, mean(feed), .1, 1e-10)
	q := defaultQCRequest()
	q.Config, q.DietKcalPerG, q.EndpointN, q.MinCoveragePercent = c, 3.5, 1, 0
	report, e := makeQCReport(reimported, q)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, v := range report.Intervals {
		if v.ID == "R01:R01:1" && v.StartHour == 4.5 && v.EndHour == 5.5 {
			if v.Included || !strings.Contains(v.Reason, "已删除时点") {
				t.Fatal("reimport bridged deleted row", v)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("reimport gap fixture not exercised")
	}
	// Exporting a cleaned input again must retain its integration barrier.
	a = &app{data: reimported, source: reimported}
	id = stageTimeForTest(t, a, c)
	s, _ = a.getFilterSnapshot(id)
	b, e = cleanedSnapshotCSV(s)
	if e != nil {
		t.Fatal(e)
	}
	round, _, _, _, e := parseFile("again.csv", b, "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	gaps := 0
	for _, row := range round {
		if row.FilterGapBefore {
			gaps++
		}
	}
	if gaps != 4 {
		t.Fatal("second clean export lost the deleted-point marker", gaps)
	}
}

func TestThreeSDBoundaryRejectionIsWholeRow(t *testing.T) {
	at := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	c := defaultConfig()
	c.RemoveOutliers = true
	row := alignedRecord{Record: Record{Time: at, Values: map[string]float64{"vo2": 100, "feed": 2, "mass": 25}}}
	cuts := map[phaseKey]bounds{{0, true, "feed"}: {0, 1}}
	for key, good := range boundaryGood(row, c, cuts) {
		if good {
			t.Fatal("QC endpoint retained a reading after whole-row rejection", key)
		}
	}
	row.Values["feed"] = 1
	for key, good := range boundaryGood(row, c, cuts) {
		if !good {
			t.Fatal("QC endpoint rejected an inclusive threshold value or missing RER", key)
		}
	}
}
