package main

import (
	"fmt"
	"strings"
)

type GapFill struct {
	Index, Left, Right, GapBins int
	Value                       float64
	SEM                         *float64
	Sources                     uint64
}
type PlotImputation struct {
	Curve, Subject          string
	Group                   int
	Displayed               bool
	X, Value, LeftX, RightX float64
	SEM                     *float64
	GapBins                 int
	SourceRuns              string
}

// Only fill bounded short gaps. A source must be present at BOTH brackets.
func fillShortPlotGaps(raw []Point, sources []uint64, maxGap int) ([]Point, []GapFill) {
	points := append([]Point(nil), raw...)
	var fills []GapFill
	if maxGap <= 0 {
		return points, fills
	}
	for i := 0; i < len(raw); {
		if raw[i].Mean != nil {
			i++
			continue
		}
		begin := i
		for i < len(raw) && raw[i].Mean == nil {
			i++
		}
		end := i
		count := end - begin
		if begin == 0 || end == len(raw) || count > maxGap {
			continue
		}
		left, right := raw[begin-1], raw[end]
		if left.Mean == nil || right.Mean == nil || right.X <= left.X {
			continue
		}
		shared := uint64(0)
		if sources != nil {
			if len(sources) != len(raw) {
				continue
			}
			shared = sources[begin-1] & sources[end]
			if shared == 0 {
				continue
			}
		}
		for j := begin; j < end; j++ {
			f := (raw[j].X - left.X) / (right.X - left.X)
			value := *left.Mean*(1-f) + *right.Mean*f
			if !finite(value) {
				continue
			}
			points[j].Mean = ptr(value)
			points[j].N = 0
			points[j].ImputedBins = 1
			if left.SEM != nil && right.SEM != nil {
				points[j].SEM = ptr(*left.SEM*(1-f) + *right.SEM*f)
			}
			fills = append(fills, GapFill{j, begin - 1, end, count, value, points[j].SEM, shared})
		}
	}
	return points, fills
}
func (a *Analysis) smoothPlot(raw []Point, sources []uint64, runs map[string]uint64, curve, id string, group int, displayed bool) []Point {
	prepared := raw
	if a.Config.MissingMode == "linear" && a.Config.MaxGapBins > 0 {
		var fills []GapFill
		prepared, fills = fillShortPlotGaps(raw, sources, a.Config.MaxGapBins)
		for _, f := range fills {
			names := []string{}
			for name, bits := range runs {
				if bits&f.Sources != 0 {
					names = append(names, name)
				}
			}
			sortStrings(names)
			a.Imputations = append(a.Imputations, PlotImputation{Curve: curve, Subject: id, Group: group, Displayed: displayed, X: raw[f.Index].X, Value: f.Value, SEM: f.SEM, LeftX: raw[f.Left].X, RightX: raw[f.Right].X, GapBins: f.GapBins, SourceRuns: strings.Join(names, "|")})
			if displayed {
				a.Summary["InterpolatedPlotBins"]++
			}
		}
	}
	return rolling(prepared, a.Config.Rolling, a.Config.RollMode)
}
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
func plotGapNote(c Config) string {
	if c.MissingMode != "linear" || c.MaxGapBins == 0 {
		return "gaps preserved"
	}
	return fmt.Sprintf("linear gaps <=%d bins (%g min), display only", c.MaxGapBins, float64(c.MaxGapBins)*c.BinMinutes)
}
