package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type SampleDiagnostic struct {
	ID, Run, Metric, Label, Group                                      string
	PlotPoints, ValidPoints, ImputedPoints, MissingPoints, GapEpisodes int
	MissingMinutes                                                     float64
	FluctuationCount, DayHighCount                                     *int
	FluctuationMinutes, DayHighMinutes                                 *float64
	Notes                                                              []string
}
type DiagnosticEvent struct {
	ID, Metric, Kind string
	Start, End       float64
}
type diagnosticSpan struct{ lo, hi float64 }

func mergeDiagnosticSpans(spans []diagnosticSpan) []diagnosticSpan {
	sort.SliceStable(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	var out []diagnosticSpan
	for _, s := range spans {
		if s.hi < s.lo {
			continue
		}
		if len(out) > 0 && s.lo <= out[len(out)-1].hi+1e-10 {
			out[len(out)-1].hi = math.Max(s.hi, out[len(out)-1].hi)
		} else {
			out = append(out, s)
		}
	}
	return out
}
func spanMinutes(s []diagnosticSpan) float64 {
	v := 0.
	for _, p := range s {
		v += (p.hi - p.lo) * 60
	}
	return v
}

// Daylight uses the same aligned reference clock as the plotted dark shading.
// Crossing a light/dark boundary is split exactly, including wrapped cycles.
func daylightParts(lo, hi float64, ref time.Time, c Config) []diagnosticSpan {
	clock := float64(ref.Hour()) + float64(ref.Minute())/60 + float64(ref.Second())/3600
	first, last := int(math.Floor((clock+lo)/24))-1, int(math.Floor((clock+hi)/24))+1
	var out []diagnosticSpan
	for day := first; day <= last; day++ {
		a, b := float64(day)*24+c.Light-clock, float64(day)*24+c.Dark-clock
		if c.Dark < c.Light {
			b += 24
		}
		a, b = math.Max(lo, a), math.Min(hi, b)
		if a < b-1e-12 {
			out = append(out, diagnosticSpan{a, b})
		}
	}
	return out
}
func daylightAt(x float64, ref time.Time, c Config) bool {
	t := ref.Add(time.Duration(x * float64(time.Hour)))
	h := float64(t.Hour()) + float64(t.Minute())/60 + float64(t.Second())/3600 + float64(t.Nanosecond())/float64(time.Hour)
	if c.Light < c.Dark {
		return h >= c.Light && h < c.Dark
	}
	return h >= c.Light || h < c.Dark
}

func diagnoseSamples(a *Analysis) ([]SampleDiagnostic, []DiagnosticEvent) {
	var rows []SampleDiagnostic
	var events []DiagnosticEvent
	c := a.Config
	ref, _ := time.Parse("2006-01-02 15:04:05", a.Reference)
	runs := map[string]string{}
	for _, s := range a.Means {
		runs[s.ID] = s.Run
	}
	for _, ind := range a.Individuals {
		r := SampleDiagnostic{ID: ind.ID, Run: runs[ind.ID], Metric: c.Metric, Label: metricFor(c.Metric).Label, Group: c.GroupNames[ind.Group]}
		var pts []Point
		for _, p := range ind.Points {
			if p.X >= c.Start-1e-10 && p.X <= c.End+1e-10 {
				pts = append(pts, p)
			}
		}
		r.PlotPoints = len(pts)
		var gaps []diagnosticSpan
		inGap := false
		for _, p := range pts {
			if p.Mean != nil {
				r.ValidPoints++
				if p.ImputedBins > 0 {
					r.ImputedPoints++
				}
				inGap = false
			} else {
				r.MissingPoints++
				if !inGap {
					r.GapEpisodes++
					inGap = true
				}
				lo, hi := math.Max(c.Start, p.X-c.BinMinutes/120), math.Min(c.End, p.X+c.BinMinutes/120)
				r.MissingMinutes += math.Max(0, hi-lo) * 60
				gaps = append(gaps, diagnosticSpan{lo, hi})
			}
		}
		for _, g := range mergeDiagnosticSpans(gaps) {
			events = append(events, DiagnosticEvent{ind.ID, c.Metric, "missing_plot_segment", g.lo, g.hi})
		}
		if c.Metric == "rer" {
			var fluct, high []diagnosticSpan
			assessable := false
			// Work within continuous drawn segments; no comparison or inferred
			// duration bridges an unfilled plotting gap.
			for start := 0; start < len(pts); {
				for start < len(pts) && pts[start].Mean == nil {
					start++
				}
				end := start
				for end < len(pts) && pts[end].Mean != nil {
					end++
				}
				if start == end {
					break
				}
				var fs, hs []diagnosticSpan
				for i := start; i < end; i++ {
					p := pts[i]
					if *p.Mean > 1 && daylightAt(p.X, ref, c) {
						hs = append(hs, diagnosticSpan{p.X, p.X})
					}
					// At the minimum allowed bin width a 15-minute window has at
					// most 151 points; this bounded scan checks all qualifying pairs.
					earliest := p.X
					for j := i - 1; j >= start && p.X-pts[j].X <= .25+1e-10; j-- {
						if p.X <= pts[j].X {
							continue
						}
						assessable = true
						if math.Abs(*p.Mean-*pts[j].Mean) > .48+1e-12 {
							earliest = pts[j].X
						}
					}
					if earliest < p.X {
						fs = append(fs, diagnosticSpan{earliest, p.X})
					}
					if i == start {
						continue
					}
					before := pts[i-1]
					lo, hi := before.X, p.X
					v, w := *before.Mean, *p.Mean
					if hi <= lo || v <= 1 && w <= 1 {
						continue
					}
					if v <= 1 {
						lo = before.X + (p.X-before.X)*(1-v)/(w-v)
					}
					if w <= 1 {
						hi = before.X + (p.X-before.X)*(1-v)/(w-v)
					}
					hs = append(hs, daylightParts(lo, hi, ref, c)...)
				}
				fluct = append(fluct, mergeDiagnosticSpans(fs)...)
				high = append(high, mergeDiagnosticSpans(hs)...)
				start = end
			}
			if assessable {
				count := len(fluct)
				r.FluctuationCount = &count
				r.FluctuationMinutes = ptr(spanMinutes(fluct))
			} else {
				r.Notes = append(r.Notes, "没有15min内同一连续曲线段的可比较点，波动项不可判定")
			}
			count := len(high)
			r.DayHighCount = &count
			r.DayHighMinutes = ptr(spanMinutes(high))
			for _, s := range fluct {
				events = append(events, DiagnosticEvent{ind.ID, c.Metric, "RER_change_gt_0.48_within_15min", s.lo, s.hi})
			}
			for _, s := range high {
				events = append(events, DiagnosticEvent{ind.ID, c.Metric, "daylight_RER_gt_1", s.lo, s.hi})
			}
		}
		if r.ImputedPoints > 0 {
			r.Notes = append(r.Notes, "依据含绘图插值的最终曲线；插值点不计断点")
		}
		r.Notes = append(r.Notes, "断点为最终曲线的缺失绘图点；缺失时长为各点分箱宽度之和；滚动首尾未生成的位置不计入")
		rows = append(rows, r)
	}
	return rows, events
}

func fmtInt(v *int) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(*v)
}
func sampleDiagnosticsCSV(a *Analysis) []byte {
	c := a.Config
	if a.TimeRequest != nil {
		c = *a.TimeRequest
	}
	includeRER := c.Metric == "rer"
	if len(c.PlotMetrics) > 0 {
		includeRER = false
		for _, k := range c.PlotMetrics {
			includeRER = includeRER || k == "rer"
		}
	}
	header := []string{"subject", "run", "group", "metric", "plotted_slots", "valid_plot_points", "plot_points_with_interpolation", "missing_plot_points", "gap_episodes", "missing_minutes"}
	if includeRER {
		header = append(header, "RER_fluctuation_events", "RER_fluctuation_minutes", "daylight_RER_gt_1_events", "daylight_RER_gt_1_minutes")
	}
	header = append(header, "bin_minutes", "rolling_points", "rolling_mode", "gap_mode", "max_gap_bins", "reference_datetime", "start_h", "end_h", "font_family", "notes")
	header = append(header, dataSourceColumns...)
	rows := [][]string{header}
	for _, r := range a.SampleDiagnostics {
		row := []string{r.ID, r.Run, r.Group, r.Metric, fmt.Sprint(r.PlotPoints), fmt.Sprint(r.ValidPoints), fmt.Sprint(r.ImputedPoints), fmt.Sprint(r.MissingPoints), fmt.Sprint(r.GapEpisodes), fmtPtr(ptr(r.MissingMinutes))}
		if includeRER {
			row = append(row, fmtInt(r.FluctuationCount), fmtPtr(r.FluctuationMinutes), fmtInt(r.DayHighCount), fmtPtr(r.DayHighMinutes))
		}
		row = append(row, fmt.Sprint(c.BinMinutes), fmt.Sprint(c.Rolling), c.RollMode, c.MissingMode, fmt.Sprint(c.MaxGapBins), a.Reference, fmt.Sprint(c.Start), fmt.Sprint(c.End), fontFamily(c.FontFamily), strings.Join(r.Notes, "；"))
		rows = append(rows, append(row, dataSourceFields(a.DataSource)...))
	}
	return csvBytes(rows)
}

func sampleEventsCSV(a *Analysis) []byte {
	rows := [][]string{{"subject", "metric", "event", "start_h", "end_h", "duration_min", "start_datetime", "end_datetime"}}
	ref, _ := time.Parse("2006-01-02 15:04:05", a.Reference)
	for _, e := range a.SampleEvents {
		rows = append(rows, []string{e.ID, e.Metric, e.Kind, fmt.Sprint(e.Start), fmt.Sprint(e.End), fmt.Sprint((e.End - e.Start) * 60), stamp(ref.Add(time.Duration(e.Start * float64(time.Hour)))), stamp(ref.Add(time.Duration(e.End * float64(time.Hour))))})
	}
	return csvBytes(rows)
}
