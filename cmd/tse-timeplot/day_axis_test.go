package main

import (
	"strings"
	"testing"
	"time"
)

func TestExperimentDaysAndPartialPhases(t *testing.T) {
	c := defaultConfig()
	ref := time.Date(2026, 12, 1, 14, 40, 0, 0, time.UTC)
	c.Start, c.End = 0, 60+35.0/60
	xmap := func(h float64) float64 { return 90 + 6*h }

	p := &svgPainter{}
	drawExperimentDayGuides(p, c, xmap, 76, 250)
	drawTimePlotAxis(p, c, ref, xmap, 250)
	svg := p.String()
	for _, want := range []string{
		`d="M234.000 76.000 V250.000"`, `d="M378.000 76.000 V250.000"`,
		`d="M116.000 250.000 L116.000 255.000"`,
		`d="M404.000 294.000 L404.000 299.000 L453.500 299.000 L453.500 294.000"`,
		">4h20min</text>", ">8h15min</text>", ">Day1</text>", ">Day2</text>",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(svg, `stroke-dasharray="4 4"`) != 2 || strings.Contains(svg, "19:00") || strings.Contains(svg, ">D1</text>") {
		t.Fatal("unexpected guide count or legacy axis label")
	}

	c.Start = 30
	p = &svgPainter{}
	drawTimePlotAxis(p, c, ref, xmap, 250)
	if strings.Contains(p.String(), ">Day1</text>") || !strings.Contains(p.String(), ">Day2</text>") {
		t.Fatal("zooming renumbered the experiment days")
	}
}

func TestPhaseAlignedAndSinglePhaseWindows(t *testing.T) {
	c := defaultConfig()
	ref := time.Date(2026, 12, 1, 7, 0, 0, 0, time.UTC)
	xmap := func(h float64) float64 { return 90 + 30*h }
	c.End = 24
	p := &svgPainter{}
	drawTimePlotAxis(p, c, ref, xmap, 250)
	if !strings.Contains(p.String(), ">Day1</text>") || strings.Contains(p.String(), "294.000") {
		t.Fatal("a complete day should show its Day label without an ending bracket")
	}
	c.Start, c.End = 2, 4
	p = &svgPainter{}
	drawTimePlotAxis(p, c, ref, xmap, 250)
	if strings.Count(p.String(), ">2h</text>") != 1 || !strings.Contains(p.String(), `d="M150.000 294.000 L150.000 299.000 L210.000 299.000 L210.000 294.000"`) {
		t.Fatal("a window within a single phase should show one bracket covering the window")
	}
}
