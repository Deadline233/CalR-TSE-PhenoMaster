package main

import (
	"fmt"
	"math"
)

func normalizeBoxPlotStyle(r *BoxRequest) error {
	if r.XTickDirection == "" {
		r.XTickDirection = "out"
	}
	if r.YTickDirection == "" {
		r.YTickDirection = "out"
	}
	if r.XTickDirection != "out" && r.XTickDirection != "in" {
		return fmt.Errorf("横坐标轴刻度方向请选择向外或向内")
	}
	if r.YTickDirection != "out" && r.YTickDirection != "in" {
		return fmt.Errorf("纵坐标轴刻度方向请选择向外或向内")
	}
	if r.ComparisonLineStyle == "" {
		r.ComparisonLineStyle = "line"
	}
	if r.ComparisonLineStyle != "line" && r.ComparisonLineStyle != "bracket" {
		return fmt.Errorf("差异比较线请选择仅短横线或短横线加两端竖线")
	}
	if r.ComparisonPosition == "" {
		r.ComparisonPosition = "top"
	}
	if r.ComparisonPosition != "top" && r.ComparisonPosition != "near" {
		return fmt.Errorf("差异线位置请选择统一顶端或贴近数据")
	}
	for _, color := range r.MeanColors {
		if color != "" && !validCurveColor(color) {
			return fmt.Errorf("平均数标识颜色应为 #RRGGBB")
		}
	}
	if r.MeanMarker == "" {
		r.MeanMarker = "diamond"
	}
	switch r.MeanMarker {
	case "diamond", "cross", "square", "none":
	default:
		return fmt.Errorf("平均数标识请选择菱形、十字线、方块或无标识")
	}
	return nil
}

type uniformBoxLinePainter struct {
	painter
	width float64
}

func (p uniformBoxLinePainter) Line(v []xy, color string, _ float64, alpha float64) {
	p.painter.Line(v, color, p.width, alpha)
}

func drawBoxMean(p painter, marker, color string, x, y float64) {
	switch marker {
	case "diamond":
		p.Polygon([]xy{{x, y - 5}, {x + 5, y}, {x, y + 5}, {x - 5, y}}, color, 1)
	case "cross":
		p.Line([]xy{{x - 4, y}, {x + 4, y}}, color, 1.2, 1)
		p.Line([]xy{{x, y - 4}, {x, y + 4}}, color, 1.2, 1)
	case "square":
		p.Rect(x-4, y-4, 8, 8, color, 1)
	}
}

// Reserve the upper-right header area for an aligned two-row legend. Bound
// its text to that area so long group names cannot extend past the canvas.
func drawBoxLegend(p painter, c Config, left, right float64) {
	units := math.Max(1, math.Max(textWidthUnits(c.GroupNames[0]), textWidthUnits(c.GroupNames[1])))
	font := math.Min(math.Min(c.FontSize*.8, 15), ((right-left)*.45-32)/units)
	x := right - 32 - units*font
	for i, name := range c.GroupNames {
		y := 48. + float64(i)*20
		p.Line([]xy{{x, y - 4}, {x + 24, y - 4}}, c.Colors[i], 3, 1)
		p.Text(x+32, y, name, font, "#334155", "start", 0)
	}
}
