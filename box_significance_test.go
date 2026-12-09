package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"
)

func TestBoxSignificanceThresholdsAndRounding(t *testing.T) {
	for _, c := range []struct {
		p            float64
		stars, value string
	}{
		{1, "ns", "P = 1.0000"}, {.05, "ns", "P = 0.0500"}, {.049999, "*", "P = 0.0500"}, {.01, "*", "P = 0.0100"}, {.009999, "**", "P = 0.0100"}, {.001, "**", "P = 0.0010"}, {.000999, "***", "P = 0.0010"}, {.00001, "***", "P = 0.0000"}, {0, "***", "P = 0.0000"},
	} {
		t.Run(fmt.Sprint(c.p), func(t *testing.T) {
			phase := BoxPhase{Stats: StatResult{P: ptr(c.p)}}
			r := defaultBoxRequest()
			if got := boxSignificanceLabel(phase, r); got != c.stars {
				t.Fatal(got, c.stars)
			}
			r.SignificanceMode = "pvalue"
			if got := boxSignificanceLabel(phase, r); got != c.value {
				t.Fatal(got, c.value)
			}
		})
	}
	phase := BoxPhase{Stats: StatResult{P: ptr(.0001)}, AdjustedP: ptr(.2)}
	r := defaultBoxRequest()
	r.PAdjust = "BH"
	if boxSignificanceLabel(phase, r) != "ns" {
		t.Fatal("adjusted comparison classified using raw P")
	}
	r.SignificanceMode = "pvalue"
	if boxSignificanceLabel(phase, r) != "P = 0.2000" {
		t.Fatal("wrong adjusted P")
	}
	phase.AdjustedP = nil
	if boxSignificanceLabel(phase, r) != "P = NA" {
		t.Fatal("missing adjusted P silently replaced by raw P")
	}
	r.PAdjust = "none"
	phase.Stats.P = ptr(math.NaN())
	if boxSignificanceLabel(phase, r) != "P = NA" {
		t.Fatal("invalid P became significant")
	}
}

func TestBoxSignificanceModesNamesAndInwardTicks(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.GroupNames = [2]string{"Control name", "Treatment name"}
	r := defaultBoxRequest()
	r.Config = c
	r.XTickDirection, r.YTickDirection, r.ComparisonLineStyle = "in", "in", "bracket"
	r.Metrics = []string{"rer"}
	r.Period = "All"
	var firstStats []byte
	for _, mode := range []string{"stars", "pvalue"} {
		r.SignificanceMode = mode
		report, e := makeBoxReport(d, r)
		if e != nil {
			t.Fatal(e)
		}
		g := report.Graphs[0]
		data, _ := json.Marshal(g.Phases)
		if firstStats == nil {
			firstStats = data
		} else if string(data) != string(firstStats) {
			t.Fatal("annotation changed statistics")
		}
		texts := map[string]int{}
		paths := []string{}
		dec := xml.NewDecoder(strings.NewReader(g.SVG))
		for {
			token, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			start, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			if start.Name.Local == "text" {
				var v string
				if e = dec.DecodeElement(&v, &start); e != nil {
					t.Fatal(e)
				}
				texts[v]++
			}
			if start.Name.Local == "path" {
				for _, a := range start.Attr {
					if a.Name.Local == "d" {
						paths = append(paths, a.Value)
					}
				}
			}
		}
		for _, name := range c.GroupNames {
			if texts[name] != len(g.Phases)+1 {
				t.Fatal("group names missing from axis or legend", texts)
			}
		}
		for text := range texts {
			if strings.Contains(text, "n=") || text == "A" || text == "B" {
				t.Fatal("sample count or A/B remains on axis", text)
			}
		}
		xTicks, yTicks, brackets := 0, 0, 0
		bottom := c.Height - 105
		for _, path := range paths {
			var x1, y1, x2, y2 float64
			if n, _ := fmt.Sscanf(path, "M%f %f L%f %f", &x1, &y1, &x2, &y2); n != 4 {
				continue
			}
			if x1 == 92 && x2 == 97 && y1 == y2 {
				yTicks++
			}
			if y1 == bottom && y2 == bottom-5 && x1 == x2 {
				xTicks++
			}
			if y1 == 104 && y2 == 99 && x1 == x2 && strings.Count(path, " L") == 3 {
				brackets++
			}
			if x1 == 87 && x2 == 92 && y1 == y2 {
				t.Fatal("outward Y tick retained")
			}
		}
		if yTicks == 0 || xTicks != 2*len(g.Phases) || brackets != len(g.Phases) {
			t.Fatal("inward ticks or brackets missing", yTicks, xTicks, brackets)
		}
		for _, p := range g.Phases {
			if texts[boxSignificanceLabel(p, r)] == 0 {
				t.Fatal("comparison label missing")
			}
		}
	}
	r.ShowStats = false
	report, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(report.Graphs[0].SVG, ">P = ") {
		t.Fatal("hidden annotation still displayed")
	}
	r.SignificanceMode = "invalid"
	if _, e = makeBoxReport(d, r); e == nil {
		t.Fatal("invalid mode accepted")
	}
}
