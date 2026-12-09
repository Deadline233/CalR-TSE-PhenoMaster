package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"
)

func rangeFixture() *Dataset {
	t0 := time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC)
	d := &Dataset{Metrics: append([]Metric(nil), Metrics...), Inputs: map[string][]byte{"fixture.csv": []byte("unchanged original fixture bytes")}}
	d.Runs = []Run{{ID: "R01", File: "fixture.csv", Start: stamp(t0), End: stamp(t0.Add(4 * time.Minute)), Interval: 1}}
	d.Subjects = []Subject{{ID: "R01:1", Animal: "1", Cage: "1", Run: "R01", Group: 0, Mass: 25}, {ID: "R01:2", Animal: "2", Cage: "2", Run: "R01", Group: 1, Mass: 26}}
	rers := []*float64{ptr(.49), ptr(.5), ptr(1.3), ptr(1.300001), nil}
	values := []float64{100, 2, 4, 200, 6}
	for i, v := range values {
		vals := map[string]float64{}
		for _, m := range Metrics {
			vals[m.Key] = v
		}
		delete(vals, "rer")
		if rers[i] != nil {
			vals["rer"] = *rers[i]
		}
		d.Records = append(d.Records, Record{Subject: "R01:1", Run: "R01", File: "fixture.csv", Time: t0.Add(time.Duration(i) * time.Minute), Values: vals})
	}
	vals := map[string]float64{}
	for _, m := range Metrics {
		vals[m.Key] = 8
	}
	vals["rer"] = 1.1
	d.Records = append(d.Records, Record{Subject: "R01:2", Run: "R01", File: "fixture.csv", Time: t0, Values: vals})
	return d
}
func rangeConfig() Config {
	c := defaultConfig()
	c.End = .1
	c.BinMinutes = 1
	c.FilterRERRange = true
	return c
}

func TestRERRangeAllMetricsBoundariesScopeAndRestore(t *testing.T) {
	d := rangeFixture()
	before, _ := json.Marshal(d.Records)
	for _, m := range Metrics {
		t.Run(m.Key, func(t *testing.T) {
			c := rangeConfig()
			c.Metric = m.Key
			a, e := analyse(d, c)
			if e != nil {
				t.Fatal(e)
			}
			if len(a.ExcludedTimepoints) != 2 || a.Summary["RERRangeExcludedRows"] != 2 || a.Summary["RowsAfterRERRange"] != 4 || a.Summary["RERRangeMissingRows"] != 1 {
				t.Fatal(a.Summary)
			}
			if len(a.Excluded) != 2*len(Metrics) {
				t.Fatal("all-metric audit entries", len(a.Excluded))
			}
			want, n := 4., 3
			if m.Key == "rer" {
				want, n = .9, 2
			}
			near(t, *a.Means[0].Overall, want, 1e-12)
			if a.Means[0].N != n {
				t.Fatal(a.Means[0])
			}
			if a.Series[0].Raw[0].Mean != nil || a.Series[0].Raw[3].Mean != nil {
				t.Fatal("excluded animal/time was plotted")
			}
			if a.Series[1].Raw[0].Mean == nil {
				t.Fatal("another animal at the same time was removed")
			}
			c.FilterRERRange = false
			b, e := analyse(d, c)
			if e != nil {
				t.Fatal(e)
			}
			if len(b.ExcludedTimepoints) != 0 || b.Series[0].Raw[0].Mean == nil {
				t.Fatal("turning filter off did not restore observations")
			}
		})
	}
	after, _ := json.Marshal(d.Records)
	if !bytes.Equal(before, after) {
		t.Fatal("filter mutated original input records")
	}
}

func TestRERRangeCumulativeIntakeDoesNotSpill(t *testing.T) {
	d := rangeFixture()
	counter := []float64{10, 12, 15, 18, 20}
	for i := 0; i < 5; i++ {
		d.Records[i].Values["feed"] = counter[i]
		d.Records[i].Values["drink"] = 2 * counter[i]
	}
	c := rangeConfig()
	c.Metric = "feed"
	c.IntakeMode = "cumulative"
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *a.Means[0].Overall, 7./3, 1e-12)
	near(t, *a.Series[0].Raw[4].Mean, 2, 1e-12)
	if a.Series[0].Raw[3].Mean != nil {
		t.Fatal("discarded intake interval remained")
	}
	if len(a.ExcludedTimepoints) != 2 {
		t.Fatal(a.ExcludedTimepoints)
	}
}

func TestRERRangeBeforeThreeSD(t *testing.T) {
	d := rangeFixture()
	base := d.Records[0]
	d.Records = nil
	for i := 0; i < 21; i++ {
		r := base
		r.Time = base.Time.Add(time.Duration(i) * time.Minute)
		v := 1.
		rer := .9
		if i == 0 {
			v = 1e6
			rer = 1.4
		}
		if i == 20 {
			v = 100
		}
		r.Values = map[string]float64{"rer": rer, "activity": v}
		d.Records = append(d.Records, r)
	}
	c := rangeConfig()
	c.End = .5
	c.Metric = "activity"
	c.RemoveOutliers = true
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	near(t, *a.Means[0].Overall, 1, 1e-12)
	if a.Means[0].N != 19 {
		t.Fatal(a.Means[0])
	}
	found := false
	for _, x := range a.Excluded {
		if x.Metric == "activity" && x.Value == 100 && strings.Contains(x.Reason, "3 SD") {
			found = true
		}
	}
	if !found {
		t.Fatal("range-removed value was still included in 3SD threshold estimation")
	}
}

func TestRERRangeEmptyAndNoRER(t *testing.T) {
	d := rangeFixture()
	d.Records = d.Records[:1]
	if _, e := analyse(d, rangeConfig()); e == nil || !strings.Contains(e.Error(), "筛除后") {
		t.Fatal(e)
	}
	d = rangeFixture()
	d.Metrics = []Metric{metricFor("activity")}
	for i := range d.Records {
		delete(d.Records[i].Values, "rer")
	}
	c := rangeConfig()
	c.Metric = "activity"
	if _, e := analyse(d, c); e == nil || !strings.Contains(e.Error(), "没有可用RER") {
		t.Fatal(e)
	}
}

func TestRERRangeBundleAudit(t *testing.T) {
	d := rangeFixture()
	c := rangeConfig()
	c.Metric = "activity"
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	b, e := makeBundle(d, a)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		t.Fatal(e)
	}
	read := func(name string) []byte {
		t.Helper()
		for _, f := range z.File {
			if f.Name == name {
				r, e := f.Open()
				if e != nil {
					t.Fatal(e)
				}
				defer r.Close()
				v, e := io.ReadAll(r)
				if e != nil {
					t.Fatal(e)
				}
				return v
			}
		}
		t.Fatal("missing", name)
		return nil
	}
	csvRows := func(name string) [][]string {
		t.Helper()
		s := strings.TrimPrefix(string(read(name)), "\uFEFF")
		v, e := csv.NewReader(strings.NewReader(s)).ReadAll()
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	points := csvRows("excluded_timepoints.csv")
	if len(points) != 3 {
		t.Fatal(points)
	}
	excluded := csvRows("excluded_data.csv")
	if excluded[0][6] != "lower_threshold" {
		t.Fatal(excluded[0])
	}
	rows := csvRows("selected_metric_readings.csv")
	for _, r := range rows[1:] {
		bad := r[0] == "R01:1" && (r[3] == stamp(d.Records[0].Time) || r[3] == stamp(d.Records[3].Time))
		if (r[8] == "false") != bad {
			t.Fatal("CSV retained flag disagrees with filter", r)
		}
	}
	var settings struct {
		Config         Config
		RERRangeBounds [2]float64
		Summary        map[string]int
	}
	if e = json.Unmarshal(read("settings.json"), &settings); e != nil {
		t.Fatal(e)
	}
	if !settings.Config.FilterRERRange || settings.RERRangeBounds != [2]float64{.5, 1.3} || settings.Summary["RERRangeExcludedRows"] != 2 {
		t.Fatal(settings)
	}
	if !bytes.Equal(read("input/fixture.csv"), d.Inputs["fixture.csv"]) {
		t.Fatal("original bytes changed")
	}
}
