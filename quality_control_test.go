package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"mime/multipart"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

func qcFixture() *Dataset {
	d := &Dataset{Runs: []Run{{ID: "R01", File: "qc.csv", Interval: 60, InputIntakeMode: "cumulative"}}, Metrics: []Metric{metricFor("rer"), metricFor("ee"), metricFor("feed"), metricFor("mass")}, Inputs: map[string][]byte{}}
	ref := time.Date(2026, 11, 1, 8, 0, 0, 0, time.UTC)
	for animal := 0; animal < 2; animal++ {
		id := []string{"R01:1", "R01:2"}[animal]
		d.Subjects = append(d.Subjects, Subject{ID: id, Animal: []string{"1", "2"}[animal], Cage: []string{"1", "2"}[animal], Run: "R01", Group: animal, Mass: 20 + float64(animal)})
		for i, h := range []float64{0, 1, 2, 4} {
			d.Records = append(d.Records, Record{Subject: id, Run: "R01", Time: ref.Add(time.Duration(h * float64(time.Hour))), Row: animal*10 + i, Values: map[string]float64{"mass": 20 + float64(animal) + float64(2*i), "feed": []float64{0, 1, 3, 6}[i], "ee": []float64{.5, 1, 2, 4}[i], "rer": .9}})
		}
	}
	return d
}
func qcRequestFixture() QCRequest {
	r := defaultQCRequest()
	r.Config.End = 4
	r.Config.IntakeMode = "cumulative"
	r.DietKcalPerG = 3
	r.EndpointN = 1
	return r
}
func TestQCPairedIntegrationUnitsAndEndpointMeans(t *testing.T) {
	d := qcFixture()
	r := qcRequestFixture()
	q, e := makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if len(q.Subjects) != 2 || len(q.Graphs) != 3 {
		t.Fatal(q.Summary, len(q.Graphs))
	}
	if !strings.Contains(q.Graphs[1].SVG, "no smoothing") || !strings.Contains(q.Graphs[2].SVG, "no gap extrapolation") {
		t.Fatal("QC detail footers do not describe their actual calculation")
	}
	for _, s := range q.Subjects {
		near(t, *s.DeltaMass, 6, 1e-12)
		near(t, *s.MatchedFoodG, 6, 1e-12)
		near(t, *s.EnergyIntake, 18, 1e-12)
		near(t, *s.EnergyExpenditure, 8.25, 1e-12)
		near(t, *s.EnergyBalance, 9.75, 1e-12)
		near(t, s.CoveragePercent, 100, 1e-10)
		if !s.Plottable || s.ValidIntervals != 3 {
			t.Fatal(s)
		}
	}
	r.EndpointN = 5
	q, e = makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if q.Subjects[0].EndpointNUsed != 2 {
		t.Fatal("end sets overlap")
	}
	near(t, *q.Subjects[0].MassStart, 21, 1e-12)
	near(t, *q.Subjects[0].MassEnd, 25, 1e-12)
	near(t, *q.Subjects[0].DeltaMass, 4, 1e-12)
	r.Config.PlotMode = "individual"
	r.Config.AnimalCurves = make([]AnimalCurve, 9)
	r.Config.Rolling = 12
	r.Config.BinMinutes = 17
	other, e := makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(other.Subjects, q.Subjects) {
		t.Fatal("time drawing controls changed QC")
	}
}
func TestQCMissingDataCoverageGapsAndCumulativeCounter(t *testing.T) {
	t.Run("missing_EE", func(t *testing.T) {
		d := qcFixture()
		delete(d.Records[1].Values, "ee")
		r := qcRequestFixture()
		q, e := makeQCReport(d, r)
		if e != nil {
			t.Fatal(e)
		}
		s := q.Subjects[0]
		near(t, *s.MatchedFoodG, 3, 1e-12)
		near(t, *s.EnergyIntake, 9, 1e-12)
		near(t, *s.EnergyExpenditure, 6, 1e-12)
		near(t, s.CoveragePercent, 50, 1e-12)
		if s.Plottable {
			t.Fatal("partial data passed 95% display threshold")
		}
		r.MinCoveragePercent = 50
		q, e = makeQCReport(d, r)
		if e != nil || !q.Subjects[0].Plottable {
			t.Fatal(e)
		}
	})
	t.Run("long_gap", func(t *testing.T) {
		r := qcRequestFixture()
		r.MaxGapMinutes = 90
		q, e := makeQCReport(qcFixture(), r)
		if e != nil {
			t.Fatal(e)
		}
		s := q.Subjects[0]
		near(t, *s.EnergyIntake, 9, 1e-12)
		near(t, *s.EnergyExpenditure, 2.25, 1e-12)
		near(t, s.CoveragePercent, 50, 1e-12)
	})
	t.Run("missing_counter", func(t *testing.T) {
		d := qcFixture()
		delete(d.Records[1].Values, "feed")
		q, e := makeQCReport(d, qcRequestFixture())
		if e != nil {
			t.Fatal(e)
		}
		near(t, *q.Subjects[0].MatchedFoodG, 3, 1e-12)
		near(t, q.Subjects[0].CoveragePercent, 50, 1e-12)
	})
	t.Run("source_boundary", func(t *testing.T) {
		d := qcFixture()
		d.Runs = append(d.Runs, Run{ID: "R02", Interval: 60, InputIntakeMode: "cumulative"})
		d.Records[2].Run = "R02"
		d.Records[3].Run = "R02"
		r := qcRequestFixture()
		r.Config.Align = "absolute"
		q, e := makeQCReport(d, r)
		if e != nil {
			t.Fatal(e)
		}
		s := q.Subjects[0]
		near(t, *s.EnergyIntake, 12, 1e-12)
		near(t, *s.EnergyExpenditure, 6.75, 1e-12)
		near(t, s.CoveragePercent, 75, 1e-12)
	})
}
func TestQCMassRecordModesManualOverridesAndNoStaticFallback(t *testing.T) {
	d := qcFixture()
	for i := 0; i < 4; i++ {
		d.Records[i].Values["mass"] = 21
	}
	r := qcRequestFixture()
	r.EndpointN = 5
	q, e := makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *q.Subjects[0].DeltaMass, 0, 1e-12)
	if q.Subjects[0].MassUpdates != 1 {
		t.Fatal(q.Subjects[0])
	}
	r.EndpointMode = "updates"
	q, e = makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if q.Subjects[0].DeltaMass != nil {
		t.Fatal("a single update was counted twice")
	}
	r.UseManualMass = true
	r.ManualMassChanges = []QCMassValue{{"R01:1", -2}}
	q, e = makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *q.Subjects[0].DeltaMass, -2, 1e-12)
	if q.Subjects[0].Diagnosis != "方向不一致，需核查" || q.Subjects[1].DeltaMass != nil || len(d.Subjects) != 2 {
		t.Fatal("QC flag deleted an animal or silently fell back", q.Subjects)
	}
	r = qcRequestFixture()
	for i := range d.Records {
		delete(d.Records[i].Values, "mass")
	}
	q, e = makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if q.Subjects[0].DeltaMass != nil || q.Subjects[0].MassRecords != 0 {
		t.Fatal("static subject mass was used as changing mass")
	}
	r = qcRequestFixture()
	r.DietBySubject = []QCDietValue{{"R01:1", 4}}
	q, e = makeQCReport(qcFixture(), r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *q.Subjects[0].EnergyIntake, 24, 1e-12)
	near(t, *q.Subjects[1].EnergyIntake, 18, 1e-12)
}
func TestQCWholeRowRERMaskUsesPairedIntervalsAndKeepsSources(t *testing.T) {
	d := qcFixture()
	d.Records[1].Values["rer"] = 1.5
	before, _ := json.Marshal(d)
	r := qcRequestFixture()
	r.Config.FilterRERRange = true
	q, e := makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *q.Subjects[0].MatchedFoodG, 3, 1e-12)
	near(t, *q.Subjects[0].EnergyExpenditure, 6, 1e-12)
	if q.Subjects[0].MassRecords != 3 {
		t.Fatal("RER whole-row rule did not mask weight")
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(before, after) {
		t.Fatal("source mutated")
	}
	r = qcRequestFixture()
	r.DietKcalPerG = math.MaxFloat64
	if _, e = makeQCReport(d, r); e == nil {
		t.Fatal("energy overflow accepted")
	}
}
func TestQCMetadataCSVTemplatesAndAtomicValidation(t *testing.T) {
	d := qcFixture()
	for _, b := range []string{"3.5", "kcal_per_g\n3.5\n"} {
		v, e := parseQCMetadata(d, "diet", "diet.csv", []byte(b))
		if e != nil || v.DefaultDensity == nil || *v.DefaultDensity != 3.5 {
			t.Fatal(e, v)
		}
	}
	v, e := parseQCMetadata(d, "diet", "diet.csv", []byte("subject.id;kcal_per_g\nR01:1;3.5\n2;4\n"))
	if e != nil || len(v.Diet) != 2 || v.Diet[1].ID != "R01:2" {
		t.Fatal(e, v)
	}
	m, e := parseQCMetadata(d, "mass", "mass.csv", []byte("subject.id,delta_mass_g\n1,0\n2,-1.2\n"))
	if e != nil || len(m.Mass) != 2 || m.Mass[0].DeltaMass != 0 || m.Metadata.SHA256 == "" {
		t.Fatal(e, m)
	}
	for _, b := range []string{"subject.id,kcal_per_g\n1,3\n1,4\n", "subject.id,kcal_per_g\nwrong,3\n", "subject.id,kcal_per_g\n1,-1\n"} {
		if _, e := parseQCMetadata(d, "diet", "bad.csv", []byte(b)); e == nil {
			t.Fatal("bad metadata accepted", b)
		}
	}
	template, e := qcTemplate(d, "mass")
	if e != nil || !bytes.Contains(template, []byte("delta_mass_g")) || !bytes.Contains(template, []byte("R01:2")) {
		t.Fatal(e)
	}
	d.Subjects = append(d.Subjects, Subject{ID: "R02:1", Animal: "1", Cage: "1"})
	if _, e := parseQCMetadata(d, "mass", "ambiguous.csv", []byte("subject.id,delta_mass_g\n1,1.2\n")); e == nil || !strings.Contains(e.Error(), "多个Run") {
		t.Fatal(e)
	}
}
func TestQCBundleAPIAndUniqueSVGClips(t *testing.T) {
	d := qcFixture()
	r := qcRequestFixture()
	q, e := makeQCReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	clips := map[string]bool{}
	expr := regexp.MustCompile("<clipPath id=\"([^\"]+)\"")
	for _, g := range q.Graphs {
		m := expr.FindStringSubmatch(g.SVG)
		if len(m) != 2 || clips[m[1]] {
			t.Fatal("SVG clip IDs collide between charts", m)
		}
		clips[m[1]] = true
	}
	b, e := qcBundle(d, q)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	pdfs := 0
	found := false
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, ".pdf") {
			pdfs++
			x, _ := f.Open()
			p, _ := io.ReadAll(x)
			x.Close()
			if !bytes.HasPrefix(p, []byte("%PDF")) || bytes.Contains(p, []byte("/Subtype /Image")) {
				t.Fatal("raster PDF")
			}
		}
		if f.Name == "qc_subject_summary.csv" {
			found = true
			x, _ := f.Open()
			p, _ := io.ReadAll(x)
			x.Close()
			rows, e := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(p, []byte{0xef, 0xbb, 0xbf}))).ReadAll()
			if e != nil || len(rows) != 3 {
				t.Fatal(e, len(rows))
			}
		}
	}
	if pdfs != 3 || !found {
		t.Fatal(pdfs, found)
	}
	app := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	r.FilterSnapshotID = stageTimeForTest(t, app, r.Config)
	data, _ := json.Marshal(r)
	req := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/qc", bytes.NewReader(data))
	w := httptest.NewRecorder()
	app.handler(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"EnergyBalance\":9.75") {
		t.Fatal(w.Code, w.Body.String())
	}
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	_ = writer.WriteField("kind", "diet")
	file, _ := writer.CreateFormFile("file", "diet.csv")
	_, _ = file.Write([]byte("kcal_per_g\n3.5\n"))
	writer.Close()
	req = httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/qc-import", &form)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w = httptest.NewRecorder()
	app.handler(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"DefaultDensity\":3.5") {
		t.Fatal(w.Code, w.Body.String())
	}
}
