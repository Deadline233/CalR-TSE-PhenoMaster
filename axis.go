package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

type AxisTick struct {
	Elapsed                float64
	Clock, Phase, DateTime string
}

const axisHourEpsilon = 1e-8

func photoperiodTransitions(ref time.Time, c Config) []AxisTick {
	t0 := ref.Add(time.Duration(c.Start * float64(time.Hour)))
	t1 := ref.Add(time.Duration(c.End * float64(time.Hour)))
	var out []AxisTick
	for d := day(t0).Add(-24 * time.Hour); !d.After(day(t1).Add(24 * time.Hour)); d = d.Add(24 * time.Hour) {
		for _, p := range []struct {
			H    float64
			Name string
		}{{c.Light, "Light"}, {c.Dark, "Dark"}} {
			at := d.Add(time.Duration(p.H * float64(time.Hour)))
			x := at.Sub(ref).Hours()
			if x >= c.Start-axisHourEpsilon && x <= c.End+axisHourEpsilon {
				out = append(out, AxisTick{x, at.Format("15:04"), p.Name, stamp(at)})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Elapsed < out[j].Elapsed })
	return out
}

func phaseAxisTicks(ref time.Time, c Config) []AxisTick {
	out := photoperiodTransitions(ref, c)
	if len(out) == 0 {
		for _, x := range []float64{c.Start, c.End} {
			at := ref.Add(time.Duration(x * float64(time.Hour)))
			out = append(out, AxisTick{x, at.Format("15:04"), "", stamp(at)})
		}
	}
	return out
}
func elapsedLabel(x float64) string {
	// Drop seconds, rather than rounding them into the next minute. The small
	// tolerance only compensates for floating-point noise at exact minutes.
	minutes := int64(math.Floor(math.Abs(x)*60 + 1e-8))
	sign := ""
	if x < 0 && minutes > 0 {
		sign = "-"
	}
	if minutes%60 == 0 {
		return fmt.Sprintf("%s%dh", sign, minutes/60)
	}
	return fmt.Sprintf("%s%dh%dmin", sign, minutes/60, minutes%60)
}

// Number days on the experiment's elapsed axis, even in a cropped view.
func visibleExperimentDays(c Config) (int, int) {
	first := int(math.Max(1, math.Ceil((c.Start-axisHourEpsilon)/24)))
	last := int(math.Floor((c.End + axisHourEpsilon) / 24))
	return first, last
}

func drawExperimentDayGuides(p painter, c Config, xmap func(float64) float64, top, bottom float64) {
	first, last := visibleExperimentDays(c)
	for day := first; day <= last; day++ {
		x := xmap(float64(day) * 24)
		p.DashedVertical(x, top, bottom)
	}
}

func drawTimePlotAxis(p painter, c Config, ref time.Time, xmap func(float64) float64, bottom float64) {
	size := math.Min(13, c.FontSize*.8)
	first, last := visibleExperimentDays(c)
	if first <= last {
		labelWidth := textWidthUnits(fmt.Sprintf("Day%d", last))
		daySize := math.Min(size, .85*(xmap(24)-xmap(0))/labelWidth)
		for day := first; day <= last; day++ {
			x := xmap(float64(day) * 24)
			p.Text(x, bottom+10+size, fmt.Sprintf("Day%d", day), daySize, "#334155", "middle", 0)
		}
	}

	transitions := photoperiodTransitions(ref, c)
	if c.PhaseTicks {
		for _, tick := range transitions {
			drawPhaseTick(p, xmap(tick.Elapsed), bottom)
		}
	}

	if len(transitions) > 0 && transitions[0].Elapsed > c.Start+axisHourEpsilon {
		at := transitions[0].Elapsed
		if !c.PhaseTicks {
			drawPhaseTick(p, xmap(at), bottom)
		}
		p.Text(xmap(at), bottom+40, phaseDurationLabel(at-c.Start), size, "#334155", "middle", 0)
	}

	// A window entirely within one phase gets a single bracket for its duration.
	tailStart := c.Start
	if len(transitions) > 0 {
		tailStart = transitions[len(transitions)-1].Elapsed
	}
	if c.End-tailStart > axisHourEpsilon {
		left, right := xmap(tailStart), xmap(c.End)
		y := bottom + 49
		p.Line([]xy{{left, y - 5}, {left, y}, {right, y}, {right, y - 5}}, "#334155", 1, 1)
		p.Text((left+right)/2, bottom+65, phaseDurationLabel(c.End-tailStart), size, "#334155", "middle", 0)
	}
	drawStartArrow(p, c, xmap, bottom, size)
}

func drawPhaseTick(p painter, x, bottom float64) {
	p.Line([]xy{{x, bottom}, {x, bottom + 5}}, "#334155", 1, 1)
}

func phaseDurationLabel(hours float64) string {
	if hours < 1.0/60 {
		return fmt.Sprintf("%gs", math.Max(1, math.Floor(hours*3600+1e-8)))
	}
	return elapsedLabel(hours)
}

func drawStartArrow(p painter, c Config, xmap func(float64) float64, bottom, size float64) {
	if c.ShowStartArrow && c.Start <= 0 && c.End > 0 {
		x := xmap(0)
		p.Line([]xy{{x, bottom + 21}, {x, bottom + 1}}, "#334155", 1.4, 1)
		p.Polygon([]xy{{x, bottom + 1}, {x - 3, bottom + 7}, {x + 3, bottom + 7}}, "#334155", 1)
		p.Text(x, bottom+84, c.StartArrowText, math.Min(size, (xmap(c.End)-x)/math.Max(1, textWidthUnits(c.StartArrowText))), "#334155", "start", 0)
	}
}
