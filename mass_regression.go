package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
)

//go:embed assets/model_selection.svg
var modelSelectionSVG []byte

func regressionName(g BoxGraph, phase BoxPhase) string {
	key := g.Metric
	if g.Window != nil {
		key += fmt.Sprintf("_day%02d", g.Window.Day)
	}
	return key + "_" + strings.ToLower(phase.Period) + "_mass_regression"
}

func regressionTitle(g BoxGraph, phase BoxPhase, r BoxRequest) string {
	start, end := r.Config.Start, r.Config.End
	title := g.Label
	if r.Config.PlotTitle != "" {
		title = r.Config.PlotTitle + " · " + title
	}
	if g.Window != nil {
		start, end = g.Window.Start, g.Window.End
		title += fmt.Sprintf(" · Day %d", g.Window.Day)
		if !g.Window.Complete {
			title += " (partial)"
		}
	}
	return fmt.Sprintf("%s · %s [%g–%g h]", title, phase.Period, start, end)
}

func modelPText(p *float64) string {
	if p == nil {
		return "P = NA"
	}
	if *p < .0001 {
		return "P < 0.0001"
	}
	digits := 4
	// Distinguish values immediately to either side of the decision boundary.
	if *p != .05 && math.Abs(*p-.05) < .00005 {
		digits = -1
	}
	return "P = " + strconv.FormatFloat(*p, 'g', digits, 64)
}

type regressionRange struct {
	low, high float64
	set       bool
}

func (r *regressionRange) include(v float64) {
	if !finite(v) {
		return
	}
	if !r.set {
		r.low, r.high, r.set = v, v, true
		return
	}
	r.low, r.high = math.Min(r.low, v), math.Max(r.high, v)
}

func (r regressionRange) bounds() (float64, float64) {
	if !r.set {
		return 0, 1
	}
	margin := (r.high - r.low) * .09
	if r.high-r.low <= math.Max(1, math.Max(math.Abs(r.high), math.Abs(r.low)))*1e-12 {
		margin = math.Max(.05, math.Abs(r.low)*.05)
	}
	return r.low - margin, r.high + margin
}

func (l MassLine) at(mass, reference float64) float64 {
	return l.AtReference + l.Slope*(mass-reference)
}

func regressionMarker(p painter, group int, color string, x, y, radius float64) {
	// Both groups have a contrasting outline, even with light group colours.
	if group == 0 {
		p.Dot(x, y, radius, "#334155", 1)
		p.Dot(x, y, radius*.78, color, 1)
	} else {
		p.Rect(x-radius, y-radius, 2*radius, 2*radius, "#334155", 1)
		r := radius * .76
		p.Rect(x-r, y-r, 2*r, 2*r, color, 1)
	}
}

func drawMassRegression(p painter, g BoxGraph, phase BoxPhase, r BoxRequest) {
	c, d := r.Config, phase.Diagnostics
	w, h := c.Width, c.Height
	p = uniformBoxLinePainter{p, c.LineWidth}
	ink, muted := "#203548", "#526576"
	p.Rect(0, 0, w, h, "#FFFFFF", 1)
	title := regressionTitle(g, phase, r)
	p.Text(18, 27, title, math.Min(math.Min(23, c.FontSize*1.13), (w-36)/math.Max(1, textWidthUnits(title))), ink, "start", 0)

	var xr, yr regressionRange
	var seen [2]regressionRange
	var pairs []BoxSubject
	for _, s := range phase.Subjects {
		if s.Mass <= 0 || !finite(s.Mass) || !finite(s.Value) {
			continue
		}
		pairs = append(pairs, s)
		xr.include(s.Mass)
		yr.include(s.Value)
		seen[s.Group].include(s.Mass)
	}
	for _, lines := range []*[2]MassLine{d.InitialLines, d.FinalLines} {
		if lines == nil || d.ReferenceMass == nil {
			continue
		}
		for i, line := range lines {
			if seen[i].set {
				yr.include(line.at(seen[i].low, *d.ReferenceMass))
				yr.include(line.at(seen[i].high, *d.ReferenceMass))
			}
		}
	}
	xmin, xmax := xr.bounds()
	ymin, ymax := yr.bounds()
	ymin, ymax = plotYBounds(ymin, ymax, c)
	fitOK := d.FinalLines != nil && phase.Stats.P != nil
	panels := 1
	if fitOK && !d.InteractionRetained {
		panels = 2
	}
	method := "Model not estimable"
	if fitOK {
		method = "ANCOVA"
		if d.InteractionRetained {
			method = "Interaction GLM"
		}
	}
	left, right, top, bottom := 77., w-24, 108., h-82
	font := math.Min(15, math.Max(9, c.FontSize*.78))
	label := "Group × mass   " + modelPText(phase.Stats.InteractionP)
	if d.InteractionF != nil && d.InteractionDF != nil {
		label += fmt.Sprintf("   F(1, %g) = %.4g", *d.InteractionDF, *d.InteractionF)
	}
	legendWidth := math.Min((w-36)*.40, math.Max(85, math.Max(textWidthUnits(c.GroupNames[0]), textWidthUnits(c.GroupNames[1]))*font+25))
	headerWidth := w - 52 - legendWidth
	p.Text(18, 51, label, math.Min(font, headerWidth/math.Max(1, textWidthUnits(label))), ink, "start", 0)
	groupP := method + "   Group " + modelPText(phase.Stats.P)
	p.Text(18, 72, groupP, math.Min(font, headerWidth/math.Max(1, textWidthUnits(groupP))), ink, "start", 0)
	for i, name := range c.GroupNames {
		y := 48. + float64(i)*20
		x := w - 18 - legendWidth
		regressionMarker(p, i, c.Colors[i], x+5, y-3.5, 4.3)
		p.Text(x+18, y, name, math.Min(font, (legendWidth-18)/math.Max(1, textWidthUnits(name))), ink, "start", 0)
	}
	yStep := niceStep((ymax - ymin) / math.Max(2, math.Min(6, (bottom-top)/(font*1.9))))
	tickFont := math.Min(font, 13)
	for _, v := range axisTicks(ymin, ymax, yStep) {
		left = math.Max(left, 34+textWidthUnits(qcAxisLabel(v, yStep))*tickFont+11)
	}
	gap := 30.
	pw := (right - left - gap*float64(panels-1)) / float64(panels)
	yMap := func(y float64) float64 { return bottom - (y-ymin)/(ymax-ymin)*(bottom-top) }
	for panel := 0; panel < panels; panel++ {
		l := left + float64(panel)*(pw+gap)
		rightEdge := l + pw
		xMap := func(x float64) float64 { return l + (x-xmin)/(xmax-xmin)*pw }
		lines := d.InitialLines
		heading := "Initial fit · separate slopes"
		if panels == 1 {
			if fitOK {
				heading = "Selected GLM · separate slopes"
			} else {
				heading = "Observed animals"
			}
		}
		if panel == 1 {
			lines, heading = d.FinalLines, "Selected ANCOVA · common slope"
		}
		p.Text(l+pw/2, top-8, heading, math.Min(font, pw/math.Max(1, textWidthUnits(heading))), ink, "middle", 0)
		xStep := niceStep((xmax - xmin) / math.Max(2, math.Min(6, pw/58)))
		for _, v := range axisTicks(xmin, xmax, xStep) {
			x := xMap(v)
			if c.ShowGrid {
				p.Line([]xy{{x, top}, {x, bottom}}, "#E4E9EE", .7, 1)
			}
			end := bottom + 4
			if r.XTickDirection == "in" {
				end = bottom - 4
			}
			p.Line([]xy{{x, bottom}, {x, end}}, ink, 1, 1)
			p.Text(x, bottom+17, qcAxisLabel(v, xStep), tickFont, muted, "middle", 0)
		}
		for _, v := range axisTicks(ymin, ymax, yStep) {
			y := yMap(v)
			if c.ShowGrid {
				p.Line([]xy{{l, y}, {rightEdge, y}}, "#E4E9EE", .7, 1)
			}
			end := l - 4
			if r.YTickDirection == "in" {
				end = l + 4
			}
			p.Line([]xy{{l, y}, {end, y}}, ink, 1, 1)
			if panel == 0 {
				p.Text(l-9, y+tickFont*.33, qcAxisLabel(v, yStep), tickFont, muted, "end", 0)
			}
		}
		p.Line([]xy{{l, top}, {l, bottom}, {rightEdge, bottom}}, ink, 1.1, 1)
		p.Clip(l, top, pw, bottom-top)
		if lines != nil && d.ReferenceMass != nil {
			for i, line := range lines {
				if !seen[i].set {
					continue
				}
				a, b := seen[i].low, seen[i].high
				p.Line([]xy{{xMap(a), yMap(line.at(a, *d.ReferenceMass))}, {xMap(b), yMap(line.at(b, *d.ReferenceMass))}}, c.Colors[i], 2.2, 1)
			}
		}
		for _, s := range pairs {
			regressionMarker(p, s.Group, c.Colors[s.Group], xMap(s.Mass), yMap(s.Value), math.Min(5, math.Max(3, c.FontSize*.25)))
		}
		p.Unclip()
	}
	yl := g.Label + " (" + g.Unit + ")"
	if c.PlotYLabel != "" {
		yl = c.PlotYLabel
	}
	p.Text(17, (top+bottom)/2, yl, math.Min(font+1, (bottom-top+35)/math.Max(1, textWidthUnits(yl))), ink, "middle", -90)
	p.Text((left+right)/2, bottom+37, "Total body mass (g)", font+1, ink, "middle", 0)
	info := "Each point represents one animal."
	if fitOK {
		massEffect := "Mass (common slope)"
		if d.InteractionRetained {
			massEffect = "Mass (slope in group A)"
		}
		info = fmt.Sprintf("Group contrast at %.5g g   |   %s   %s", *d.ReferenceMass, massEffect, modelPText(d.MassP))
	} else {
		info = fmt.Sprintf("Valid mass–outcome pairs: %d / %d. Model estimates unavailable.", len(pairs), len(phase.Subjects))
	}
	note := "Raw model P values. Lines span the observed mass range of each group."
	if d.Extrapolated {
		note = "The group contrast at the reference mass involves extrapolation beyond the observed overlap."
	}
	if d.FitIssue != "" {
		note = d.FitIssue
	}
	for i, line := range []string{info, note} {
		p.Text(18, h-26+float64(i)*16, line, math.Min(math.Min(font, 12), (w-36)/math.Max(1, textWidthUnits(line))), muted, "start", 0)
	}
}

func regressionSVG(g BoxGraph, phase BoxPhase, r BoxRequest) string {
	p := &svgPainter{clipID: regressionName(g, phase)}
	c := r.Config
	fmt.Fprintf(p, "<svg xmlns=\"http://www.w3.org/2000/svg\" role=\"img\" width=\"%g\" height=\"%g\" viewBox=\"0 0 %g %g\" font-family=\"%s\">", c.Width, c.Height, c.Width, c.Height, svgFontFamily(c.FontFamily))
	fmt.Fprintf(p, "<title>%s</title>", html.EscapeString(regressionTitle(g, phase, r)))
	meta, _ := json.Marshal(struct {
		Version, Metric, Period, Method string
		GroupNames                      [2]string
		GroupP, InteractionP            *float64
		Diagnostics                     BoxDiagnostics
	}{Version, g.Metric, phase.Period, phase.Stats.Method, c.GroupNames, phase.Stats.P, phase.Stats.InteractionP, phase.Diagnostics})
	fmt.Fprintf(p, "<metadata>%s</metadata>", html.EscapeString(string(meta)))
	drawMassRegression(p, g, phase, r)
	p.WriteString("</svg>")
	return p.String()
}

func regressionPDF(g BoxGraph, phase BoxPhase, r BoxRequest) ([]byte, error) {
	return boxVectorPDF(r.Config, regressionTitle(g, phase, r), func(p painter) { drawMassRegression(p, g, phase, r) })
}

func serveRegression(w http.ResponseWriter, report *BoxReport, key, period string, pdf bool) {
	graphs, err := selectedBoxGraphs(report, key)
	if err != nil || len(graphs) != 1 {
		fail(w, fmt.Errorf("请选择要导出的指标、测试窗口和回归图"))
		return
	}
	g := graphs[0]
	for _, phase := range g.Phases {
		if phase.Period != period || g.RegressionSVG[phase.Period] == "" {
			continue
		}
		name := regressionName(g, phase)
		if pdf {
			data, err := regressionPDF(g, phase, report.Request)
			if err != nil {
				fail(w, err)
				return
			}
			attachment(w, name+".pdf", "application/pdf")
			_, _ = w.Write(data)
		} else {
			attachment(w, name+".svg", "image/svg+xml")
			_, _ = io.WriteString(w, g.RegressionSVG[phase.Period])
		}
		return
	}
	fail(w, fmt.Errorf("该指标和时段没有总质量回归图"))
}
