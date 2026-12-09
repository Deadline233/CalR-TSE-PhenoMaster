package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

func exportBody(t *testing.T, b []byte) []map[string]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	for i, row := range rows {
		if len(row) > 1 && row[0] == "Date" && row[1] == "Time" {
			var out []map[string]string
			for _, v := range rows[i+2:] {
				if len(v) == 0 {
					continue
				}
				m := map[string]string{}
				for j, k := range row {
					m[k] = value(v, j)
				}
				out = append(out, m)
			}
			return out
		}
	}
	t.Fatal("no measurement header")
	return nil
}

func TestProcessingExportFormatMatrix(t *testing.T) {
	for _, mode := range []string{"combine", "crop"} {
		for _, order := range []string{"DMY", "MDY", "YMD"} {
			for _, feed := range []string{"interval", "cumulative"} {
				for _, drink := range []string{"interval", "cumulative"} {
					t.Run(strings.Join([]string{mode, order, feed, drink}, "/"), func(t *testing.T) {
						source := cropLongFixture(t)
						c := defaultCropTools()
						c.Mode = mode
						c.RunWindows = []RunWindowChoice{laterCropChoice()}
						c.ExportDateOrder, c.ExportFeedMode, c.ExportDrinkMode = order, feed, drink
						d, p, e := prepareRuns(source, c)
						if e != nil {
							t.Fatal(e)
						}
						input := c.IntakeMode
						if mode == "crop" {
							d = cropOriginalDates(d, p)
							input = "interval"
						}
						before, _ := json.Marshal(d)
						gold, e := preparedCSVExport(d, input, defaultCSVExportFormat())
						if e != nil {
							t.Fatal(e)
						}
						b, e := preparedCSVExport(d, input, processingExportFormat(*d.Plan))
						if e != nil {
							t.Fatal(e)
						}
						after, _ := json.Marshal(d)
						if !bytes.Equal(before, after) {
							t.Fatal("export mutated prepared data")
						}
						goldRows, rows := exportBody(t, gold), exportBody(t, b)
						if len(rows) != len(goldRows) {
							t.Fatal("export changed row count")
						}
						sums := map[string]map[string]float64{}
						for i, row := range rows {
							date, e := time.Parse(exportDateLayout(order), row["Date"])
							if e != nil {
								t.Fatal(e)
							}
							want, _ := time.Parse("02/01/2006", goldRows[i]["Date"])
							if !date.Equal(want) || row["Time"] != goldRows[i]["Time"] || row["VO2(3)"] != goldRows[i]["VO2(3)"] {
								t.Fatal("date or measurement changed")
							}
							key := row["Animal No."] + "@" + row["Source.Run"]
							if sums[key] == nil {
								sums[key] = map[string]float64{}
							}
							for _, channel := range []string{"Feed", "Drink"} {
								selected := feed
								if channel == "Drink" {
									selected = drink
								}
								raw := goldRows[i][channel]
								if selected == "interval" {
									if row[channel] != raw {
										t.Fatal("interval value changed")
									}
									continue
								}
								if raw == "" {
									if row[channel] != "" || row["Export."+channel+".Interval"] != "" {
										t.Fatal("missing interval became a value")
									}
									continue
								}
								v := number(raw)
								sums[key][channel] += v
								near(t, number(row[channel]), sums[key][channel], 1e-10)
								near(t, number(row["Export."+channel+".Interval"]), v, 1e-10)
							}
						}
						goldDS, round := &Dataset{}, &Dataset{}
						if e = addFile(goldDS, "gold.csv", gold, "AUTO"); e != nil {
							t.Fatal(e)
						}
						if e = addFile(round, "selected.csv", b, "AUTO"); e != nil {
							t.Fatal(e)
						}
						if round.Runs[0].DateOrder != order || round.Runs[0].FeedInputMode != feed || round.Runs[0].DrinkInputMode != drink {
							t.Fatal("export declarations not recognized", round.Runs[0])
						}
						g, got := intervalSourceDataset(goldDS, "per-run"), intervalSourceDataset(round, "per-run")
						if len(g.Records) != len(got.Records) {
							t.Fatal("reimport changed records")
						}
						for i, r := range got.Records {
							for _, k := range []string{"feed", "drink"} {
								v, ok := r.Values[k]
								expected, exists := g.Records[i].Values[k]
								if ok != exists || ok && math.Abs(v-expected) > 1e-10 {
									t.Fatalf("%s interval changed at %d: %v != %v", k, i, v, expected)
								}
							}
						}
					})
				}
			}
		}
	}
}

func TestCumulativeExportRetainsFirstMissingAndNegativeIntervals(t *testing.T) {
	start := mustTime("2026-11-01 08:00:00")
	d := &Dataset{Subjects: []Subject{{ID: "R01:1", Animal: "1", Cage: "1", Run: "R01", Mass: 25}}, Runs: []Run{{ID: "R01", Start: stamp(start), End: stamp(start.Add(3 * time.Hour)), Interval: 60}}, Metrics: []Metric{metricFor("rer"), metricFor("feed"), metricFor("drink")}}
	for i, v := range []float64{.25, math.NaN(), .5, -.1} {
		values := map[string]float64{"rer": .8, "drink": .2}
		if finite(v) {
			values["feed"] = v
		}
		d.Records = append(d.Records, Record{Subject: "R01:1", Run: "R01", Time: start.Add(time.Duration(i) * time.Hour), Values: values})
	}
	b, e := preparedCSVExport(d, "interval", CSVExportFormat{DateOrder: "YMD", FeedMode: "cumulative", DrinkMode: "interval"})
	if e != nil {
		t.Fatal(e)
	}
	rows := exportBody(t, b)
	for i, want := range []string{"0.25", "", "0.75", "0.65"} {
		if want == "" {
			if rows[i]["Feed"] != "" {
				t.Fatal(rows[i])
			}
		} else {
			near(t, number(rows[i]["Feed"]), number(want), 1e-12)
		}
	}
	round := &Dataset{}
	if e = addFile(round, "round.csv", b, "AUTO"); e != nil {
		t.Fatal(e)
	}
	got := intervalSourceDataset(round, "per-run")
	for i, want := range []float64{.25, math.NaN(), .5, -.1} {
		v, ok := got.Records[i].Values["feed"]
		if !finite(want) {
			if ok {
				t.Fatal("missing restored")
			}
		} else if !ok || math.Abs(v-want) > 1e-12 {
			t.Fatal("interval changed", i, v, want)
		}
	}
	if _, _, _, _, e = parseFile("wrong.csv", b, "R01", "DMY"); e == nil {
		t.Fatal("wrong explicit date order accepted")
	}
}

func TestInvalidProcessingExportSettingsRejected(t *testing.T) {
	for _, field := range []string{"date", "feed", "drink"} {
		t.Run(field, func(t *testing.T) {
			c := defaultCropTools()
			c.RunWindows = []RunWindowChoice{laterCropChoice()}
			switch field {
			case "date":
				c.ExportDateOrder = "invalid"
			case "feed":
				c.ExportFeedMode = "invalid"
			case "drink":
				c.ExportDrinkMode = "invalid"
			}
			if _, _, e := prepareRuns(cropLongFixture(t), c); e == nil {
				t.Fatal("invalid export setting accepted")
			}
		})
	}
}

func TestCumulativeExportQCMatchesIntervalAfterMissingFeed(t *testing.T) {
	d := intervalSourceDataset(qcFixture(), "per-run")
	delete(d.Records[1].Values, "feed")
	var reports []*QCReport
	for _, mode := range []string{"interval", "cumulative"} {
		b, e := preparedCSVExport(d, "interval", CSVExportFormat{DateOrder: "YMD", FeedMode: mode, DrinkMode: "interval"})
		if e != nil {
			t.Fatal(e)
		}
		round := &Dataset{}
		if e = addFile(round, "round.csv", b, "AUTO"); e != nil {
			t.Fatal(e)
		}
		r := qcRequestFixture()
		r.Config.IntakeMode = "per-run"
		q, e := makeQCReport(round, r)
		if e != nil {
			t.Fatal(e)
		}
		reports = append(reports, q)
	}
	for i, got := range reports[1].Subjects {
		want := reports[0].Subjects[i]
		if got.ValidIntervals != want.ValidIntervals || got.Intervals != want.Intervals {
			t.Fatal("export type changed QC intervals", got, want)
		}
		near(t, *got.EnergyIntake, *want.EnergyIntake, 1e-10)
		near(t, *got.EnergyExpenditure, *want.EnergyExpenditure, 1e-10)
		near(t, got.CoveragePercent, want.CoveragePercent, 1e-10)
	}
	near(t, *reports[1].Subjects[0].MatchedFoodG, 5, 1e-10)
}

func TestBoxLegendUsesOnlyGroupNames(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.GroupNames = [2]string{"Control name", "Treatment name"}
	for _, daily := range []bool{false, true} {
		t.Run(fmt.Sprint(daily), func(t *testing.T) {
			r := defaultBoxRequest()
			r.Config = c
			r.Daily = daily
			r.FirstDay = 1
			r.LastDay = 1
			r.Period = "Overall"
			a, e := makeBoxReport(d, r)
			if e != nil {
				t.Fatal(e)
			}
			for _, g := range a.Graphs {
				if strings.Contains(g.SVG, "A = ") || strings.Contains(g.SVG, "B = ") {
					t.Fatal("legend prefix retained")
				}
				for _, name := range c.GroupNames {
					if !strings.Contains(g.SVG, ">"+name+"</text>") {
						t.Fatal("name missing from legend", name)
					}
				}
			}
		})
	}
}
