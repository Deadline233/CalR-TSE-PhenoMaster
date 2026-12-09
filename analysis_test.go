package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func near(t *testing.T, got, want, eps float64) {
	t.Helper()
	if !finite(got) || math.Abs(got-want) > eps {
		t.Fatalf("got %.15g, want %.15g ± %g", got, want, eps)
	}
}
func requireDemo(t *testing.T) *Dataset {
	t.Helper()
	d, e := syntheticTestDataset()
	if e != nil {
		t.Fatal(e)
	}
	return d
}
func TestCSVFormats(t *testing.T) {
	src := "Box;Animal No.;Weight [g]\n1;鼠一;26,5\n\nDate;Time;Animal No.;Box;VO2(3);VCO2(3);H(3);Feed\n;;;;[ml/min];[ml/min];[kJ/h];[g]\n04/05/2026;11:20:30;鼠一;1;2;1,6;4,184;0,1\n04/05/2026;11:30:30;鼠一;1;2;1,8;4,184;0,2\n"
	u := utf16.Encode([]rune(src))
	b := []byte{0xff, 0xfe}
	for _, v := range u {
		b = append(b, byte(v), byte(v>>8))
	}
	r, s, run, w, e := parseFile("utf16.csv", b, "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	if len(r) != 2 || len(s) != 1 || run.Delimiter != ";" || run.Encoding != "UTF-16" || len(w) != 1 {
		t.Fatalf("%v %v %v %v", r, s, run, w)
	}
	if r[0].Time.Month() != time.May || r[0].Time.Day() != 4 {
		t.Fatal(r[0].Time)
	}
	near(t, s[0].Mass, 26.5, 1e-9)
	near(t, r[0].Values["vo2"], 120, 1e-9)
	near(t, r[0].Values["rer"], .8, 1e-9)
	near(t, r[0].Values["ee"], 1, 1e-9)
	q, e := parseTime("04/05/2026", "11:20", "MDY")
	if e != nil || q.Month() != time.April || q.Day() != 5 {
		t.Fatal(q, e)
	}
	if _, e := parseTime("31/02/2026", "11:20", "DMY"); e == nil {
		t.Fatal("invalid date accepted")
	}
	_, _, _, _, e = parseFile("bad.csv", []byte("animal,value\n1,2\n"), "R01", "DMY")
	if e == nil {
		t.Fatal("invalid format accepted")
	}
	r, _, _, w, e = parseFile("normalized.csv", []byte("Date,Time,Animal No.,VO2(1),RER\n03/01/2026,09:00,1,4000,.8\n"), "R01", "DMY")
	if e != nil || len(w) != 1 {
		t.Fatal(e, w)
	}
	if _, ok := r[0].Values["vo2"]; ok {
		t.Fatal("normalized VO2 used")
	}
	r, _, _, w, e = parseFile("units.csv", []byte("Date,Time,Animal No.,VO2 [ml/min],VCO2 [ml/min]\n03/01/2026,09:00,1,2,1.6\n"), "R01", "DMY")
	if e != nil {
		t.Fatal(e, w)
	}
	near(t, r[0].Values["vo2"], 120, 1e-9)
}
func TestRollingCompleteWindows(t *testing.T) {
	var p []Point
	for i := 0; i < 15; i++ {
		p = append(p, Point{X: float64(i) + .5, Mean: ptr(float64(i)), SEM: ptr(float64(i) / 10), N: 3})
	}
	for m := 1; m <= 12; m++ {
		o := rolling(p, m, "center")
		if len(o) != 16-m {
			t.Fatal(m, len(o))
		}
		near(t, *o[0].Mean, float64(m-1)/2, 1e-12)
		near(t, o[0].X, float64(m)/2, 1e-12)
		near(t, *o[0].SEM, float64(m-1)/20, 1e-12)
		z := rolling(p, m, "trailing")
		near(t, z[0].X, float64(m)-.5, 1e-12)
	}
	p[7].Mean = nil
	for i, q := range rolling(p, 3, "center") {
		if i <= 7 && i+2 >= 7 {
			if q.Mean != nil {
				t.Fatal("missing bin bridged", i)
			}
		} else if q.Mean == nil {
			t.Fatal("unexpected gap", i)
		}
	}
	if len(rolling(p[:2], 3, "center")) != 0 {
		t.Fatal("incomplete edge window")
	}
}
func TestAlignmentEqualAnimalWeightAndNoFixedRERCutoff(t *testing.T) {
	d := &Dataset{}
	s1 := "Date,Time,Animal No.,RER\n01/10/2026,09:00,1,0.5\n01/10/2026,09:02,1,0.7\n01/10/2026,09:00,2,1.4\n01/10/2026,09:00,3,0.8\n01/10/2026,09:00,4,0.9\n"
	s2 := strings.ReplaceAll(s1, "01/10/2026", "05/10/2026")
	if e := addFile(d, "one.csv", []byte(s1), "DMY"); e != nil {
		t.Fatal(e)
	}
	if e := addFile(d, "two.csv", []byte(s2), "DMY"); e != nil {
		t.Fatal(e)
	}
	c := defaultConfig()
	c.End = 1
	for _, s := range d.Subjects {
		g := 0
		if s.Animal == "3" || s.Animal == "4" {
			g = 1
		}
		c.Assignments = append(c.Assignments, Assignment{s.ID, g, 0})
	}
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if a.Summary["AnimalsA"] != 4 || a.Summary["AnimalsB"] != 4 || len(a.Excluded) != 0 {
		t.Fatal(a.Summary, a.Excluded)
	}
	near(t, *a.Series[0].Raw[0].Mean, 1, 1e-12)
	c.Align = "absolute"
	r, _, _ := alignData(d, c)
	if len(r) != 5 {
		t.Fatal("absolute date alignment", len(r))
	}
	c.Align = "elapsed"
	r, ref, _ := alignData(d, c)
	if len(r) != 10 {
		t.Fatal("elapsed alignment", len(r))
	}
	if ref.Hour() != 9 || !lightAt(ref, c) {
		t.Fatal("elapsed alignment lost reference clock phase", ref)
	}
}

func TestNoCompleteRollingWindow(t *testing.T) {
	d := &Dataset{}
	src := "Date,Time,Animal No.,RER\n01/10/2026,09:00,1,.8\n01/10/2026,09:20,1,.9\n"
	if e := addFile(d, "gaps.csv", []byte(src), "DMY"); e != nil {
		t.Fatal(e)
	}
	c := defaultConfig()
	c.MissingMode = "preserve"
	c.End = 1
	c.Rolling = 2
	if _, e := analyse(d, c); e == nil || !strings.Contains(e.Error(), "完整滚动窗口") {
		t.Fatal("all-missing smoothed curve accepted", e)
	}
}
func TestThreeSDGasLinkingAndStatisticsDoNotUseSmoothing(t *testing.T) {
	d := requireDemo(t)
	d.Records[20].Values["vo2"] = 10000
	tm := stamp(d.Records[20].Time)
	id := d.Records[20].Subject
	c := defaultConfig()
	c.End = 72
	c.RemoveOutliers = true
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	found := map[string]bool{}
	for _, x := range a.Excluded {
		if x.Subject == id && x.Time == tm {
			found[x.Metric] = true
		}
	}
	for _, m := range []string{"rer", "vo2", "vco2", "ee"} {
		if !found[m] {
			t.Fatal("linked exclusion missing", m)
		}
	}
	c.Rolling = 12
	b, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if *a.Stats[0].P != *b.Stats[0].P || *a.Means[0].Overall != *b.Means[0].Overall {
		t.Fatal("smoothing changed statistics")
	}
}
func TestStatisticsReferences(t *testing.T) {
	near(t, tP(2.5, 11), .029506374087364163, 1e-12)
	near(t, tCritical(11), 2.200985160091639, 1e-10)
	var rows []SubjectMean
	for i, v := range []float64{.75, .8, .85, .89, .88, .92} {
		g := 0
		if i >= 3 {
			g = 1
		}
		rows = append(rows, SubjectMean{Group: g, Overall: ptr(v)})
	}
	r := compareMeans(rows, "Overall", false)
	near(t, *r.Difference, .09666666666666657, 1e-12)
	near(t, *r.P, .03652426712246461, 1e-12)
	near(t, *r.Low, .009848787481970905, 1e-11)
	near(t, *r.High, .18348454585136223, 1e-11)
	if r.DF != 4 {
		t.Fatal(r.DF)
	}
	rows[0].Mass = 25
	if compareMeans(rows, "Overall", true).P != nil {
		t.Fatal("missing mass accepted")
	}
	x := [][]float64{{1, 0, 1}, {1, 0, 2}, {1, 0, 3}, {1, 1, 1}, {1, 1, 2}, {1, 1, 3}}
	y := []float64{2.1, 3.8, 6.1, 5.2, 7.1, 8.9}
	f, e := ols(x, y)
	if e != nil {
		t.Fatal(e)
	}
	near(t, f.Beta[1], 3.0666666666666664, 1e-12)
}

func TestMassAdjustedModelsAgainstSciPy(t *testing.T) {
	masses := []float64{22, 23, 24, 25, 23, 24, 25, 26}
	cases := []struct {
		name                                   string
		y                                      []float64
		interactionP, difference, p, low, high float64
		df                                     int
	}{
		{"parallel", []float64{80.1, 81.3, 85.2, 88.7, 86.5, 90.2, 91.1, 93.7}, .2667593693441265, 3.94, .0029100005071885575, 2.0691532155328014, 5.810846784467185, 5},
		{"interaction", []float64{80.1, 81.3, 85.2, 88.7, 81.5, 88.2, 97.1, 105.7}, .0007053222714538696, 3.74, .005127960636718584, 1.871924870884634, 5.608075129115386, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rows []SubjectMean
			for i, v := range tc.y {
				g := 0
				if i >= 4 {
					g = 1
				}
				rows = append(rows, SubjectMean{Group: g, Mass: masses[i], Overall: ptr(v)})
			}
			r := compareMeans(rows, "Overall", true)
			if r.P == nil || r.InteractionP == nil || r.DF != tc.df {
				t.Fatal(r)
			}
			near(t, *r.InteractionP, tc.interactionP, 1e-10)
			near(t, *r.Difference, tc.difference, 1e-10)
			near(t, *r.P, tc.p, 1e-10)
			near(t, *r.Low, tc.low, 1e-9)
			near(t, *r.High, tc.high, 1e-9)
			stat, diag := compareCalRBoxMeans(rows, "Overall", true)
			if diag.InitialLines == nil || diag.FinalLines == nil {
				t.Fatal("Missing group regression lines")
			}
			near(t, *diag.ReferenceMass, 24, 1e-10)
			near(t, diag.InitialLines[0].Slope, 2.97, 1e-10)
			heading := "Selected ANCOVA"
			if tc.name == "parallel" {
				near(t, diag.InitialLines[1].Slope, 2.25, 1e-10)
				for _, line := range diag.FinalLines {
					near(t, line.Slope, 2.61, 1e-10)
				}
			} else {
				heading = "Selected GLM"
				near(t, diag.FinalLines[1].Slope, 8.15, 1e-10)
			}
			phase := BoxPhase{Period: "Overall", Stats: stat, Diagnostics: diag}
			for _, row := range rows {
				phase.Subjects = append(phase.Subjects, BoxSubject{Group: row.Group, Mass: row.Mass, Value: *row.Overall})
			}
			graph := BoxGraph{Key: "vo2", Metric: "vo2", Label: "VO2", Unit: "mL/h", Phases: []BoxPhase{phase}}
			req := defaultBoxRequest()
			svg := regressionSVG(graph, phase, req)
			for _, label := range []string{heading, modelPText(stat.P), modelPText(stat.InteractionP), "Total body mass (g)"} {
				if !strings.Contains(svg, label) {
					t.Fatal("Missing figure label", label)
				}
			}
			graph.RegressionSVG = map[string]string{"Overall": svg}
			res := httptest.NewRecorder()
			serveRegression(res, &BoxReport{Request: req, Graphs: []BoxGraph{graph}}, "vo2", "Overall", true)
			if res.Code != 200 || !strings.HasPrefix(res.Body.String(), "%PDF") {
				t.Fatal("Invalid regression PDF")
			}
		})
	}
}
func TestExportsAndHTTP(t *testing.T) {
	d := requireDemo(t)
	c := defaultConfig()
	c.Rolling = 5
	c.ShowGrid = true
	c.Title = "双组 RER 时间曲线"
	c.GroupNames = [2]string{"对照组", "实验组"}
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(a.SVG, "<image") || !strings.Contains(a.SVG, "对照组") || !strings.Contains(a.SVG, "实验组") {
		t.Fatal("non-vector SVG or missing labels")
	}
	dec := xml.NewDecoder(strings.NewReader(a.SVG))
	for {
		_, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal("SVG XML:", e)
		}
	}
	b, e := makeBundle(d, a)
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
		if f.Name == "timeplot.svg" || f.Name == "timeplot.pdf" || f.Name == "statistics.csv" || f.Name == "plot_data.csv" {
			r, e := f.Open()
			if e != nil {
				t.Fatal(e)
			}
			v, e := io.ReadAll(r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			if f.Name == "timeplot.pdf" && !bytes.HasPrefix(v, []byte("%PDF-")) {
				t.Fatal("invalid PDF")
			}
		}
	}
	for _, n := range []string{"settings.json", "timeplot.svg", "timeplot.pdf", "animal_means.csv", "statistics.csv", "plot_data.csv", "excluded_data.csv", "selected_metric_readings.csv", "analysis_notes.txt"} {
		if !names[n] {
			t.Fatal("missing export", n)
		}
	}
	app := &app{data: d, token: "testtoken", host: "127.0.0.1:8080"}
	body, _ := json.Marshal(c)
	req := httptest.NewRequest("POST", "http://127.0.0.1:8080/testtoken/api/render", bytes.NewReader(body))
	w := httptest.NewRecorder()
	app.handler(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "对照组") {
		t.Fatal(w.Code, w.Body.String())
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:8080/testtoken/api/render", bytes.NewReader(body))
	req.Header.Set("Origin", "http://example.com")
	w = httptest.NewRecorder()
	app.handler(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	part, _ := mw.CreateFormFile("files", "input.csv")
	_, _ = part.Write([]byte("Date,Time,Animal No.,RER\n03/01/2026,09:00,1,.8\n03/01/2026,09:10,1,.9\n"))
	_ = mw.WriteField("dateOrder", "DMY")
	_ = mw.Close()
	req = httptest.NewRequest("POST", "http://127.0.0.1:8080/testtoken/api/import", &form)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w = httptest.NewRecorder()
	app.handler(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "2026-01-03 09:00:00") {
		t.Fatal(w.Code, w.Body.String())
	}
	fmt.Println("Verified vectors, Chinese font, complete bundle, render endpoint and TSE upload endpoint.")
}
func TestParameterValidation(t *testing.T) {
	c := defaultConfig()
	c.Rolling = 13
	if c.validate() == nil {
		t.Fatal("rolling limit")
	}
	c = defaultConfig()
	c.End = c.Start
	if c.validate() == nil {
		t.Fatal("invalid window")
	}
	c = defaultConfig()
	c.Colors[0] = "red"
	if c.validate() == nil {
		t.Fatal("invalid color")
	}
	if labelNumber(2.5, 2.5) != "2.5" || labelNumber(.025, .025) != "0.025" {
		t.Fatal("axis tick rounding")
	}
	d := &Dataset{}
	s := []byte("Date,Time,Animal No.,RER\n03/01/2026,09:00,1,.8\n")
	if e := addFile(d, "one.csv", s, "DMY"); e != nil {
		t.Fatal(e)
	}
	if e := addFile(d, "duplicate.csv", s, "DMY"); e == nil {
		t.Fatal("duplicate file accepted")
	}
}

func TestCalRAdditionalEndpointsImportedAndCompared(t *testing.T) {
	var source strings.Builder
	source.WriteString("Date,Time,Animal No.,Box,Group,RER,Weight,TempC,TempT,SumR+L,SumR+L,XT+YT,xyamb\n,,,,,,[kg],[°C],[°C],[Cnts],[cm],[Cnts],[Cnts]\n")
	for i := 1; i <= 8; i++ {
		for j := 0; j < 2; j++ {
			fmt.Fprintf(&source, "01/10/2026,09:%02d,%d,%d,%d,0.82,%g,22,%g,%d,%d,%d,%d\n", j*10, i, i, (i-1)/4, float64(20+i)/1000, 36+float64(i)/10, i, i*3, i*2, i)
		}
	}
	d := &Dataset{}
	if err := addFile(d, "additional.csv", []byte(source.String()), "DMY"); err != nil {
		t.Fatal(err)
	}
	req := defaultBoxRequest()
	req.Period = "Overall"
	req.Config.End = 1
	req.Metrics = []string{"bodytemp", "wheel", "wheelturns", "activity", "ambulation"}
	for _, s := range d.Subjects {
		req.Config.Assignments = append(req.Config.Assignments, Assignment{s.ID, s.Group, s.Mass})
	}
	for i := 0; i < 2; i++ {
		r, err := makeBoxReport(d, req)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range r.Graphs {
			p := g.Phases[0]
			if p.Stats.P == nil || !strings.HasPrefix(p.Stats.Method, "ANOVA:") || len(g.RegressionSVG) != 0 || p.Stats.InteractionP != nil {
				t.Fatal(g.Metric, p.Stats)
			}
			for _, s := range p.Subjects {
				if s.ID == "R01:1" {
					want := map[string]float64{"bodytemp": 36.1, "wheel": .03, "wheelturns": 1, "activity": 2, "ambulation": 1}[g.Metric]
					near(t, s.Value, want, 1e-8)
					near(t, s.Mass, 21, 1e-8)
				}
			}
		}
		if i == 0 {
			data := preparedCSV(d, "interval")
			d = &Dataset{}
			if err := addFile(d, "roundtrip.csv", data, "DMY"); err != nil {
				t.Fatal(err)
			}
		}
	}
}
