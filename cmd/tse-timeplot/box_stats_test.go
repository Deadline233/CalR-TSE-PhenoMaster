package main

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
)

type referenceTest struct{ Statistic, P, DF, Low, High *float64 }
type boxReference struct {
	Shapiro []struct {
		Name   string
		Values []float64
		W, P   float64
	}
	Pairs []struct {
		Name                                  string
		A, B                                  []float64
		Student, Welch, Variance, Mannwhitney referenceTest
	}
	Adjustment struct{ Raw, BH, BY []float64 }
}

func loadBoxReference(t *testing.T) boxReference {
	t.Helper()
	data, e := os.ReadFile("testdata/box_statistics_reference.json")
	if e != nil {
		t.Fatal(e)
	}
	var r boxReference
	if e = json.Unmarshal(data, &r); e != nil {
		t.Fatal(e)
	}
	return r
}
func pairMeans(a, b []float64) []SubjectMean {
	var rows []SubjectMean
	for g, values := range [2][]float64{a, b} {
		for _, v := range values {
			rows = append(rows, SubjectMean{Group: g, Overall: ptr(v), Light: ptr(v), Dark: ptr(v), Mass: 20 + float64(len(rows))})
		}
	}
	return rows
}
func TestShapiroWilkIndependentSciPyReference(t *testing.T) {
	for _, x := range loadBoxReference(t).Shapiro {
		t.Run(x.Name, func(t *testing.T) {
			r := shapiroWilk(x.Values)
			if r.Statistic == nil || r.P == nil {
				t.Fatal(r)
			}
			near(t, *r.Statistic, x.W, 2e-7)
			near(t, *r.P, x.P, 3e-6)
		})
	}
	for _, x := range [][]float64{{}, {1, 2}, {2, 2, 2}, make([]float64, 5001)} {
		if shapiroWilk(x).P != nil {
			t.Fatal("unassessable normality reported as passed")
		}
	}
}
func TestIndependentTestsAgainstSciPyAndExactEnumeration(t *testing.T) {
	for _, x := range loadBoxReference(t).Pairs {
		t.Run(x.Name, func(t *testing.T) {
			lev := brownForsythe(x.A, x.B)
			if x.Variance.P != nil {
				near(t, *lev.P, *x.Variance.P, 2e-12)
			}
			if x.Variance.Statistic != nil {
				near(t, *lev.Statistic, *x.Variance.Statistic, 1e-10)
			}
			for _, tc := range []struct {
				method string
				ref    referenceTest
			}{{"student", x.Student}, {"welch", x.Welch}, {"mannwhitney", x.Mannwhitney}} {
				result, d := compareBoxMeans(pairMeans(x.A, x.B), "Overall", false, tc.method)
				if result.P == nil || d.Statistic == nil {
					t.Fatal(tc.method, result, d)
				}
				near(t, *result.P, *tc.ref.P, 2e-11)
				near(t, *d.Statistic, *tc.ref.Statistic, 1e-10)
				if tc.method != "mannwhitney" {
					near(t, *d.DegreesFreedom, *tc.ref.DF, 1e-10)
					near(t, *result.Low, *tc.ref.Low, 2e-10)
					near(t, *result.High, *tc.ref.High, 2e-10)
				} else if result.Low != nil || result.High != nil {
					t.Fatal("rank test invented a mean-difference CI")
				}
			}
		})
	}
}
func TestAutomaticTestBranchesAndPrespecifiedChoice(t *testing.T) {
	refs := loadBoxReference(t)
	for _, x := range refs.Pairs {
		expected := ""
		switch x.Name {
		case "normal_equal":
			expected = "Student"
		case "normal_unequal":
			expected = "Welch"
		case "nonnormal_ties", "small":
			expected = "Mann"
		default:
			continue
		}
		s, d := compareBoxMeans(pairMeans(x.A, x.B), "Overall", false, "auto")
		if !strings.HasPrefix(s.Method, expected) || d.SelectionReason == "" {
			t.Fatal(x.Name, s, d)
		}
		fixed, _ := compareBoxMeans(pairMeans(x.A, x.B), "Overall", false, "welch")
		if !strings.HasPrefix(fixed.Method, "Welch") {
			t.Fatal("manual plan changed after diagnostics")
		}
	}
	s, _ := compareBoxMeans(pairMeans([]float64{1}, []float64{2, 3}), "Overall", false, "auto")
	if s.P != nil {
		t.Fatal("one animal treated as a valid group test")
	}
	for _, method := range []string{"student", "welch"} {
		s, _ := compareBoxMeans(pairMeans([]float64{1, 1, 1}, []float64{2, 2, 2}), "Overall", false, method)
		if s.P != nil || s.Low != nil {
			t.Fatal("zero error creates P=0")
		}
	}
	s, _ = compareBoxMeans(pairMeans([]float64{1, 1, 1}, []float64{2, 2, 2}), "Overall", false, "auto")
	if s.P == nil || !strings.HasPrefix(s.Method, "Mann") {
		t.Fatal("constant sample cannot be diagnosed normal")
	}
}
func TestBoxCorrectionsIndependentReferenceAndFamilyScopes(t *testing.T) {
	ref := loadBoxReference(t)
	for _, method := range []string{"BH", "BY", "holm", "none"} {
		report := &BoxReport{Request: BoxRequest{PAdjust: method, FamilyScope: "all_selected"}}
		for i, p := range ref.Adjustment.Raw {
			g := BoxGraph{Metric: "rer", Phases: []BoxPhase{{Stats: StatResult{P: ptr(p)}}}}
			if i == 3 {
				g.Phases[0].Stats.P = nil
			}
			report.Graphs = append(report.Graphs, g)
		}
		adjustBoxP(report)
		for i, g := range report.Graphs {
			p := g.Phases[0]
			if p.Correction.Planned != 6 || p.Correction.Valid != 5 {
				t.Fatal(p.Correction)
			}
			if i == 3 {
				if p.AdjustedP != nil {
					t.Fatal("missing P filled")
				}
				continue
			}
			if method == "BH" {
				near(t, *p.AdjustedP, ref.Adjustment.BH[i], 1e-14)
			}
			if method == "BY" {
				near(t, *p.AdjustedP, ref.Adjustment.BY[i], 1e-14)
			}
			if *p.AdjustedP+1e-15 < *p.Stats.P || *p.AdjustedP > 1 {
				t.Fatal(p)
			}
			if method == "none" {
				near(t, *p.AdjustedP, *p.Stats.P, 0)
			}
		}
	}
	for _, daily := range []bool{false, true} {
		report := &BoxReport{Request: BoxRequest{Daily: daily, PAdjust: "BH", FamilyScope: "per_metric"}, Graphs: []BoxGraph{{Metric: "rer", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.01)}}, {Stats: StatResult{P: ptr(.04)}}}}, {Metric: "vo2", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.03)}}}}}}
		adjustBoxP(report)
		near(t, *report.Graphs[0].Phases[0].AdjustedP, .02, 1e-15)
		if report.Graphs[1].Phases[0].Correction.Planned != 1 {
			t.Fatal("cross-metric family unexpectedly combined")
		}
		report.Request.FamilyScope = "all_selected"
		adjustBoxP(report)
		near(t, *report.Graphs[0].Phases[0].AdjustedP, .03, 1e-15)
		if report.Graphs[1].Phases[0].Correction.Planned != 3 {
			t.Fatal("global family omitted endpoints")
		}
	}
	// Holm protects family-wise error; no invalid CI adjustment is performed.
	report := &BoxReport{Request: BoxRequest{PAdjust: "holm"}, Graphs: []BoxGraph{{Metric: "rer", Phases: []BoxPhase{{Stats: StatResult{P: ptr(.01), Low: ptr(-2)}}, {Stats: StatResult{P: ptr(.04)}}, {Stats: StatResult{P: ptr(.03)}}}}}}
	adjustBoxP(report)
	for i, want := range []float64{.03, .06, .06} {
		near(t, *report.Graphs[0].Phases[i].AdjustedP, want, 1e-15)
	}
	if math.Abs(*report.Graphs[0].Phases[0].Stats.Low+2) > 0 {
		t.Fatal("CI changed")
	}
}
func TestCalRModeIsPreservedAndUsesResidualDiagnostics(t *testing.T) {
	d := dailyFixture(t, 48)
	r := defaultBoxRequest()
	r.Config.End = 48
	r.Metrics = []string{"vo2"}
	r.TestMethod = "calr"
	report, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range report.Graphs[0].Phases {
		if !strings.Contains(p.Stats.Method, "ANCOVA") && !strings.Contains(p.Stats.Method, "GLM") {
			t.Fatal(p.Stats.Method)
		}
		if p.Diagnostics.Scope != "ANCOVA / GLM residuals" || p.Diagnostics.Normality[0].N != 4 {
			t.Fatal(p.Diagnostics)
		}
	}
	r.TestMethod = "student"
	if _, e := makeBoxReport(d, r); e == nil {
		t.Fatal("legacy unadjusted report remains exposed")
	}
}
