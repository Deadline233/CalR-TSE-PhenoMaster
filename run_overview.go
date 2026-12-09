package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type RunSpanSummary struct {
	Run, File, Start, End                           string
	Hours, IntervalMinutes, LongestSampleGapMinutes float64
	Rows, Animals, UniqueTimestamps                 int
}
type BetweenRunGap struct {
	From, To, FromEnd, ToStart          string
	SignedHours, GapHours, OverlapHours float64
}
type RunOverview struct {
	Runs                         []RunSpanSummary
	Gaps                         []BetweenRunGap
	Calendar                     *MergeTimeRange
	TotalRunHours, UnionRunHours float64
	RunCount, Animals, Rows      int
}

func sourceFingerprint(d *Dataset) string {
	if d == nil {
		return ""
	}
	type identity struct {
		ID, File, SHA, Start, End string
		Count                     int
	}
	var entries []identity
	for _, r := range d.Runs {
		entries = append(entries, identity{r.ID, r.File, r.SHA256, r.Start, r.End, r.Count})
	}
	b, _ := json.Marshal(entries)
	sum := sha256.Sum256(b)
	return fmt.Sprintf("%x", sum)
}
func makeRunOverview(d *Dataset) *RunOverview {
	o := &RunOverview{Rows: len(d.Records), Animals: len(d.Subjects), RunCount: len(d.Runs)}
	byRun := map[string][]Record{}
	for _, r := range d.Records {
		byRun[r.Run] = append(byRun[r.Run], r)
	}
	for _, r := range d.Runs {
		s := RunSpanSummary{Run: r.ID, File: r.File, Start: r.Start, End: r.End, Hours: mustTime(r.End).Sub(mustTime(r.Start)).Hours(), IntervalMinutes: r.Interval, Rows: len(byRun[r.ID])}
		animals := map[string]bool{}
		stamps := map[int64]bool{}
		var times []time.Time
		for _, v := range byRun[r.ID] {
			animals[v.Subject] = true
			if !stamps[v.Time.UnixNano()] {
				stamps[v.Time.UnixNano()] = true
				times = append(times, v.Time)
			}
		}
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		for i := 1; i < len(times); i++ {
			gap := times[i].Sub(times[i-1]).Minutes()
			if gap > s.LongestSampleGapMinutes {
				s.LongestSampleGapMinutes = gap
			}
		}
		s.Animals, s.UniqueTimestamps = len(animals), len(times)
		o.Runs = append(o.Runs, s)
		o.TotalRunHours += s.Hours
	}
	sort.SliceStable(o.Runs, func(i, j int) bool { return o.Runs[i].Start < o.Runs[j].Start })
	if len(o.Runs) == 0 {
		return o
	}
	lo, hi := mustTime(o.Runs[0].Start), mustTime(o.Runs[0].End)
	unionLo, unionHi := lo, hi
	for i, r := range o.Runs {
		a, b := mustTime(r.Start), mustTime(r.End)
		if b.After(hi) {
			hi = b
		}
		if i > 0 {
			before := o.Runs[i-1]
			prevEnd := mustTime(before.End)
			g := BetweenRunGap{From: before.Run, To: r.Run, FromEnd: before.End, ToStart: r.Start, SignedHours: a.Sub(prevEnd).Hours()}
			if a.After(prevEnd) {
				g.GapHours = g.SignedHours
			} else {
				end := b
				if prevEnd.Before(end) {
					end = prevEnd
				}
				if end.After(a) {
					g.OverlapHours = end.Sub(a).Hours()
				}
			}
			o.Gaps = append(o.Gaps, g)
			if a.After(unionHi) {
				o.UnionRunHours += unionHi.Sub(unionLo).Hours()
				unionLo, unionHi = a, b
			} else if b.After(unionHi) {
				unionHi = b
			}
		}
	}
	o.UnionRunHours += unionHi.Sub(unionLo).Hours()
	o.Calendar = mergeTimeRange(lo, hi)
	return o
}

func intervalSourceDataset(d *Dataset, mode string) *Dataset {
	out := *d
	out.Records = append([]Record(nil), d.Records...)
	out.Runs = append([]Run(nil), d.Runs...)
	sort.SliceStable(out.Records, func(i, j int) bool {
		a, b := out.Records[i], out.Records[j]
		if a.Run != b.Run {
			return a.Run < b.Run
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Time.Before(b.Time)
	})
	modes := sourceIntakeModes(d, mode)
	previous := map[string]map[string]float64{}
	for i := range out.Records {
		r := &out.Records[i]
		r.Values = intervalRecordValues(*r, modes, previous)
	}

	for i := range out.Runs {
		out.Runs[i].InputIntakeMode = "interval"
		out.Runs[i].IntakeSuggestion = "interval"
		out.Runs[i].FeedInputMode = "interval"
		out.Runs[i].DrinkInputMode = "interval"
	}
	return &out
}

func datasetWithProcessingRows(d *Dataset, rows []Record) *Dataset {
	out := *d
	out.Records = rows
	out.Subjects = nil
	out.Runs = nil
	subjects := map[string]Subject{}
	runs := map[string]Run{}
	for _, s := range d.Subjects {
		subjects[s.ID] = s
	}
	for _, r := range d.Runs {
		runs[r.ID] = r
	}
	seenS, seenR := map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		s := subjects[row.Subject]
		r := runs[row.Run]
		if !seenS[row.Subject] {
			s.Count = 0
			s.Start = stamp(row.Time)
			s.End = s.Start
			seenS[row.Subject] = true
		}
		s.Count++
		if stamp(row.Time) < s.Start {
			s.Start = stamp(row.Time)
		}
		if stamp(row.Time) > s.End {
			s.End = stamp(row.Time)
		}
		subjects[row.Subject] = s
		if !seenR[row.Run] {
			r.Count = 0
			r.Start = stamp(row.Time)
			r.End = r.Start
			seenR[row.Run] = true
		}
		r.Count++
		if stamp(row.Time) < r.Start {
			r.Start = stamp(row.Time)
		}
		if stamp(row.Time) > r.End {
			r.End = stamp(row.Time)
		}
		runs[row.Run] = r
	}
	for _, s := range d.Subjects {
		if seenS[s.ID] {
			out.Subjects = append(out.Subjects, subjects[s.ID])
		}
	}
	for _, r := range d.Runs {
		if seenR[r.ID] {
			out.Runs = append(out.Runs, runs[r.ID])
		}
	}
	return &out
}
func cropOriginalDates(d *Dataset, p RunPreview) *Dataset {
	shifts := map[string]time.Duration{}
	for _, c := range p.Changes {
		shifts[c.Run] = time.Duration(c.ShiftHours * float64(time.Hour))
	}
	rows := append([]Record(nil), d.Records...)
	for i := range rows {
		rows[i].Time = rows[i].Time.Add(-shifts[rows[i].Run])
	}
	return datasetWithProcessingRows(d, rows)
}
