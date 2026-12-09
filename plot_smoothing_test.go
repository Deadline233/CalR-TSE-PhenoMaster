package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestBoundedLinearInterpolationAndNoMutation(t *testing.T) {
	raw := []Point{{X: 0}, {X: 1, Mean: ptr(2), SEM: ptr(.2), N: 4}, {X: 2}, {X: 3}, {X: 4, Mean: ptr(8), SEM: ptr(.8), N: 4}, {X: 5}}
	saved := append([]Point(nil), raw...)
	pts, fills := fillShortPlotGaps(raw, []uint64{0, 1, 0, 0, 1, 0}, 2)
	if !reflect.DeepEqual(raw, saved) || len(fills) != 2 {
		t.Fatal("input mutated or gap count incorrect", fills)
	}
	near(t, *pts[2].Mean, 4, 1e-12)
	near(t, *pts[3].Mean, 6, 1e-12)
	near(t, *pts[2].SEM, .4, 1e-12)
	near(t, *pts[3].SEM, .6, 1e-12)
	if pts[0].Mean != nil || pts[5].Mean != nil || pts[2].N != 0 || pts[2].ImputedBins != 1 {
		t.Fatal("extrapolation or invented observations")
	}
	for _, tc := range []struct {
		sources []uint64
		limit   int
	}{{[]uint64{0, 1, 0, 0, 2, 0}, 2}, {nil, 1}, {nil, 0}} {
		_, fs := fillShortPlotGaps(raw, tc.sources, tc.limit)
		if len(fs) != 0 {
			t.Fatal("long, disabled or cross-source gap was filled", tc)
		}
	}
	raw[4].SEM = nil
	p, _ := fillShortPlotGaps(raw, nil, 2)
	if p[2].SEM != nil {
		t.Fatal("SEM invented from only one bracket")
	}
}

func TestInterpolatedRollingOneThroughTwelve(t *testing.T) {
	raw := make([]Point, 60)
	sources := make([]uint64, 60)
	for i := range raw {
		raw[i] = Point{X: float64(i) + .5, Mean: ptr(2*float64(i) + 1), N: 1}
		sources[i] = 1
	}
	raw[16].Mean = nil
	raw[17].Mean = nil
	p, fills := fillShortPlotGaps(raw, sources, 3)
	if len(fills) != 2 {
		t.Fatal(fills)
	}
	for m := 1; m <= 12; m++ {
		for _, mode := range []string{"center", "trailing"} {
			out := rolling(p, m, mode)
			if len(out) != 61-m {
				t.Fatal(m, len(out))
			}
			for i, q := range out {
				// For the straight line y=2x, a uniform moving average equals its center value.
				wantX := float64(i) + float64(m)/2
				near(t, *q.Mean, 2*wantX, 1e-12)
				if mode == "trailing" {
					near(t, q.X, float64(i+m)-.5, 1e-12)
				} else {
					near(t, q.X, wantX, 1e-12)
				}
				count := 0
				for j := i; j < i+m; j++ {
					if j == 16 || j == 17 {
						count++
					}
				}
				if q.ImputedBins != count || q.SEM != nil {
					t.Fatal("window provenance/SEM", i, m, q)
				}
			}
		}
	}
}

func curveSegments(p []Point) (valid, segments int) {
	in := false
	for _, q := range p {
		if q.Mean == nil {
			in = false
			continue
		}
		valid++
		if !in {
			segments++
			in = true
		}
	}
	return
}

func TestShortGapsStopExpandingAndLongGapsRemain(t *testing.T) {
	d := dailyFixture(t, 96)
	c := individualConfig()
	c.End = 96
	c.Rolling = 6
	c.FilterRERRange = true
	ref := d.Records[0].Time
	for i := range d.Records {
		r := &d.Records[i]
		h := int(r.Time.Sub(ref).Hours())
		if r.Subject == "R01:1" && (h == 9 || h == 17 || h >= 40 && h < 46 || h < 2 || h >= 93) {
			delete(r.Values, "rer")
		}
		if r.Subject == "R01:1" && h == 27 {
			r.Values["rer"] = 1.6
		}
	}
	old := c
	old.MissingMode = "preserve"
	a, e := analyse(d, old)
	if e != nil {
		t.Fatal(e)
	}
	b, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a.Means, b.Means) || !reflect.DeepEqual(a.Stats, b.Stats) || !reflect.DeepEqual(a.Readings, b.Readings) || !reflect.DeepEqual(a.Excluded, b.Excluded) {
		t.Fatal("display interpolation changed statistical data or QC")
	}
	for _, ind := range b.Individuals {
		if ind.ID != "R01:1" {
			continue
		}
		if ind.Raw[9].Mean != nil || ind.Raw[27].Mean != nil {
			t.Fatal("raw bins changed")
		}
		valid, segments := curveSegments(ind.Points)
		if segments != 2 {
			t.Fatal("short holes remain fragmented or long hole bridged", valid, segments)
		}
		for i, p := range ind.Points {
			if (i < 2 || i >= 88 || i <= 45 && i+6 > 40) && p.Mean != nil {
				t.Fatal("boundary/long-gap window extrapolated", i)
			}
		}
	}
	if b.Summary["InterpolatedPlotBins"] != 3 {
		t.Fatal(b.Summary)
	}
	bundle, e := makeBundle(d, b)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if e != nil {
		t.Fatal(e)
	}
	found := map[string]bool{}
	for _, f := range z.File {
		if f.Name != "plot_imputations.csv" && f.Name != "individual_plot_data.csv" {
			continue
		}
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		r.Close()
		table, e := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if e != nil {
			t.Fatal(e)
		}
		if f.Name == "plot_imputations.csv" {
			if len(table) < 4 || !strings.Contains(string(data), "R01:1") {
				t.Fatal("missing per-bin audit")
			}
		} else if !strings.Contains(string(data), "contains_interpolation") || !strings.Contains(string(data), "true") {
			t.Fatal("missing window flags")
		}
		found[f.Name] = true
	}
	if len(found) != 2 {
		t.Fatal(found)
	}
}

func TestPlotGapTreatmentCannotChangeBoxesOrEnergyBalance(t *testing.T) {
	d := dailyFixture(t, 48)
	r := dailyRequest()
	r.Config.End = 48
	r.Metrics = []string{"rer"}
	a, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	r.Config.MissingMode = "preserve"
	r.Config.MaxGapBins = 0
	b, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a.Graphs, b.Graphs) {
		t.Fatal("box summary changed")
	}
	q := qcRequestFixture()
	q.Config.MissingMode = "linear"
	q.Config.MaxGapBins = 120
	qa, e := makeQCReport(qcFixture(), q)
	if e != nil {
		t.Fatal(e)
	}
	q.Config.MissingMode = "preserve"
	q.Config.MaxGapBins = 0
	qb, e := makeQCReport(qcFixture(), q)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(qa.Subjects, qb.Subjects) {
		t.Fatal("energy integration changed")
	}
}
func TestGroupMeanGapInterpolationAndSEMAreDisplayOnly(t *testing.T) {
	d := dailyFixture(t, 96)
	ref := d.Records[0].Time
	for i := range d.Records {
		r := &d.Records[i]
		h := int(r.Time.Sub(ref).Hours())
		if h == 18 || h >= 40 && h < 46 {
			delete(r.Values, "rer")
		}
	}
	c := defaultConfig()
	c.BinMinutes = 60
	c.End = 96
	c.Rolling = 12
	old := c
	old.MissingMode = "preserve"
	a, e := analyse(d, old)
	if e != nil {
		t.Fatal(e)
	}
	b, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(a.Means, b.Means) || !reflect.DeepEqual(a.Stats, b.Stats) || b.Summary["InterpolatedPlotBins"] != 2 {
		t.Fatal("group statistics or imputation count", b.Summary)
	}
	for _, s := range b.Series {
		_, n := curveSegments(s.Points)
		if n != 2 || s.Raw[18].Mean != nil || s.Points[8].SEM == nil || s.Points[8].ImputedBins != 1 {
			t.Fatal("group short gap/long gap/SEM incorrect", n)
		}
	}
}
