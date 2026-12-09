package main

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

type pairTestFile struct {
	Name string
	Data []byte
}

func postPairTest(t *testing.T, a *app, files []pairTestFile, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, f := range files {
		part, e := w.CreateFormFile("files", f.Name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = part.Write(f.Data); e != nil {
			t.Fatal(e)
		}
	}
	for k, v := range fields {
		if e := w.WriteField(k, v); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/import-pair", &b)
	r.Header.Set("Content-Type", w.FormDataContentType())
	out := httptest.NewRecorder()
	a.handler(out, r)
	return out
}
func TestCalRStandardMassAndMissingSubjectFallback(t *testing.T) {
	text := "subject.id,subject.mass,cage,Date.Time,vo2,vco2,ee,rer,feed,feed.acc,drink,drink.acc,xytot\n1,25,1,2026-10-16 08:00:00,100,80,.4,.8,.2,100,.1,50,5\n2,26,2,2026-10-16 08:00:00,110,88,.44,.8,.3,200,.2,60,6\nNA,27,3,2026-10-16 08:00:00,120,96,.48,.8,.4,300,.3,70,7\nNA,28,4,2026-10-16 08:00:00,130,104,.52,.8,.5,400,.4,80,8\n"
	rows, subs, run, _, e := parseFile("standard.CalR", []byte(text), "R01", "AUTO")
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 4 || len(subs) != 4 || run.Format != "CalR Data" || run.FeedInputMode != "interval" {
		t.Fatal(rows, subs, run)
	}
	for i, s := range subs {
		near(t, s.Mass, float64(25+i), 1e-12)
		if strings.Contains(s.ID, "NA") {
			t.Fatal("missing IDs merged cages", s)
		}
	}
	near(t, rows[0].Values["feed"], .2, 1e-12)
}
func TestPairImportKeepsTwoFilesWithIndependentDateOrders(t *testing.T) {
	a := &app{host: "127.0.0.1:8080", token: "test"}
	first := []byte("Date,Time,Animal No.,Box,RER,Weight\n10/16/2026,08:00,1,1,.8,25\n10/16/2026,09:00,1,1,.9,25\n")
	second := []byte("Date,Time,Animal No.,Box,RER,Weight\n20/11/2026,08:00,1,1,.8,26\n20/11/2026,09:00,1,1,.9,26\n")
	w := postPairTest(t, a, []pairTestFile{{"same.csv", first}, {"same.csv", second}}, map[string]string{"dateOrder1": "MDY", "dateOrder2": "DMY", "intake1": "interval", "intake2": "cumulative"})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	d := a.sourceDataset()
	if len(d.Runs) != 2 || len(d.Subjects) != 2 || len(d.Records) != 4 || len(d.Inputs) != 2 {
		t.Fatal(d)
	}
	if d.Runs[0].DateOrder != "MDY" || d.Runs[1].DateOrder != "DMY" || d.Runs[1].InputIntakeMode != "cumulative" {
		t.Fatal(d.Runs)
	}
	if d.Subjects[0].ID == d.Subjects[1].ID {
		t.Fatal("same animal numbers collapsed")
	}
	var view struct{ Config Config }
	if e := json.Unmarshal(w.Body.Bytes(), &view); e != nil {
		t.Fatal(e)
	}
	if view.Config.IntakeMode != "per-run" {
		t.Fatal(view.Config.IntakeMode)
	}
	out, p, e := prepareRuns(d, defaultRunTools())
	if e != nil || len(out.Records) != 4 || p.OutputAnimals != 2 {
		t.Fatal(p, e)
	}
}
func TestMixedCSVCalRIntakeModesSurviveMergeAndExport(t *testing.T) {
	calr := []byte("subject.id,subject.mass,cage,Date.Time,vo2,rer,feed,feed.acc,drink\n1,25,1,2026-10-16 08:00:00,100,.8,NA,10,.1\n1,25,1,2026-10-16 08:01:00,100,.8,NA,10.2,.2\n1,25,1,2026-10-16 08:02:00,100,.8,NA,10.5,.3\n")
	tse := []byte("Date,Time,Animal No.,Box,RER,Weight,Feed1,Drink1\n11/20/2026,08:00,1,1,.8,26,100,50\n11/20/2026,08:01,1,1,.8,26,100.4,50.1\n11/20/2026,08:02,1,1,.8,26,100.9,50.3\n")
	a := &app{host: "127.0.0.1:8080", token: "test"}
	w := postPairTest(t, a, []pairTestFile{{"first.CalR", calr}, {"second.csv", tse}}, map[string]string{"dateOrder1": "AUTO", "dateOrder2": "MDY", "intake1": "auto", "intake2": "cumulative"})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	d := a.sourceDataset()
	if d.Runs[0].FeedInputMode != "cumulative" || d.Runs[0].DrinkInputMode != "interval" {
		t.Fatal(d.Runs[0])
	}
	cfg := defaultConfig()
	cfg.End = 1
	cfg.IntakeMode = "per-run"
	cfg.Metric = "feed"
	x, e := analyse(d, cfg)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *x.Means[0].Overall, .25, 1e-12)
	near(t, *x.Means[1].Overall, .45, 1e-12)
	cfg.Metric = "drink"
	x, e = analyse(d, cfg)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *x.Means[0].Overall, .2, 1e-12)
	near(t, *x.Means[1].Overall, .15, 1e-12)
	plan := defaultRunTools()
	plan.IntakeMode = "per-run"
	out, p, e := prepareRuns(d, plan)
	if e != nil {
		t.Fatal(e)
	}
	b := preparedCSV(out, "per-run")
	rr, _, _, _, e := parseFile("combined.csv", b, "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	var feeds, drinks []float64
	for _, r := range rr {
		if v, ok := r.Values["feed"]; ok {
			feeds = append(feeds, v)
		}
		if v, ok := r.Values["drink"]; ok {
			drinks = append(drinks, v)
		}
	}
	near(t, mean(feeds), .35, 1e-12)
	near(t, mean(drinks), .18, 1e-12)
	report := string(runProcessingReport(d, out, *out.Plan, p))
	if !strings.Contains(report, "按各源文件与变量") || !strings.Contains(report, "读取格式：CalR Data") {
		t.Fatal(report)
	}
	// The original raw values remain available; per-run conversion is not destructive.
	near(t, d.Records[0].Values["feed"], 10, 1e-12)
}
func TestPairImportFailureIsAtomicAndRejectsSessionData(t *testing.T) {
	d := requireDemo(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	valid := []byte("Date,Time,Animal No.,Box,RER\n10/16/2026,08:00,1,1,.8\n10/16/2026,09:00,1,1,.9\n")
	session := []byte(",group1,group2,group_names,xrange,light,Total.Mass,id\n1,1,2,Vehicle,1,6,25,1\n")
	for _, files := range [][]pairTestFile{{{"one.csv", valid}}, {{"one.csv", valid}, {"session.csv", session}}, {{"one.csv", valid}, {"duplicate.CalR", valid}}, {{"one.csv", valid}, {"binary.CalR", []byte{'P', 'K', 3, 4, 0}}}} {
		w := postPairTest(t, a, files, map[string]string{"dateOrder1": "MDY", "dateOrder2": "AUTO"})
		if w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
		if a.dataset() != d || a.sourceDataset() != d {
			t.Fatal("failed second file replaced active data")
		}
	}
	w := postPairTest(t, a, []pairTestFile{{"one.csv", valid}, {"session.csv", session}}, nil)
	if !strings.Contains(w.Body.String(), "Session") {
		t.Fatal(w.Body.String())
	}
}
