package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func individualConfig() Config {
	c := defaultConfig()
	c.End = 48
	c.BinMinutes = 60
	c.Light = 8
	c.Dark = 18
	c.PlotMode = "individual"
	c.AnimalCurves = []AnimalCurve{{"R01:8", "#123456"}, {"R01:1", "#987654"}}
	return c
}
func TestIndividualRollingIsPerAnimalAndPreservesStatistics(t *testing.T) {
	d := dailyFixture(t, 48)
	c := individualConfig()
	base := c
	base.PlotMode = "group"
	b, e := analyse(d, base)
	if e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"center", "trailing"} {
		for m := 1; m <= 12; m++ {
			c.Rolling = m
			c.RollMode = mode
			a, e := analyse(d, c)
			if e != nil {
				t.Fatal(e)
			}
			if len(a.Individuals) != 2 || a.Individuals[0].ID != "R01:8" || a.Individuals[0].Color != "#123456" {
				t.Fatal(a.Individuals)
			}
			if !reflect.DeepEqual(a.Stats, b.Stats) || !reflect.DeepEqual(a.Means, b.Means) {
				t.Fatal("selection/rolling changed statistical population")
			}
			for _, ind := range a.Individuals {
				if len(ind.Raw) != 48 || len(ind.Points) != 49-m {
					t.Fatal(len(ind.Raw), len(ind.Points))
				}
				for i, p := range ind.Points {
					sum := 0.
					for j := i; j < i+m; j++ {
						sum += *ind.Raw[j].Mean
					}
					near(t, *p.Mean, sum/float64(m), 1e-12)
					x := float64(i) + float64(m)/2
					if mode == "trailing" {
						x = float64(i+m) - .5
					}
					near(t, p.X, x, 1e-12)
					if p.SEM != nil || p.N != 1 {
						t.Fatal("individual curve has an animal SEM or incorrect n")
					}
				}
			}
			if strings.Contains(a.SVG, "Group A (n=") || !strings.Contains(a.SVG, "R01:8") || !strings.Contains(a.SVG, "#123456") {
				t.Fatal("not an individual-only annotated chart")
			}
		}
	}
	// Unselected extreme values cannot expand the individual-only y-axis.
	for i := range d.Records {
		if d.Records[i].Subject == "R01:7" {
			d.Records[i].Values["rer"] = 1000
		}
	}
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if a.MaxY > 2 {
		t.Fatal("y-range includes unselected group curve", a.MaxY)
	}
}
func TestIndividualSelectionValidationAndLegacyOverlayBound(t *testing.T) {
	d := dailyFixture(t, 48)
	c := individualConfig()
	cases := []struct {
		name, match string
		curves      []AnimalCurve
		exclude     bool
	}{
		{"empty", "1–8", []AnimalCurve{}, false},
		{"nine", "最多绘制8", make([]AnimalCurve, 9), false},
		{"duplicate", "重复", []AnimalCurve{{"R01:1", "#123456"}, {"R01:1", "#654321"}}, false},
		{"unknown", "不在当前", []AnimalCurve{{"missing", "#123456"}}, false},
		{"excluded", "不纳入", []AnimalCurve{{"R01:1", "#123456"}}, true},
		{"color", "颜色", []AnimalCurve{{"R01:1", "red"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x := c
			x.AnimalCurves = tc.curves
			if tc.exclude {
				x.Assignments = []Assignment{{"R01:1", -1, 0}}
			}
			if _, e := analyse(d, x); e == nil || !strings.Contains(e.Error(), tc.match) {
				t.Fatal(e)
			}
		})
	}
	legacy, e := syntheticTestDataset()
	if e != nil {
		t.Fatal(e)
	}
	x := defaultConfig()
	x.ShowIndividual = true
	x.AnimalCurves = nil
	a, e := analyse(legacy, x)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Individuals) != 8 || len(a.Config.AnimalCurves) != 8 {
		t.Fatal("legacy overlay exceeded cap", len(a.Individuals))
	}
}
func TestIndividualMissingBinsQCAndEndpointFollowLastValidPoint(t *testing.T) {
	d := dailyFixture(t, 48)
	c := individualConfig()
	c.MissingMode = "preserve"
	c.Rolling = 3
	c.FilterRERRange = true
	for i := range d.Records {
		r := &d.Records[i]
		h := int(r.Time.Sub(d.Records[0].Time).Hours())
		if r.Subject == "R01:1" && h == 12 {
			r.Values["rer"] = 1.5
		}
		if r.Subject == "R01:1" && h == 14 {
			delete(r.Values, "rer")
		}
		if r.Subject == "R01:8" && h >= 18 {
			delete(r.Values, "rer")
		}
	}
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.ExcludedTimepoints) != 1 {
		t.Fatal(a.ExcludedTimepoints)
	}
	for _, ind := range a.Individuals {
		for i, p := range ind.Points {
			good := true
			for j := i; j < i+3; j++ {
				if ind.Raw[j].Mean == nil {
					good = false
				}
			}
			if (p.Mean != nil) != good {
				t.Fatal("rolling bridged a gap", ind.ID, i)
			}
		}
	}
	labels := curveEndLabels(a, boundsForChart(a))
	if len(labels) != 2 {
		t.Fatal(labels)
	}
	for _, l := range labels {
		if l.ID == "R01:8" {
			b := boundsForChart(a)
			want := b.Left + 16.5/48*(b.Right-b.Left)
			near(t, l.End.X, want, 1e-10)
		}
	}
	// One selected animal can be absent without silently drawing another ID.
	for i := range d.Records {
		if d.Records[i].Subject == "R01:8" {
			delete(d.Records[i].Values, "rer")
		}
	}
	a, e = analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Individuals) != 1 || a.Individuals[0].ID != "R01:1" || !strings.Contains(strings.Join(a.Warnings, " "), "R01:8") {
		t.Fatal(a.Individuals, a.Warnings)
	}
	c.AnimalCurves = c.AnimalCurves[:1]
	if _, e = analyse(d, c); e == nil || !strings.Contains(e.Error(), "完整滚动窗口") {
		t.Fatal(e)
	}
}
func TestIndividualEndpointLabelsSeparateAndPreserveFullIDs(t *testing.T) {
	d := dailyFixture(t, 48)
	c := individualConfig()
	c.Width = 500
	c.Height = 280
	c.AnimalCurves = nil
	for i, s := range d.Subjects {
		c.AnimalCurves = append(c.AnimalCurves, AnimalCurve{s.ID, animalPalette[i]})
	}
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	for i := range a.Individuals {
		a.Individuals[i].ID = "R01:动物<&>VeryLongIdentifier_" + strings.Repeat("x", 15) + string(rune('A'+i))
		for j := range a.Individuals[i].Points {
			a.Individuals[i].Points[j].Mean = ptr(.8)
		}
		// A final partial bin may have its nominal center just beyond End.
		a.Individuals[i].Points[len(a.Individuals[i].Points)-1].X = c.End + .01
	}
	a.MinY = .7
	a.MaxY = .9
	if e = fitAnimalLabels(a); e != nil {
		t.Fatal(e)
	}
	b := boundsForChart(a)
	labels := curveEndLabels(a, b)
	if len(labels) != 8 {
		t.Fatal(len(labels))
	}
	for i, l := range labels {
		if l.End.X < b.Left || l.End.X > b.Right {
			t.Fatal("endpoint outside plot", l.End)
		}
		if l.Top < b.Top-1e-8 || l.Top+l.Height > b.Bottom+1e-8 || strings.Join(l.Lines, "") != l.ID {
			t.Fatal("clipped/truncated ID", l, b)
		}
		if i > 0 && labels[i-1].Top+labels[i-1].Height+3.9 > l.Top {
			t.Fatal("overlapping end labels")
		}
	}
	svg := renderSVG(a)
	if !strings.Contains(svg, "&lt;&amp;&gt;") || strings.Contains(svg, "动物<&>") {
		t.Fatal("unescaped SVG ID")
	}
	pdf, e := renderPDF(a)
	if e != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || bytes.Contains(pdf, []byte("/Subtype /Image")) {
		t.Fatal(e, "not a vector PDF")
	}
}
func TestIndividualBundleAndHTTPKeepSelectedValuesAndColors(t *testing.T) {
	d := dailyFixture(t, 48)
	c := individualConfig()
	c.Rolling = 3
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	packed, e := makeBundle(d, a)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, f := range z.File {
		if f.Name == "individual_plot_data.csv" {
			found = true
			r, _ := f.Open()
			v, _ := io.ReadAll(r)
			r.Close()
			rows, e := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(v, []byte{0xef, 0xbb, 0xbf}))).ReadAll()
			if e != nil {
				t.Fatal(e)
			}
			if len(rows) != 189 {
				t.Fatal(len(rows))
			}
			for _, row := range rows[1:] {
				if row[0] != "R01:1" && row[0] != "R01:8" {
					t.Fatal("unselected curve exported", row)
				}
				if row[2] != "#123456" && row[2] != "#987654" {
					t.Fatal(row)
				}
			}
		}
	}
	if !found {
		t.Fatal("no individual CSV")
	}
	app := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	call := func(x Config) *httptest.ResponseRecorder {
		data, _ := json.Marshal(x)
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/render", bytes.NewReader(data))
		w := httptest.NewRecorder()
		app.handler(w, req)
		return w
	}
	w := call(c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Color":"#123456"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	c.AnimalCurves = make([]AnimalCurve, 9)
	w = call(c)
	if w.Code == 200 || !strings.Contains(w.Body.String(), "最多绘制8") {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestIndividualTimeSelectionDoesNotRestrictDailyBoxes(t *testing.T) {
	d := dailyFixture(t, 168)
	r := dailyRequest()
	r.Config.PlotMode = "individual"
	r.Config.AnimalCurves = make([]AnimalCurve, 9)
	info, e := getBoxDays(d, r)
	if e != nil || len(info.Windows) != 7 {
		t.Fatal(e)
	}
	b, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if len(b.Graphs) != 7 || b.Graphs[0].Phases[0].Stats.N != [2]int{4, 4} {
		t.Fatal("time selection changed box analysis")
	}
}
