package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

var animalPalette = []string{"#00875A", "#B32C8C", "#7345B5", "#746900", "#008A9A", "#C23B22", "#303B49", "#7D4A26"}

func (c Config) usesAnimalCurves() bool { return c.PlotMode == "individual" || c.ShowIndividual }
func validCurveColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}
func resolveAnimalCurves(ds *Dataset, c *Config) error {
	if c.PlotMode == "" {
		c.PlotMode = "group"
	}
	if !c.usesAnimalCurves() {
		return nil
	}
	groups := map[string]int{}
	for _, s := range ds.Subjects {
		groups[s.ID] = s.Group
	}
	for _, a := range c.Assignments {
		groups[a.ID] = a.Group
	}
	// Older clients only supplied ShowIndividual. Keep those requests bounded.
	if c.AnimalCurves == nil && c.PlotMode == "group" {
		for _, s := range ds.Subjects {
			if groups[s.ID] >= 0 && len(c.AnimalCurves) < 8 {
				c.AnimalCurves = append(c.AnimalCurves, AnimalCurve{s.ID, animalPalette[len(c.AnimalCurves)]})
			}
		}
	}
	if len(c.AnimalCurves) == 0 {
		return fmt.Errorf("请在图下方选择1–8只动物并设置曲线颜色")
	}
	known := map[string]bool{}
	for _, s := range ds.Subjects {
		known[s.ID] = true
	}
	for _, s := range c.AnimalCurves {
		if !known[s.ID] {
			return fmt.Errorf("所选动物%s不在当前数据集中，请重新选择", s.ID)
		}
		if groups[s.ID] < 0 {
			return fmt.Errorf("动物%s已设为不纳入，请先调整分组或取消选择该曲线", s.ID)
		}
	}
	return nil
}
func hasPoints(points []Point) bool {
	for _, p := range points {
		if p.Mean != nil {
			return true
		}
	}
	return false
}

// Labels use the same layout for SVG and PDF. Long IDs wrap without truncation.
type chartBounds struct{ Left, Right, Top, Bottom, LabelSize float64 }

func textWidthUnits(s string) float64 {
	n := 0.
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			n += 1
		} else {
			n += .62
		}
	}
	return n
}
func individualLabel(ind Individual, a *Analysis) string {
	for j := len(ind.Points) - 1; j >= 0; j-- {
		if v := ind.Points[j].Mean; v != nil {
			if *v < a.MinY || *v > a.MaxY {
				return ind.ID + " (Y clipped)"
			}
			break
		}
	}
	return ind.ID
}
func boundsForChart(a *Analysis) chartBounds {
	c := a.Config
	b := chartBounds{Left: 90, Right: c.Width - 30, Top: 76, Bottom: c.Height - 83, LabelSize: math.Min(12, math.Max(8, c.FontSize*.78))}
	if c.FontSize > 20 {
		b.Left = 110
		b.Bottom = c.Height - 100
	}
	if a.TimePlotAxis {
		b.Bottom = c.Height - math.Max(112, c.FontSize+88)
		if c.ShowStartArrow && c.Start <= 0 && c.End > 0 && c.StartArrowText != "" {
			b.Bottom = c.Height - math.Max(130, c.FontSize+105)
		}
	} else if c.PhaseTicks {
		b.Bottom = c.Height - math.Max(112, c.FontSize*4.7+25)
	}
	if c.usesAnimalCurves() && len(a.Individuals) > 0 {
		width := 0.
		for _, ind := range a.Individuals {
			width = math.Max(width, textWidthUnits(individualLabel(ind, a))*b.LabelSize+28)
		}
		b.Right -= math.Max(80, math.Min((c.Width-b.Left-30)*.36, width))
	}
	return b
}
func wrapCurveID(s string, width, size float64) []string {
	var out []string
	line := ""
	for _, r := range s {
		if line != "" && textWidthUnits(line+string(r))*size > width {
			out = append(out, line)
			line = ""
		}
		line += string(r)
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
func fitAnimalLabels(a *Analysis) error {
	if !a.Config.usesAnimalCurves() || len(a.Individuals) == 0 {
		return nil
	}
	b := boundsForChart(a)
	need := 4. * float64(len(a.Individuals)-1)
	for _, ind := range a.Individuals {
		need += float64(len(wrapCurveID(individualLabel(ind, a), a.Config.Width-b.Right-26, b.LabelSize))) * b.LabelSize * 1.2
	}
	if need > b.Bottom-b.Top {
		old := a.Config.Height
		a.Config.Height += math.Ceil(need-(b.Bottom-b.Top)) + 8
		if a.Config.Height > 2500 {
			return fmt.Errorf("动物ID标签过长，请增大图宽或减少同图动物数")
		}
		a.Warnings = append(a.Warnings, fmt.Sprintf("为完整显示动物ID，图高由%g自动增加为%g像素", old, a.Config.Height))
	}
	return nil
}

type curveEndLabel struct {
	ID, Color   string
	End         xy
	Lines       []string
	Top, Height float64
}

func curveEndLabels(a *Analysis, b chartBounds) []curveEndLabel {
	c := a.Config
	var labels []curveEndLabel
	for _, ind := range a.Individuals {
		for j := len(ind.Points) - 1; j >= 0; j-- {
			q := ind.Points[j]
			if q.Mean == nil {
				continue
			}
			x := b.Left + (q.X-c.Start)/(c.End-c.Start)*(b.Right-b.Left)
			x = math.Max(b.Left, math.Min(b.Right, x))
			y := b.Bottom - (*q.Mean-a.MinY)/(a.MaxY-a.MinY)*(b.Bottom-b.Top)
			y = math.Max(b.Top, math.Min(b.Bottom, y))
			lines := wrapCurveID(individualLabel(ind, a), c.Width-b.Right-26, b.LabelSize)
			labels = append(labels, curveEndLabel{ID: ind.ID, Color: ind.Color, End: xy{x, y}, Lines: lines, Height: float64(len(lines)) * b.LabelSize * 1.2})
			break
		}
	}
	sort.SliceStable(labels, func(i, j int) bool { return labels[i].End.Y < labels[j].End.Y })
	for i := range labels {
		labels[i].Top = math.Max(b.Top, labels[i].End.Y-labels[i].Height/2)
		if i > 0 {
			labels[i].Top = math.Max(labels[i].Top, labels[i-1].Top+labels[i-1].Height+4)
		}
	}
	if len(labels) > 0 {
		last := len(labels) - 1
		labels[last].Top = math.Min(labels[last].Top, b.Bottom-labels[last].Height)
		for i := last - 1; i >= 0; i-- {
			labels[i].Top = math.Min(labels[i].Top, labels[i+1].Top-labels[i].Height-4)
		}
	}
	return labels
}
func drawCurveEndLabels(p painter, a *Analysis, b chartBounds) {
	for _, l := range curveEndLabels(a, b) {
		center := l.Top + l.Height/2
		p.Line([]xy{l.End, {b.Right + 4, l.End.Y}, {b.Right + 13, center}}, l.Color, .8, .8)
		p.Dot(l.End.X, l.End.Y, 2.1, l.Color, 1)
		for i, line := range l.Lines {
			p.Text(b.Right+17, l.Top+b.LabelSize+float64(i)*b.LabelSize*1.2, line, b.LabelSize, l.Color, "start", 0)
		}
	}
}
