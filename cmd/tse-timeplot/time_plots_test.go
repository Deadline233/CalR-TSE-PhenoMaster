package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func diagnosticFixture(metric string, points []Point) *Analysis {
	c := defaultConfig()
	c.Start = 0
	c.End = .5
	c.BinMinutes = 5
	c.Light = 8
	c.Dark = 18
	c.Metric = metric
	c.PlotMode = "individual"
	c.SampleAnalysis = true
	return &Analysis{Config: c, Reference: "2026-11-01 08:00:00", Individuals: []Individual{{ID: "R01:1", Group: 0, Points: points}}, Means: []SubjectMean{{ID: "R01:1", Run: "R01"}}}
}

func TestSampleDiagnosticsRenderedPointsAndMergedEvents(t *testing.T) {
	a := diagnosticFixture("rer", []Point{{X: 0, Mean: ptr(.7)}, {X: 5. / 60, Mean: ptr(1.2), ImputedBins: 1}, {X: 10. / 60, Mean: ptr(.7)}, {X: 15. / 60}, {X: 20. / 60}, {X: 25. / 60, Mean: ptr(1.1)}})
	rows, events := diagnoseSamples(a)
	r := rows[0]
	if r.ValidPoints != 4 || r.ImputedPoints != 1 || r.MissingPoints != 2 || r.GapEpisodes != 1 {
		t.Fatal(r)
	}
	near(t, r.MissingMinutes, 10, 1e-10)
	if r.FluctuationCount == nil || *r.FluctuationCount != 1 || r.DayHighCount == nil || *r.DayHighCount != 2 {
		t.Fatal(r)
	}
	near(t, *r.FluctuationMinutes, 10, 1e-10)
	near(t, *r.DayHighMinutes, 4, 1e-10)
	if len(events) != 4 {
		t.Fatal("gap, merged fluctuation, continuous and isolated daytime episodes", events)
	}
	// The raw series is intentionally different: only the actually plotted
	// points, including declared interpolation, can determine these diagnostics.
	a.Individuals[0].Raw = []Point{{X: 0, Mean: ptr(99)}}
	again, _ := diagnoseSamples(a)
	if again[0].MissingPoints != 2 || *again[0].FluctuationCount != 1 {
		t.Fatal(again)
	}
}

func TestSampleDiagnosticsStrictThresholdWindowAndGaps(t *testing.T) {
	for _, tc := range []struct {
		name            string
		x, delta        float64
		gap, assessable bool
		count           int
	}{
		{"exact threshold", .25, .48, false, true, 0},
		{"exact 15 minutes", .25, .4801, false, true, 1},
		{"beyond 15 minutes", .250001, .8, false, false, 0},
		{"missing point barrier", .2, .8, true, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			points := []Point{{X: 0, Mean: ptr(.7)}}
			if tc.gap {
				points = append(points, Point{X: .1})
			}
			points = append(points, Point{X: tc.x, Mean: ptr(.7 + tc.delta)})
			r, _ := diagnoseSamples(diagnosticFixture("rer", points))
			if tc.assessable != (r[0].FluctuationCount != nil) {
				t.Fatal(r[0])
			}
			if tc.assessable && *r[0].FluctuationCount != tc.count {
				t.Fatal(r[0])
			}
		})
	}
}

func TestSampleDiagnosticsDaylightCrossingAndNonRERCSV(t *testing.T) {
	a := diagnosticFixture("rer", []Point{{X: 0, Mean: ptr(1.1)}, {X: 20. / 60, Mean: ptr(1.1)}})
	a.Reference = "2026-11-01 17:50:00"
	r, _ := diagnoseSamples(a)
	if *r[0].DayHighCount != 1 {
		t.Fatal(r[0])
	}
	near(t, *r[0].DayHighMinutes, 10, 1e-10)
	a.Reference = "2026-11-01 18:50:00"
	a.Config.Light = 19
	a.Config.Dark = 7
	r, _ = diagnoseSamples(a)
	near(t, *r[0].DayHighMinutes, 10, 1e-10)
	a.Config.Metric = "vo2"
	a.Config.PlotMetrics = []string{"vo2"}
	r, _ = diagnoseSamples(a)
	if r[0].FluctuationCount != nil || r[0].DayHighCount != nil {
		t.Fatal("non-RER got RER events")
	}
	a.SampleDiagnostics = r
	data := sampleDiagnosticsCSV(a)
	if bytes.Contains(data, []byte("RER_fluctuation")) || bytes.Contains(data, []byte("daylight_RER")) {
		t.Fatal("non-RER export reports RER columns")
	}
}

func TestTimePlotsSixMetricsSharedFilteringAndCSV(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	c.PlotMetrics = append([]string(nil), timeMetricKeys...)
	c.PlotMode = "individual"
	c.SampleAnalysis = true
	c.MissingMode = "preserve"
	c.AnimalCurves = []AnimalCurve{{ID: "R01:1", Color: "#2563EB"}, {ID: "R01:2", Color: "#E38B2C"}}
	w := filterHTTP(t, a, "render", c)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var out Analysis
	if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
		t.Fatal(e)
	}
	if len(out.TimePlots) != 6 || len(out.SampleDiagnostics) != 12 || out.DataSource == nil || !out.DataSource.Verified {
		t.Fatal(len(out.TimePlots), len(out.SampleDiagnostics), out.DataSource)
	}
	for _, g := range out.TimePlots {
		if g.Error != "" || !strings.Contains(g.SVG, "font-family=\"Arial,") {
			t.Fatal(g.Metric, g.Error)
		}
	}
	for _, r := range out.SampleDiagnostics {
		if r.ID == "R01:1" && r.Metric == "rer" {
			if r.MissingPoints != 4 || r.FluctuationCount != nil {
				t.Fatal("shared whole-row exclusions or coarse-grid status incorrect", r)
			}
		}
	}
	id := out.DataSource.SnapshotID
	w = filterHTTP(t, a, "sample-analysis-csv", map[string]interface{}{"Config": c, "FilterSnapshotID": id})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	rd := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(w.Body.Bytes(), []byte{0xef, 0xbb, 0xbf})))
	rows, e := rd.ReadAll()
	if e != nil || len(rows) != 13 {
		t.Fatal(e, len(rows))
	}
	for _, r := range rows[1:] {
		if value(r, idx(rows[0], "filter_snapshot_id")) != id || value(r, idx(rows[0], "source_verified")) != "true" {
			t.Fatal("CSV used a different filter", r)
		}
	}
	// Each plotted metric is independently vector-exportable. A style-only
	// change preserves the preprocessing identity used by Box/QC.
	c.FontFamily = "Times New Roman"
	c.Rolling = 2
	w = filterHTTP(t, a, "render", c)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.DataSource.SnapshotID != id {
		t.Fatal("plot styles changed filtering identity")
	}
	w = filterHTTP(t, a, "sample-analysis-csv", map[string]interface{}{"Config": c, "FilterSnapshotID": "forged"})
	if w.Code != 400 {
		t.Fatal("accepted forged source")
	}
	c.PlotMode = "group"
	c.ShowIndividual = false
	w = filterHTTP(t, a, "render", c)
	if w.Code != 400 {
		t.Fatal("sample analysis allowed without individual curves")
	}
}

func TestTimePlotsBundleMetricsAndSampleAudit(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.End = 2
	c.PlotMetrics = []string{"rer", "feed"}
	c.PlotMode = "individual"
	c.SampleAnalysis = true
	c.AnimalCurves = []AnimalCurve{{ID: "R01:1", Color: "#2563EB"}}
	a := &app{data: d, source: d}
	out, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(d, out); e != nil {
		t.Fatal(e)
	}
	b, e := makeBundle(d, out)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	files := map[string][]byte{}
	for _, f := range z.File {
		r, _ := f.Open()
		files[f.Name], _ = io.ReadAll(r)
		r.Close()
	}
	for _, name := range []string{"cleaned_data.csv", "data_source.json", "font_selection.json", "sample_analysis.csv", "sample_analysis_events.csv", "timeplots/rer/timeplot.svg", "timeplots/rer/timeplot.pdf", "timeplots/feed/timeplot.svg", "timeplots/feed/timeplot.pdf", "timeplots_index.json"} {
		if len(files[name]) == 0 {
			t.Fatal("missing", name)
		}
	}
	if !bytes.Equal(files["sample_analysis.csv"], sampleDiagnosticsCSV(out)) {
		t.Fatal("bundle and standalone summary differ")
	}
}

func TestIndependentPlotStylesPreserveAnalysisAndFonts(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d}
	id := stageTimeForTest(t, a, c)
	c.FontFamily = "Times New Roman"
	c.PlotTitle = "Custom study"
	c.PlotXLabel = "Custom X"
	c.PlotYLabel = "Custom Y"
	c.Width = 1200
	c.PlotYMin = ptr(.6)
	c.PlotYMax = ptr(1.4)
	selected, cc, e := a.selectAnalysisData(c, false, id)
	if e != nil {
		t.Fatal("plot style invalidated source", e)
	}
	b := defaultBoxRequest()
	b.Config = cc
	b.Metrics = []string{"rer"}
	b.Period = "Overall"
	r, e := makeBoxReport(selected, b)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(r.Graphs[0].SVG, "font-family=\"Times New Roman,") || !strings.Contains(r.Graphs[0].SVG, "Custom study") || !strings.Contains(r.Graphs[0].SVG, "Custom X") || !strings.Contains(r.Graphs[0].SVG, "Custom Y") {
		t.Fatal("Box styles not applied")
	}
	near(t, r.Graphs[0].MinY, .6, 1e-12)
	near(t, r.Graphs[0].MaxY, 1.4, 1e-12)
	q := defaultQCRequest()
	q.Config = cc
	q.DietKcalPerG = 3.5
	q.EndpointN = 1
	q.MinCoveragePercent = 0
	qc, e := makeQCReport(selected, q)
	if e != nil {
		t.Fatal(e)
	}
	for _, g := range qc.Graphs {
		if !strings.Contains(g.SVG, "font-family=\"Times New Roman,") || !strings.Contains(g.SVG, "Custom study") {
			t.Fatal("QC styles missing", g.Key)
		}
	}
	plan := defaultRunTools()
	plan.FontFamily = "Courier New"
	_, preview, e := prepareRuns(d, plan)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(preview.BeforeSVG, "font-family=\"Courier New,") || !strings.Contains(preview.AfterSVG, "font-family=\"Courier New,") {
		t.Fatal("Combine font missing")
	}
	for _, family := range chartFamilies {
		if !validFontFamily(family) {
			t.Fatal(family)
		}
	}
	if validFontFamily("unknown; bad-font") {
		t.Fatal("arbitrary font accepted")
	}
	font := chooseChartFont("Arial")
	if font.has == nil || !font.has('A') || font.has('\U0010ffff') {
		t.Fatal("invalid glyph lookup")
	}
	pdf, e := boxPDF(r.Graphs[0], r.Request)
	if e != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatal(e)
	}
}
