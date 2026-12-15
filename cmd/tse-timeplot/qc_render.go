package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/go-pdf/fpdf"
	"html"
	"math"
	"strconv"
)

func qcScatterBounds(report *QCReport) (float64, float64, float64, float64) {
	xlo, xhi, ylo, yhi := 0., 0., 0., 0.
	for _, s := range report.Subjects {
		if qcScatterEligible(s) {
			xlo = math.Min(xlo, *s.DeltaMass)
			xhi = math.Max(xhi, *s.DeltaMass)
			ylo = math.Min(ylo, *s.EnergyBalance)
			yhi = math.Max(yhi, *s.EnergyBalance)
		}
	}
	pad := func(a, b float64) (float64, float64) {
		d := (b - a) * .16
		if d == 0 {
			d = 1
		}
		return a - d, b + d
	}
	xlo, xhi = pad(xlo, xhi)
	ylo, yhi = pad(ylo, yhi)
	return xlo, xhi, ylo, yhi
}
func drawQCScatter(p painter, report *QCReport) {
	c := report.Request.Config
	p = scaledLinePainter{p, c.LineWidth / 2.2}
	l := makeQCScatterLayout(report)
	w, h, fs := l.Width, l.Height, c.FontSize
	left, right, top, bottom := l.Left, l.Right, l.Top, l.Bottom
	xlo, xhi, ylo, yhi := l.XMin, l.XMax, l.YMin, l.YMax
	xmap := func(v float64) float64 { return left + (v-xlo)/(xhi-xlo)*(right-left) }
	ymap := func(v float64) float64 { return bottom - (v-ylo)/(yhi-ylo)*(bottom-top) }
	p.Rect(0, 0, w, h, "#FFFFFF", 1)
	title := "Quality Control: energy balance vs mass change"
	if c.PlotTitle != "" {
		title = c.PlotTitle
	}
	p.Text(left, 28, title, math.Min(fs*1.08, (w-left-20)/math.Max(1, textWidthUnits(title))), "#172B4D", "start", 0)
	lx := left
	for g := 0; g < 2; g++ {
		count := 0
		for _, s := range report.Subjects {
			if qcScatterEligible(s) && s.Group == g {
				count++
			}
		}
		p.Dot(lx, 49, 4, c.Colors[g], 1)
		label := fmt.Sprintf("%s (n=%d)", qcGroupName(report, g), count)
		column := (w - left - 24) / 2
		p.Text(lx+12, 54, label, math.Min(math.Min(12, fs*.8), (column-24)/math.Max(1, textWidthUnits(label))), "#334155", "start", 0)
		lx += column
	}
	line := "Observed matched-interval totals; no extrapolation over missing data"
	if report.DataSource != nil {
		if report.DataSource.Mode == "raw" {
			line = "Source: RAW data (manual opt-in); observed matched-interval totals"
		} else {
			id := report.DataSource.SnapshotID
			if len(id) > 8 {
				id = id[:8]
			}
			line = "Source: Time plots snapshot " + id + "; observed matched-interval totals"
		}
	}
	p.Text(left, 75, line, math.Min(11, (right-left)/40), "#64748B", "start", 0)
	endpoint := fmt.Sprintf("endpoint n=%d (%s)", report.Request.EndpointN, report.Request.EndpointMode)
	if report.Request.UseManualMass {
		endpoint = "manual mass-change input"
	}
	p.Text(left, 92, fmt.Sprintf("Minimum paired coverage: %g%% | %s", report.Request.MinCoveragePercent, endpoint), math.Min(11, (right-left)/40), "#64748B", "start", 0)
	p.Clip(left, top, right-left, bottom-top)
	p.Rect(xmap(0), top, right-xmap(0), ymap(0)-top, "#16A34A", .035)
	p.Rect(left, ymap(0), xmap(0)-left, bottom-ymap(0), "#16A34A", .035)
	sx, sy := l.XStep, l.YStep
	if c.ShowGrid {
		for x := math.Ceil(xlo/sx) * sx; x <= xhi+sx*1e-8; x += sx {
			p.Line([]xy{{xmap(x), top}, {xmap(x), bottom}}, "#E2E8F0", .6, 1)
		}
		for y := math.Ceil(ylo/sy) * sy; y <= yhi+sy*1e-8; y += sy {
			p.Line([]xy{{left, ymap(y)}, {right, ymap(y)}}, "#E2E8F0", .6, 1)
		}
	}
	p.Line([]xy{{xmap(0), top}, {xmap(0), bottom}}, "#94A3B8", 1, 1)
	p.Line([]xy{{left, ymap(0)}, {right, ymap(0)}}, "#94A3B8", 1, 1)
	if report.Request.ShowReferences {
		for i, k := range []float64{4, 9} {
			color := []string{"#9CA3AF", "#C4A48C"}[i]
			p.Line([]xy{{xmap(xlo), ymap(k * xlo)}, {xmap(xhi), ymap(k * xhi)}}, color, 1, .8)
		}
	}
	if report.Request.ShowFit && report.Fit.Slope != nil && report.Fit.Intercept != nil {
		m, b := *report.Fit.Slope, *report.Fit.Intercept
		p.Line([]xy{{xmap(xlo), ymap(m*xlo + b)}, {xmap(xhi), ymap(m*xhi + b)}}, "#475569", 1.5, .8)
	}
	for _, s := range report.Subjects {
		if qcScatterEligible(s) {
			x, y := xmap(*s.DeltaMass), ymap(*s.EnergyBalance)
			p.Dot(x, y, 4.5, c.Colors[s.Group], 1)
			if s.CoveragePercent < 100-1e-7 {
				p.Dot(x, y, 2.2, "#FFFFFF", 1)
			}
		}
	}
	p.Unclip()
	drawQCScatterLabels(p, l)
	p.Line([]xy{{left, top}, {left, bottom}, {right, bottom}}, "#334155", 1.2, 1)
	for x := math.Ceil(xlo/sx) * sx; x <= xhi+sx*1e-8; x += sx {
		p.Line([]xy{{xmap(x), bottom}, {xmap(x), bottom + 4}}, "#334155", 1, 1)
		p.Text(xmap(x), bottom+22, qcAxisLabel(x, sx), fs*.8, "#334155", "middle", 0)
	}
	for y := math.Ceil(ylo/sy) * sy; y <= yhi+sy*1e-8; y += sy {
		p.Line([]xy{{left - 4, ymap(y)}, {left, ymap(y)}}, "#334155", 1, 1)
		p.Text(left-10, ymap(y)+fs*.3, qcAxisLabel(y, sy), fs*.8, "#334155", "end", 0)
	}
	xl, yl := "Change in body mass (g)", "Observed energy balance (kcal)"
	if c.PlotXLabel != "" {
		xl = c.PlotXLabel
	}
	if c.PlotYLabel != "" {
		yl = c.PlotYLabel
	}
	p.Text((left+right)/2, h-30, xl, fs, "#172B4D", "middle", 0)
	p.Text(22, (top+bottom)/2, yl, math.Min(16, fs), "#172B4D", "middle", -90)
	foot := "Filled: complete coverage; open: partial coverage. References 4/9 kcal/g are not exclusion rules."
	if !report.Request.ShowReferences {
		foot = "Filled: complete coverage; open: partial coverage. No animals are automatically excluded by this plot."
	}
	p.Text(left, h-9, foot, math.Min(9, (right-left)/(textWidthUnits(foot))), "#64748B", "start", 0)
	if len(l.Labels) == 0 && report.Summary["Plotted"] == 0 {
		p.Text((left+right)/2, (top+bottom)/2, "No animals with sufficient paired data; see QC table", math.Min(14, (right-left)/32), "#64748B", "middle", 0)
	}
}
func qcScatterSVG(report *QCReport) string {
	p := &svgPainter{clipID: "qcScatterClip"}
	l := makeQCScatterLayout(report)
	fmt.Fprintf(p, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%g\" height=\"%g\" viewBox=\"0 0 %g %g\" font-family=\"%s\">\n", l.Width, l.Height, l.Width, l.Height, svgFontFamily(report.Request.Config.FontFamily))
	fmt.Fprintf(p, "<title>Quality Control - energy balance vs mass change</title><desc>TSE TimePlot %s; diagnostic only, no automatic exclusion.</desc>\n", Version)
	meta, _ := json.Marshal(report.Request)
	fmt.Fprintf(p, "<metadata>%s</metadata>\n", html.EscapeString(string(meta)))
	drawQCScatter(p, report)
	p.WriteString("</svg>\n")
	return p.String()
}
func qcGraphPDF(report *QCReport, g QCGraph) ([]byte, error) {
	if g.Chart != nil {
		return renderPDF(g.Chart)
	}
	l := makeQCScatterLayout(report)
	p := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: l.Width * .75, Ht: l.Height * .75}})
	p.SetMargins(0, 0, 0)
	p.SetAutoPageBreak(false, 0)
	p.SetCompression(true)
	pen := newPDFPainter(p, report.Request.Config.FontFamily)
	p.SetTitle("Quality Control - energy balance vs mass change", true)
	p.SetAuthor("TSE TimePlot "+Version, true)
	p.AddPage()
	drawQCScatter(pen, report)
	var b bytes.Buffer
	e := p.Output(&b)
	return b.Bytes(), e
}
func qcNumber(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'g', 12, 64)
}
