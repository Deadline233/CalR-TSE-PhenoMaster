package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"testing"
)

type boxStyleText struct {
	x, y, size float64
	value      string
}

func readBoxStyleSVG(t *testing.T, svg string) ([][]xy, []boxStyleText) {
	t.Helper()
	var paths [][]xy
	var texts []boxStyleText
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		token, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		s, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		a := map[string]string{}
		for _, v := range s.Attr {
			a[v.Name.Local] = v.Value
		}
		if s.Name.Local == "text" {
			var v string
			if e := d.DecodeElement(&v, &s); e != nil {
				t.Fatal(e)
			}
			x, _ := strconv.ParseFloat(a["x"], 64)
			y, _ := strconv.ParseFloat(a["y"], 64)
			z, _ := strconv.ParseFloat(a["font-size"], 64)
			texts = append(texts, boxStyleText{x, y, z, v})
		}
		if s.Name.Local == "path" && a["stroke"] == "#334155" {
			fields := strings.Fields(strings.NewReplacer("M", " ", "L", " ").Replace(a["d"]))
			var points []xy
			for i := 0; i+1 < len(fields); i += 2 {
				x, ex := strconv.ParseFloat(fields[i], 64)
				y, ey := strconv.ParseFloat(fields[i+1], 64)
				if ex != nil || ey != nil {
					t.Fatal("invalid SVG path", a["d"])
				}
				points = append(points, xy{x, y})
			}
			paths = append(paths, points)
		}
	}
	return paths, texts
}

func checkBoxStyleGeometry(t *testing.T, g BoxGraph, r BoxRequest) {
	t.Helper()
	paths, texts := readBoxStyleSVG(t, g.SVG)
	bottom, top := r.Config.Height-105, 108.
	if g.Window != nil {
		top = 124
	}
	xTicks, yTicks, comparisons := 0, 0, 0
	for _, p := range paths {
		if len(p) < 2 {
			continue
		}
		if len(p) == 2 && p[0].X == 92 && p[0].Y == p[1].Y && math.Abs(p[1].X-92) == 5 {
			yTicks++
			if (p[1].X > p[0].X) != (r.YTickDirection == "in") {
				t.Fatal("incorrect independent Y tick direction", p)
			}
		}
		if len(p) == 2 && p[0].Y == bottom && p[0].X == p[1].X && math.Abs(p[1].Y-bottom) == 5 {
			xTicks++
			if (p[1].Y < p[0].Y) != (r.XTickDirection == "in") {
				t.Fatal("incorrect independent X tick direction", p)
			}
		}
		if p[0].Y == top-9 || (len(p) == 4 && p[0].Y == top-4 && p[1].Y == top-9) {
			comparisons++
			if r.ComparisonLineStyle == "line" {
				if len(p) != 2 || p[0].Y != p[1].Y || p[0].X >= p[1].X {
					t.Fatal("plain comparison contains vertical ends", p)
				}
			} else if len(p) != 4 || p[0].X != p[1].X || p[2].X != p[3].X || p[1].Y != p[2].Y {
				t.Fatal("bracket does not connect both groups", p)
			}
		}
	}
	if xTicks != 2*len(g.Phases) || yTicks == 0 || comparisons != len(g.Phases) {
		t.Fatal("missing axis ticks or comparisons", xTicks, yTicks, comparisons)
	}
	var legend []boxStyleText
	for _, v := range texts {
		if v.y < 80 && (v.value == r.Config.GroupNames[0] || v.value == r.Config.GroupNames[1]) {
			legend = append(legend, v)
			if v.x < 92+(r.Config.Width-122)*.5 || v.x+textWidthUnits(v.value)*v.size > r.Config.Width-29 {
				t.Fatal("legend not contained in upper-right header", v)
			}
		}
	}
	if len(legend) != 2 || legend[0].x != legend[1].x || legend[0].y >= legend[1].y || legend[0].value != r.Config.GroupNames[0] {
		t.Fatal("legend is not a vertically aligned A/B pair", legend)
	}
}

func TestBoxPlotStyleDefaultsAndValidation(t *testing.T) {
	r := BoxRequest{}
	if e := normalizeBoxStatistics(&r); e != nil || r.XTickDirection != "out" || r.YTickDirection != "out" || r.ComparisonLineStyle != "line" || r.MeanMarker != "diamond" {
		t.Fatal("legacy request must receive new defaults", r, e)
	}
	for _, field := range []string{"XTickDirection", "YTickDirection", "ComparisonLineStyle", "MeanMarker"} {
		t.Run(field, func(t *testing.T) {
			r := defaultBoxRequest()
			switch field {
			case "XTickDirection":
				r.XTickDirection = "sideways"
			case "YTickDirection":
				r.YTickDirection = "sideways"
			case "ComparisonLineStyle":
				r.ComparisonLineStyle = "unknown"
			case "MeanMarker":
				r.MeanMarker = "unknown"
			}
			if normalizeBoxStatistics(&r) == nil {
				t.Fatal("invalid style accepted", field)
			}
		})
	}
}

func TestBoxPlotStyleCombinationsPreserveAnalysis(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.GroupNames = [2]string{"Control name", "Treatment name"}
	for _, daily := range []bool{false, true} {
		var baseline map[string][]byte
		for _, x := range []string{"out", "in"} {
			for _, y := range []string{"out", "in"} {
				for _, line := range []string{"line", "bracket"} {
					for _, mode := range []string{"stars", "pvalue"} {
						t.Run(fmt.Sprintf("daily=%t/%s/%s/%s/%s", daily, x, y, line, mode), func(t *testing.T) {
							r := defaultBoxRequest()
							r.Config, r.Daily, r.FirstDay, r.LastDay = c, daily, 1, 1
							r.XTickDirection, r.YTickDirection, r.ComparisonLineStyle, r.SignificanceMode = x, y, line, mode
							report, e := makeBoxReport(d, r)
							if e != nil {
								t.Fatal(e)
							}
							for _, g := range report.Graphs {
								checkBoxStyleGeometry(t, g, report.Request)
							}
							files, e := boxDataFiles(report, "")
							if e != nil {
								t.Fatal(e)
							}
							if baseline == nil {
								baseline = files
							}
							for _, name := range []string{"box_subject_means.csv", "box_statistics.csv", "box_summaries.csv", "box_readings.csv"} {
								if !bytes.Equal(files[name], baseline[name]) {
									t.Fatal("style changed analysis", name)
								}
							}
							var saved struct{ Request BoxRequest }
							if e := json.Unmarshal(files["settings.json"], &saved); e != nil || saved.Request.XTickDirection != x || saved.Request.YTickDirection != y || saved.Request.ComparisonLineStyle != line {
								t.Fatal("export lost plot styles", e)
							}
						})
					}
				}
			}
		}
	}
}

func TestBoxPlotLegendLongNamesAndNarrowCanvas(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.Width, c.Height, c.FontSize = 500, 280, 40
	c.GroupNames = [2]string{strings.Repeat("长", 90), strings.Repeat("W", 100)}
	r := defaultBoxRequest()
	r.Config, r.Daily, r.FirstDay, r.LastDay = c, true, 1, 1
	report, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	checkBoxStyleGeometry(t, report.Graphs[0], report.Request)
	r.ShowStats = false
	report, e = makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	paths, _ := readBoxStyleSVG(t, report.Graphs[0].SVG)
	for _, p := range paths {
		if len(p) > 1 && (p[0].Y == 115 || p[0].Y == 120) {
			t.Fatal("hidden comparison line retained", p)
		}
	}
}

func TestBoxPeriodSpacingAndCompactCanvas(t *testing.T) {
	d, config := sharedFilterFixture(t)
	r := defaultBoxRequest()
	r.Config = config
	r.PeriodGap = ptr(0)
	compact, err := makeBoxReport(d, r)
	if err != nil {
		t.Fatal(err)
	}
	r.PeriodGap = ptr(90)
	spaced, err := makeBoxReport(d, r)
	if err != nil {
		t.Fatal(err)
	}
	centers := func(g BoxGraph) []float64 {
		_, texts := readBoxStyleSVG(t, g.SVG)
		var x []float64
		for _, text := range texts {
			if text.y == config.Height-58 {
				x = append(x, text.x)
			}
		}
		return x
	}
	a, b := centers(compact.Graphs[0]), centers(spaced.Graphs[0])
	if len(a) != 3 || len(b) != 3 || b[1]-b[0] <= a[1]-a[0] || b[2]-b[1] <= a[2]-a[1] {
		t.Fatalf("spacing did not increase between adjacent periods: %v -> %v", a, b)
	}
	r.Period = "Light"
	single, err := makeBoxReport(d, r)
	if err != nil {
		t.Fatal(err)
	}
	g := single.Graphs[0]
	canvas := boxCanvas(g, config)
	if len(g.Phases) != 1 || canvas.Width >= config.Width || canvas.Height != config.Height ||
		!strings.Contains(g.SVG, fmt.Sprintf("viewBox=\"0 0 %g %g\"", canvas.Width, canvas.Height)) {
		t.Fatalf("single period did not use the compact canvas: %+v", canvas)
	}
	pdf, err := boxPDF(g, single.Request)
	if err != nil || !bytes.Contains(pdf, []byte(fmt.Sprintf("/MediaBox [0 0 %.2f %.2f]", canvas.Width*.75, canvas.Height*.75))) {
		t.Fatalf("box PDF must use the same effective canvas: %v", err)
	}
	for _, gap := range []float64{-1, 101, math.Inf(1)} {
		r.PeriodGap = &gap
		if err := normalizeBoxPlotStyle(&r); err == nil {
			t.Fatalf("invalid period gap accepted: %g", gap)
		}
	}
}
