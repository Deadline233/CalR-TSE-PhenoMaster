package main

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

func TestCalRModelsAgainstIndependentPartialFReferences(t *testing.T) {
	data, e := os.ReadFile("testdata/calr_models_reference.json")
	if e != nil {
		t.Fatal(e)
	}
	var reference struct {
		Cases []struct {
			Name                     string
			Values, Masses           []float64
			Groups                   []int
			Dependent, Retained      bool
			Group, Mass, Interaction *struct{ F, P float64 }
			DF                       int
			InteractionResidualDF    *float64 `json:"interaction_df"`
			ReferenceMassG           *float64 `json:"reference_mass"`
			Difference, Low, High    float64
			Adjusted                 []float64 `json:"adjusted_means"`
		}
	}
	if e = json.Unmarshal(data, &reference); e != nil {
		t.Fatal(e)
	}
	for _, c := range reference.Cases {
		t.Run(c.Name, func(t *testing.T) {
			var rows []SubjectMean
			for i, y := range c.Values {
				rows = append(rows, SubjectMean{Group: c.Groups[i], Mass: c.Masses[i], Overall: ptr(y)})
			}
			r, d := compareCalRBoxMeans(rows, "Overall", c.Dependent)
			if r.P == nil || d.GroupF == nil {
				t.Fatal(r, d)
			}
			near(t, *r.P, c.Group.P, 2e-10)
			near(t, *d.GroupF, c.Group.F, math.Max(1e-8, c.Group.F*2e-10))
			near(t, *r.Difference, c.Difference, 2e-10)
			near(t, *r.Low, c.Low, 2e-10)
			near(t, *r.High, c.High, 2e-10)
			if r.DF != c.DF || d.InteractionRetained != c.Retained || d.ResidualNormality.N != len(rows) {
				t.Fatal(r, d)
			}
			for i, want := range c.Adjusted {
				near(t, *d.AdjustedMeans[i], want, 2e-10)
			}
			if c.Dependent {
				near(t, *d.ReferenceMass, *c.ReferenceMassG, 1e-12)
				near(t, *d.MassP, c.Mass.P, 2e-10)
				near(t, *d.MassF, c.Mass.F, c.Mass.F*2e-9)
				near(t, *r.InteractionP, c.Interaction.P, 2e-10)
				near(t, *d.InteractionF, c.Interaction.F, math.Max(1e-8, c.Interaction.F*2e-9))
				near(t, *d.InteractionDF, *c.InteractionResidualDF, 0)
			} else if r.InteractionP != nil || d.MassP != nil || !strings.HasPrefix(r.Method, "ANOVA") {
				t.Fatal(r, d)
			}
		})
	}
}

func TestCalRDefaultsAndNoLegacyModelFallback(t *testing.T) {
	r := defaultBoxRequest()
	if r.TestMethod != "calr" || r.PAdjust != "none" {
		t.Fatal(r)
	}
	empty := BoxRequest{}
	if e := normalizeBoxStatistics(&empty); e != nil || empty.TestMethod != "calr" || empty.PAdjust != "none" {
		t.Fatal(empty, e)
	}
	for _, legacy := range []string{"auto", "student", "welch", "mannwhitney"} {
		r.TestMethod = legacy
		if normalizeBoxStatistics(&r) == nil {
			t.Fatal("legacy unadjusted path still exposed", legacy)
		}
	}
	for _, scenario := range []string{"missing", "constant", "confounded", "too_small", "perfect_fit"} {
		t.Run(scenario, func(t *testing.T) {
			m := []float64{20, 22, 24, 26, 21, 23, 25, 27}
			y := []float64{10, 11, 14, 13, 12, 16, 15, 18}
			var rows []SubjectMean
			for i := range m {
				mass := m[i]
				switch scenario {
				case "missing":
					if i == 0 {
						mass = 0
					}
				case "constant":
					mass = 20
				case "confounded":
					mass = 20 + float64(i/4)*5
				case "perfect_fit":
					y[i] = 1 + 2*mass + float64(i/4)
				}
				rows = append(rows, SubjectMean{Group: i / 4, Mass: mass, Overall: ptr(y[i])})
			}
			if scenario == "too_small" {
				rows = append(rows[:2], rows[4:6]...)
			}
			s, d := compareCalRBoxMeans(rows, "Overall", true)
			if s.P != nil || s.Low != nil || d.GroupF != nil || !strings.Contains(s.Note, "no fallback") {
				t.Fatal(s, d)
			}
		})
	}
}

func TestCalRAllMetricsSummaryDailyAndCSVModelMetadata(t *testing.T) {
	for _, daily := range []bool{false, true} {
		r := defaultBoxRequest()
		r.Config.End = 48
		r.Daily = daily
		r.Period = "Phases"
		r.Metrics = []string{"rer", "vo2", "vco2", "ee", "feed", "drink"}
		report, e := makeBoxReport(dailyFixture(t, 48), r)
		if e != nil {
			t.Fatal(e)
		}
		for _, g := range report.Graphs {
			for _, p := range g.Phases {
				if g.Metric == "rer" {
					if !strings.HasPrefix(p.Stats.Method, "ANOVA") {
						t.Fatal(g.Metric, p.Stats)
					}
				} else if p.Diagnostics.Covariate == "" {
					t.Fatal("mass adjustment omitted", g.Metric)
				}
				if p.Correction.Method != "none" {
					t.Fatal("BH enabled by default", p)
				}
				if p.Stats.P != nil {
					near(t, *p.AdjustedP, *p.Stats.P, 0)
				}
				if strings.Contains(g.SVG, "BH P") {
					t.Fatal("BH label left in default graph")
				}
			}
		}
		data, e := boxDataCSV(report, "", "statistics")
		if e != nil {
			t.Fatal(e)
		}
		for _, row := range readBoxTable(t, data) {
			if row["p_raw"] != row["p_adjusted"] || row["p_adjustment"] != "none" || row["model_formula"] == "" {
				t.Fatal(row)
			}
			if row["metric"] != "rer" && row["mass_covariate"] == "" {
				t.Fatal("CSV missing mass model", row)
			}
			if row["p_raw"] != "" && (row["group_F"] == "" || row["group_numerator_df"] != "1" || row["statistic_name"] == "") {
				t.Fatal(row)
			}
		}
	}
}
