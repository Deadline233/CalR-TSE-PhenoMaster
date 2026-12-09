package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Both vector formats share this layout. Labels occupy a separate rail so
// coincident observations remain at their true coordinates and are all named.
type qcScatterLabel struct {
	ID, Text, Color string
	Group           int
	Point           xy
	Lines           []string
	Top, Height     float64
}

type qcScatterLayout struct {
	Width, Height, Left, Right, Top, Bottom float64
	XMin, XMax, YMin, YMax, XStep, YStep    float64
	LabelX, LabelWidth, LabelSize           float64
	Labels                                  []qcScatterLabel
}

func qcScatterEligible(s QCSubject) bool {
	return s.Plottable && s.Group >= 0 && s.Group < 2 && s.DeltaMass != nil && s.EnergyBalance != nil && finite(*s.DeltaMass) && finite(*s.EnergyBalance)
}

func qcGroupName(report *QCReport, group int) string {
	if group >= 0 && group < 2 {
		if name := strings.TrimSpace(report.Request.Config.GroupNames[group]); name != "" {
			return name
		}
	}
	return fmt.Sprintf("Group %c", 'A'+group)
}

func qcAxisLabel(value, step float64) string {
	if math.Abs(value) < step*1e-7 {
		value = 0
	}
	if step < 0.0001 || math.Abs(value) >= 1e6 {
		return strconv.FormatFloat(value, 'g', 5, 64)
	}
	return labelNumber(value, step)
}

func makeQCScatterLayout(report *QCReport) qcScatterLayout {
	c := report.Request.Config
	l := qcScatterLayout{Width: c.Width, Height: math.Max(400, c.Height), Left: 90, Top: 105, LabelSize: math.Min(12, math.Max(9, c.FontSize*.72))}
	l.XMin, l.XMax, l.YMin, l.YMax = qcScatterBounds(report)
	l.XStep, l.YStep = niceStep((l.XMax-l.XMin)/6), niceStep((l.YMax-l.YMin)/6)
	// Outward rounding guarantees all finite observations, including extremes,
	// have margins and that the axes end at readable tick values.
	l.XMin, l.XMax = math.Floor(l.XMin/l.XStep)*l.XStep, math.Ceil(l.XMax/l.XStep)*l.XStep
	l.YMin, l.YMax = math.Floor(l.YMin/l.YStep)*l.YStep, math.Ceil(l.YMax/l.YStep)*l.YStep
	l.YMin, l.YMax = plotYBounds(l.YMin, l.YMax, c)
	l.YStep = niceStep((l.YMax - l.YMin) / 6)
	for _, v := range []float64{l.YMin, l.YMax, 0} {
		l.Left = math.Max(l.Left, textWidthUnits(qcAxisLabel(v, l.YStep))*c.FontSize*.8+52)
	}
	l.Right = l.Width - 35
	if report.Request.ShowLabels {
		maxWidth := 0.
		for _, s := range report.Subjects {
			if !qcScatterEligible(s) {
				continue
			}
			text := fmt.Sprintf("%s [%s]", s.ID, qcGroupName(report, s.Group))
			l.Labels = append(l.Labels, qcScatterLabel{ID: s.ID, Group: s.Group, Text: text, Color: c.Colors[s.Group], Point: xy{*s.DeltaMass, *s.EnergyBalance}})
			maxWidth = math.Max(maxWidth, textWidthUnits(text)*l.LabelSize)
		}
		if len(l.Labels) > 0 {
			rail := math.Max(96, math.Min(maxWidth+8, (l.Width-l.Left-24)*.34))
			l.Right = l.Width - 24 - rail - 20
			l.LabelX = l.Right + 20
			l.LabelWidth = l.Width - 16 - l.LabelX
			need := 16. + 4*float64(len(l.Labels)-1)
			for i := range l.Labels {
				label := &l.Labels[i]
				label.Lines = wrapCurveID(label.Text, l.LabelWidth, l.LabelSize)
				label.Height = float64(len(label.Lines)) * l.LabelSize * 1.25
				need += label.Height
			}
			l.Height = math.Max(l.Height, math.Ceil(l.Top+need+85))
		}
	}
	l.Bottom = l.Height - 85
	for i := range l.Labels {
		l.Labels[i].Point = l.mapPoint(l.Labels[i].Point)
	}
	sort.SliceStable(l.Labels, func(i, j int) bool {
		if l.Labels[i].Point.Y != l.Labels[j].Point.Y {
			return l.Labels[i].Point.Y < l.Labels[j].Point.Y
		}
		if l.Labels[i].Group != l.Labels[j].Group {
			return l.Labels[i].Group < l.Labels[j].Group
		}
		return l.Labels[i].ID < l.Labels[j].ID
	})
	for i := range l.Labels {
		label := &l.Labels[i]
		label.Top = math.Max(l.Top+8, label.Point.Y-label.Height/2)
		if i > 0 {
			prev := l.Labels[i-1]
			label.Top = math.Max(label.Top, prev.Top+prev.Height+4)
		}
	}
	if len(l.Labels) > 0 {
		last := len(l.Labels) - 1
		l.Labels[last].Top = math.Min(l.Labels[last].Top, l.Bottom-8-l.Labels[last].Height)
		for i := last - 1; i >= 0; i-- {
			l.Labels[i].Top = math.Min(l.Labels[i].Top, l.Labels[i+1].Top-l.Labels[i].Height-4)
		}
	}
	return l
}

func (l qcScatterLayout) mapPoint(point xy) xy {
	return xy{l.Left + (point.X-l.XMin)/(l.XMax-l.XMin)*(l.Right-l.Left), l.Bottom - (point.Y-l.YMin)/(l.YMax-l.YMin)*(l.Bottom-l.Top)}
}

func drawQCScatterLabels(p painter, l qcScatterLayout) {
	for _, label := range l.Labels {
		center := label.Top + label.Height/2
		p.Line([]xy{label.Point, {l.Right + 4, label.Point.Y}, {l.LabelX - 5, center}}, label.Color, .65, .65)
		for i, line := range label.Lines {
			p.Text(l.LabelX, label.Top+l.LabelSize+float64(i)*l.LabelSize*1.25, line, l.LabelSize, label.Color, "start", 0)
		}
	}
}
