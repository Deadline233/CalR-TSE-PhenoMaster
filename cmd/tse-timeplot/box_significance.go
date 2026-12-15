package main

import "fmt"

func boxSignificanceLabel(phase BoxPhase, r BoxRequest) string {
	p := phase.Stats.P
	if r.PAdjust != "" && r.PAdjust != "none" {
		p = phase.AdjustedP
	}
	if p == nil || !finite(*p) || *p < 0 || *p > 1 {
		if r.SignificanceMode == "pvalue" {
			return "P = NA"
		}
		return "NA"
	}
	if r.SignificanceMode == "pvalue" {
		return fmt.Sprintf("P = %.4f", *p)
	}
	switch {
	case *p < .001:
		return "***"
	case *p < .01:
		return "**"
	case *p < .05:
		return "*"
	default:
		return "ns"
	}
}
