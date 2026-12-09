package main

import "math"

type scaledLinePainter struct {
	painter
	scale float64
}

func (p scaledLinePainter) Line(v []xy, color string, width, alpha float64) {
	p.painter.Line(v, color, width*p.scale, alpha)
}

func plotYBounds(lo, hi float64, c Config) (float64, float64) {
	if c.PlotYMin != nil {
		lo = *c.PlotYMin
	}
	if c.PlotYMax != nil {
		hi = *c.PlotYMax
	}
	if hi <= lo {
		pad := math.Max(1, math.Max(math.Abs(lo), math.Abs(hi))*.1)
		if c.PlotYMin == nil {
			lo = hi - pad
		} else if c.PlotYMax == nil {
			hi = lo + pad
		}
	}
	return lo, hi
}
