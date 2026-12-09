package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/go-pdf/fpdf"
	"hash/fnv"
	"html"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed assets/chart.ttf
var chartFont []byte

type xy struct{ X, Y float64 }
type painter interface {
	DashedVertical(x, top, bottom float64)
	Rect(x, y, w, h float64, color string, alpha float64)
	Line(p []xy, color string, width, alpha float64)
	Polygon(p []xy, color string, alpha float64)
	Text(x, y float64, text string, size float64, color, anchor string, angle float64)
	Dot(x, y, r float64, color string, alpha float64)
	Clip(x, y, w, h float64)
	Unclip()
}
type svgPainter struct {
	bytes.Buffer
	clipID     string
	clipNumber int
}

func (s *svgPainter) Rect(x, y, w, h float64, c string, a float64) {
	fmt.Fprintf(s, "<rect x=\"%.3f\" y=\"%.3f\" width=\"%.3f\" height=\"%.3f\" fill=\"%s\" fill-opacity=\"%.3f\"/>\n", x, y, w, h, c, a)
}
func (s *svgPainter) Line(p []xy, c string, w, a float64) {
	if len(p) == 0 {
		return
	}
	fmt.Fprintf(s, "<path d=\"M%.3f %.3f", p[0].X, p[0].Y)
	for _, v := range p[1:] {
		fmt.Fprintf(s, " L%.3f %.3f", v.X, v.Y)
	}
	fmt.Fprintf(s, "\" fill=\"none\" stroke=\"%s\" stroke-width=\"%.3f\" opacity=\"%.3f\" stroke-linejoin=\"round\" stroke-linecap=\"round\"/>\n", c, w, a)
}
func (s *svgPainter) DashedVertical(x, top, bottom float64) {
	fmt.Fprintf(s, "<path d=\"M%.3f %.3f V%.3f\" fill=\"none\" stroke=\"#64748B\" stroke-width=\"0.800\" stroke-dasharray=\"4 4\"/>\n", x, top, bottom)
}
func (s *svgPainter) Polygon(p []xy, c string, a float64) {
	if len(p) < 3 {
		return
	}
	fmt.Fprintf(s, "<path d=\"M%.3f %.3f", p[0].X, p[0].Y)
	for _, v := range p[1:] {
		fmt.Fprintf(s, " L%.3f %.3f", v.X, v.Y)
	}
	fmt.Fprintf(s, " Z\" fill=\"%s\" fill-opacity=\"%.3f\" stroke=\"none\"/>\n", c, a)
}
func (s *svgPainter) Text(x, y float64, t string, z float64, c, anchor string, angle float64) {
	transform := ""
	if angle != 0 {
		transform = fmt.Sprintf(" transform=\"rotate(%.1f %.3f %.3f)\"", angle, x, y)
	}
	fmt.Fprintf(s, "<text x=\"%.3f\" y=\"%.3f\" font-size=\"%.2f\" fill=\"%s\" text-anchor=\"%s\"%s>%s</text>\n", x, y, z, c, anchor, transform, html.EscapeString(t))
}
func (s *svgPainter) Dot(x, y, r float64, c string, a float64) {
	fmt.Fprintf(s, "<circle cx=\"%.3f\" cy=\"%.3f\" r=\"%.3f\" fill=\"%s\" opacity=\"%.3f\"/>\n", x, y, r, c, a)
}
func (s *svgPainter) Clip(x, y, w, h float64) {
	id := s.clipID
	if id == "" {
		id = "plotClip"
	}
	s.clipNumber++
	id += "_" + strconv.Itoa(s.clipNumber)
	fmt.Fprintf(s, "<defs><clipPath id=\"%s\"><rect x=\"%.3f\" y=\"%.3f\" width=\"%.3f\" height=\"%.3f\"/></clipPath></defs><g clip-path=\"url(#%s)\">\n", id, x, y, w, h, id)
}
func (s *svgPainter) Unclip() { s.WriteString("</g>\n") }

type pdfPainter struct {
	p    *fpdf.Fpdf
	font *chartFontChoice
}

func rgb(c string) (int, int, int) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(c, "#"), 16, 32)
	return int(v>>16) & 255, int(v>>8) & 255, int(v) & 255
}
func (p pdfPainter) style(c string, a float64) {
	r, g, b := rgb(c)
	p.p.SetDrawColor(r, g, b)
	p.p.SetFillColor(r, g, b)
	p.p.SetTextColor(r, g, b)
	p.p.SetAlpha(a, "Normal")
}
func (p pdfPainter) Rect(x, y, w, h float64, c string, a float64) {
	p.style(c, a)
	p.p.Rect(x*.75, y*.75, w*.75, h*.75, "F")
}
func (p pdfPainter) Line(v []xy, c string, w, a float64) {
	if len(v) < 2 {
		return
	}
	p.style(c, a)
	p.p.SetLineWidth(w * .75)
	p.p.MoveTo(v[0].X*.75, v[0].Y*.75)
	for _, z := range v[1:] {
		p.p.LineTo(z.X*.75, z.Y*.75)
	}
	p.p.DrawPath("D")
}
func (p pdfPainter) DashedVertical(x, top, bottom float64) {
	p.p.SetDashPattern([]float64{3, 3}, 0)
	p.Line([]xy{{x, top}, {x, bottom}}, "#64748B", .8, 1)
	p.p.SetDashPattern(nil, 0)
}
func (p pdfPainter) Polygon(v []xy, c string, a float64) {
	if len(v) < 3 {
		return
	}
	p.style(c, a)
	p.p.MoveTo(v[0].X*.75, v[0].Y*.75)
	for _, z := range v[1:] {
		p.p.LineTo(z.X*.75, z.Y*.75)
	}
	p.p.ClosePath()
	p.p.DrawPath("F")
}
func (p pdfPainter) Text(x, y float64, t string, z float64, c, anchor string, angle float64) {
	p.style(c, 1)
	type run struct {
		family, text string
		width        float64
	}
	var runs []run
	for _, r := range t {
		family := "Chart"
		if p.font != nil && p.font.has != nil && !p.font.has(r) {
			family = "ChartFallback"
		}
		if len(runs) == 0 || runs[len(runs)-1].family != family {
			runs = append(runs, run{family: family})
		}
		runs[len(runs)-1].text += string(r)
	}
	w := 0.
	for i := range runs {
		p.p.SetFont(runs[i].family, "", z*.75)
		runs[i].width = p.p.GetStringWidth(runs[i].text)
		w += runs[i].width
	}
	xx := x * .75
	if anchor == "middle" {
		xx -= w / 2
	}
	if anchor == "end" {
		xx -= w
	}
	if angle != 0 {
		p.p.TransformBegin()
		p.p.TransformRotate(-angle, x*.75, y*.75)
	}
	for _, run := range runs {
		p.p.SetFont(run.family, "", z*.75)
		p.p.Text(xx, y*.75, run.text)
		xx += run.width
	}
	if angle != 0 {
		p.p.TransformEnd()
	}
}
func (p pdfPainter) Dot(x, y, r float64, c string, a float64) {
	p.style(c, a)
	p.p.Circle(x*.75, y*.75, r*.75, "F")
}
func (p pdfPainter) Clip(x, y, w, h float64) { p.p.ClipRect(x*.75, y*.75, w*.75, h*.75, false) }
func (p pdfPainter) Unclip()                 { p.p.ClipEnd() }

// Guard floating-point progress as well as count: nearly constant curves
// can otherwise produce a step smaller than the ULP of a tick value.
func axisTicks(lo, hi, step float64) []float64 {
	if !finite(lo) || !finite(hi) || !finite(step) || step <= 0 || hi < lo {
		return nil
	}
	start := math.Ceil(lo/step) * step
	if !finite(start) {
		return nil
	}
	var ticks []float64
	for i := 0; i < 256; i++ {
		v := start + float64(i)*step
		if !finite(v) || v > hi+step*1e-8 || (len(ticks) > 0 && v <= ticks[len(ticks)-1]) {
			break
		}
		ticks = append(ticks, v)
	}
	return ticks
}

func niceStep(r float64) float64 {
	if r <= 0 {
		return 1
	}
	p := math.Pow(10, math.Floor(math.Log10(r)))
	f := r / p
	if f <= 1 {
		return p
	}
	if f <= 2 {
		return 2 * p
	}
	if f <= 2.5 {
		return 2.5 * p
	}
	if f <= 5 {
		return 5 * p
	}
	return 10 * p
}
func labelNumber(v, step float64) string {
	if math.Abs(v) < step*1e-6 {
		v = 0
	}
	prec := 0
	for prec < 6 && math.Abs(step*math.Pow10(prec)-math.Round(step*math.Pow10(prec))) > 1e-7 {
		prec++
	}
	s := strconv.FormatFloat(v, 'f', prec, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
func darkSpans(ref time.Time, c Config) [][2]float64 {
	list := []float64{c.Start, c.End}
	t0 := ref.Add(time.Duration(c.Start * float64(time.Hour)))
	t1 := ref.Add(time.Duration(c.End * float64(time.Hour)))
	for d := day(t0).Add(-24 * time.Hour); !d.After(day(t1).Add(24 * time.Hour)); d = d.Add(24 * time.Hour) {
		for _, h := range []float64{c.Light, c.Dark} {
			t := d.Add(time.Duration(h * float64(time.Hour)))
			x := t.Sub(ref).Hours()
			if x > c.Start && x < c.End {
				list = append(list, x)
			}
		}
	}
	sort.Float64s(list)
	var out [][2]float64
	for i := 0; i+1 < len(list); i++ {
		m := (list[i] + list[i+1]) / 2
		if !lightAt(ref.Add(time.Duration(m*float64(time.Hour))), c) {
			out = append(out, [2]float64{list[i], list[i+1]})
		}
	}
	return out
}
func drawChart(p painter, a *Analysis) {
	c := a.Config
	w, h := c.Width, c.Height
	fs := c.FontSize
	b := boundsForChart(a)
	left, right, top, bottom := b.Left, b.Right, b.Top, b.Bottom
	pw, ph := right-left, bottom-top
	xmap := func(x float64) float64 { return left + (x-c.Start)/(c.End-c.Start)*pw }
	ymap := func(y float64) float64 { return bottom - (y-a.MinY)/(a.MaxY-a.MinY)*ph }
	p.Rect(0, 0, w, h, "#FFFFFF", 1)
	title := c.Title
	if title == "" {
		title = metricFor(c.Metric).Label
	}
	p.Text(left, 29, title, fs*1.12, "#172B4D", "start", 0)
	legendX := left
	if c.PlotMode == "individual" {
		p.Text(left, 56, fmt.Sprintf("Individual curves (%d animals)", len(a.Individuals)), fs*.84, "#334155", "start", 0)
	} else {
		for _, s := range a.Series {
			p.Line([]xy{{legendX, 51}, {legendX + 25, 51}}, s.Color, c.LineWidth, 1)
			text := fmt.Sprintf("%s (n=%d)", s.Name, s.N)
			p.Text(legendX+33, 56, text, fs*.84, "#334155", "start", 0)
			legendX += 33 + float64(utf8.RuneCountInString(text))*fs*.6 + 26
		}
	}
	ref, _ := time.Parse("2006-01-02 15:04:05", a.Reference)
	p.Clip(left, top, pw, ph)
	if c.ShowDark {
		for _, s := range darkSpans(ref, c) {
			p.Rect(xmap(s[0]), top, xmap(s[1])-xmap(s[0]), ph, "#64748B", .12)
		}
	}
	sy := niceStep((a.MaxY - a.MinY) / 6)
	if c.ShowGrid {
		for _, v := range axisTicks(a.MinY, a.MaxY, sy) {
			p.Line([]xy{{left, ymap(v)}, {right, ymap(v)}}, "#CBD5E1", .7, .6)
		}
	}
	if a.TimePlotAxis {
		drawExperimentDayGuides(p, c, xmap, top, bottom)
	}
	for _, ind := range a.Individuals {
		var seg []xy
		flush := func() {
			if len(seg) > 1 {
				p.Line(seg, ind.Color, c.LineWidth, 1)
			} else if len(seg) == 1 {
				p.Dot(seg[0].X, seg[0].Y, 2.2, ind.Color, 1)
			}
			seg = nil
		}
		for _, q := range ind.Points {
			if q.Mean == nil {
				flush()
			} else {
				seg = append(seg, xy{xmap(q.X), ymap(*q.Mean)})
			}
		}
		flush()
	}
	if c.PlotMode != "individual" {
		for _, s := range a.Series {
			if c.ShowSEM {
				var lower, upper []xy
				flush := func() {
					if len(upper) > 1 {
						poly := append([]xy(nil), upper...)
						for j := len(lower) - 1; j >= 0; j-- {
							poly = append(poly, lower[j])
						}
						p.Polygon(poly, s.Color, .19)
					}
					lower, upper = nil, nil
				}
				for _, q := range s.Points {
					if q.Mean == nil || q.SEM == nil {
						flush()
					} else {
						upper = append(upper, xy{xmap(q.X), ymap(*q.Mean + *q.SEM)})
						lower = append(lower, xy{xmap(q.X), ymap(*q.Mean - *q.SEM)})
					}
				}
				flush()
			}
			var seg []xy
			flush := func() {
				if len(seg) > 1 {
					p.Line(seg, s.Color, c.LineWidth, 1)
				} else if len(seg) == 1 {
					p.Dot(seg[0].X, seg[0].Y, 2.2, s.Color, 1)
				}
				seg = nil
			}
			for _, q := range s.Points {
				if q.Mean == nil {
					flush()
				} else {
					seg = append(seg, xy{xmap(q.X), ymap(*q.Mean)})
				}
			}
			flush()
		}
	}
	p.Unclip()
	if c.usesAnimalCurves() {
		drawCurveEndLabels(p, a, b)
	}
	p.Line([]xy{{left, top}, {left, bottom}, {right, bottom}}, "#334155", 1.2, 1)
	for _, v := range axisTicks(a.MinY, a.MaxY, sy) {
		y := ymap(v)
		p.Line([]xy{{left - 5, y}, {left, y}}, "#334155", 1, 1)
		p.Text(left-11, y+fs*.31, labelNumber(v, sy), fs*.82, "#334155", "end", 0)
	}
	sx := niceStep((c.End - c.Start) / 8)
	if a.TimePlotAxis {
		drawTimePlotAxis(p, c, ref, xmap, bottom)
	} else if c.PhaseTicks {
		ticks := phaseAxisTicks(ref, c)
		sz := fs * .82
		if len(ticks) > 24 {
			sz = math.Max(7, sz*24/float64(len(ticks)))
		}
		// Hour/minute labels are wider than decimal hours. Fit neighbouring
		// labels to their actual spacing without moving photoperiod boundaries.
		for i := 1; i < len(ticks); i++ {
			gap := xmap(ticks[i].Elapsed) - xmap(ticks[i-1].Elapsed) - 8
			units := .55 * float64(len(elapsedLabel(ticks[i-1].Elapsed))+len(elapsedLabel(ticks[i].Elapsed))) / 2
			sz = math.Min(sz, gap/units)
		}
		sz = math.Max(7, sz)
		for _, t := range ticks {
			x := xmap(t.Elapsed)
			p.Line([]xy{{x, bottom}, {x, bottom + 6}}, "#334155", 1, 1)
			p.Text(x, bottom+fs*1.4, elapsedLabel(t.Elapsed), sz, "#334155", "middle", 0)
			label := t.Clock
			color := "#64748B"
			if t.Phase == "Light" {
				label += " L"
				color = "#28785A"
			}
			if t.Phase == "Dark" {
				label += " D"
			}
			p.Text(x, bottom+fs*2.5, label, math.Min(11, sz), color, "middle", 0)
		}
	} else {
		for v := math.Ceil(c.Start/sx) * sx; v <= c.End+sx*1e-8; v += sx {
			x := xmap(v)
			p.Line([]xy{{x, bottom}, {x, bottom + 5}}, "#334155", 1, 1)
			p.Text(x, bottom+fs*1.45, labelNumber(v, sx), fs*.82, "#334155", "middle", 0)
		}
	}
	xLabel := c.XLabel
	if (a.TimePlotAxis || c.PhaseTicks) && (xLabel == "" || xLabel == "Time (h)") {
		xLabel = "Elapsed time"
	} else if xLabel == "" {
		xLabel = "Time (h)"
	}
	yLabel := c.YLabel
	if yLabel == "" {
		m := metricFor(c.Metric)
		yLabel = m.Label
		if m.Unit != "" {
			yLabel += " (" + m.Unit + ")"
		}
	}
	p.Text((left+right)/2, h-29, xLabel, fs, "#172B4D", "middle", 0)
	p.Text(24, (top+bottom)/2, yLabel, fs, "#172B4D", "middle", -90)
	rollLabel := "centered"
	if c.RollMode == "trailing" {
		rollLabel = "trailing"
	}
	filter := "off"
	if c.RemoveOutliers {
		filter = "on"
	}
	rerFilter := "off"
	if c.FilterRERRange {
		rerFilter = "on"
	}
	footer := fmt.Sprintf("Rolling: %d point(s), %s | bin: %g min | 3SD: %s | RER[0.5,1.3]: %s", c.Rolling, rollLabel, c.BinMinutes, filter, rerFilter)
	footer += " | " + plotGapNote(c)
	if c.PlotMode == "individual" {
		footer = "Individual curves | " + footer
	}
	if a.FooterNote != "" {
		footer = a.FooterNote
	}
	footerSize := math.Min(math.Max(8, fs*.55), (right-left)/(0.55*float64(utf8.RuneCountInString(footer))))
	p.Text(right, h-8, footer, footerSize, "#64748B", "end", 0)
}
func renderSVG(a *Analysis) string {
	s := &svgPainter{}
	fmt.Fprintf(s, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%g\" height=\"%g\" viewBox=\"0 0 %g %g\" role=\"img\" font-family=\"%s\">\n", a.Config.Width, a.Config.Height, a.Config.Width, a.Config.Height, svgFontFamily(a.Config.FontFamily))
	desc := "group mean and SEM"
	if a.Config.PlotMode == "individual" {
		desc = "individually smoothed animal curves with endpoint IDs"
	}
	fmt.Fprintf(s, "<title>%s</title><desc>TSE TimePlot %s; vector paths and editable text; %s; no raster images.</desc>\n", html.EscapeString(a.Config.Title), Version, desc)
	meta, _ := json.Marshal(a.Config)
	h := fnv.New64a()
	_, _ = h.Write(meta)
	s.clipID = "timeClip" + strconv.FormatUint(h.Sum64(), 16)
	fmt.Fprintf(s, "<metadata>%s</metadata>\n", html.EscapeString(string(meta)))
	drawChart(s, a)
	s.WriteString("</svg>\n")
	return s.String()
}
func renderPDF(a *Analysis) ([]byte, error) {
	p := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: a.Config.Width * .75, Ht: a.Config.Height * .75}})
	p.SetMargins(0, 0, 0)
	p.SetAutoPageBreak(false, 0)
	p.SetCompression(true)
	pen := newPDFPainter(p, a.Config.FontFamily)
	p.SetTitle(a.Config.Title, true)
	p.SetAuthor("TSE TimePlot "+Version, true)
	p.AddPage()
	drawChart(pen, a)
	var out bytes.Buffer
	e := p.Output(&out)
	return out.Bytes(), e
}
