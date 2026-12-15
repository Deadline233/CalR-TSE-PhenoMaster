package main

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const extraRunHoursRequiringChoice = 24.

type RunWindowChoice struct {
	Run, Start, End string
	Confirmed       bool
	Basis           string
	DurationHours   *float64
}
type RunWindowCandidate struct {
	Start, End string
	DayOffset  int
}
type RunTimeSelection struct {
	Run, File                            string
	Original, Available                  *MergeTimeRange
	Start, End, AlignedStart, AlignedEnd string
	ExtraHours                           float64
	Required, Confirmed, Valid           bool
	Error                                string
	DayCandidateCount                    int
	Candidates                           []RunWindowCandidate
}
type resolvedRunSelection struct {
	Start, End            time.Time
	BaseShift, FinalShift time.Duration
}

// The nominal common window stays fixed while a longer Run can explicitly
// contribute an equivalent later day. Clock alignment permits integer-day
// shifts; elapsed alignment also permits a deliberately chosen clock phase.
func resolveRunTimeSelections(c RunToolsConfig, p *RunPreview, anchor time.Time) (map[string]resolvedRunSelection, error) {
	w := p.Window
	active := map[string]bool{}
	for _, r := range p.Changes {
		active[r.Run] = true
	}
	choices := map[string]RunWindowChoice{}
	for _, v := range c.RunWindows {
		if !active[v.Run] {
			return nil, fmt.Errorf("裁切时段的Run不在本次纳入范围：%s", v.Run)
		}
		if _, ok := choices[v.Run]; ok {
			return nil, fmt.Errorf("Run裁切时段重复：%s", v.Run)
		}
		choices[v.Run] = v
	}
	resolved := map[string]resolvedRunSelection{}
	var failures []string
	independent := c.Mode == "crop" && c.CombineRange == "custom"
	for i := range p.Changes {
		change := &p.Changes[i]
		base := time.Duration(change.ShiftHours * float64(time.Hour))
		lo, hi := mustTime(change.AlignedStart).Add(-base), mustTime(change.AlignedEnd).Add(-base)
		s := RunTimeSelection{Run: change.Run, File: change.File, Original: mergeTimeRange(mustTime(change.BeforeStart), mustTime(change.BeforeEnd)), Available: mergeTimeRange(lo, hi)}
		start, end := lo, hi
		if !independent && w.Selected != nil {
			start, end = mustTime(w.Selected.Start).Add(-base), mustTime(w.Selected.End).Add(-base)
			if c.CombineRange == "custom" {
				if start.Before(lo) {
					start = lo
				}
				if end.After(hi) {
					end = hi
				}
			}
		}
		s.Start, s.End = stamp(start), stamp(end)
		if c.CombineRange == "overlap" && w.Selected != nil {
			s.ExtraHours = s.Available.Hours - w.Selected.Hours
			s.Required = s.ExtraHours >= extraRunHoursRequiringChoice-1e-8
			first := int(math.Ceil(lo.Sub(start).Hours()/24 - 1e-9))
			last := int(math.Floor(hi.Sub(end).Hours()/24 + 1e-9))
			if c.Alignment == "absolute" {
				first, last = 0, 0
			}
			if last >= first {
				s.DayCandidateCount = last - first + 1
				for k := first; k <= last && len(s.Candidates) < 32; k++ {
					d := time.Duration(k) * 24 * time.Hour
					s.Candidates = append(s.Candidates, RunWindowCandidate{stamp(start.Add(d)), stamp(end.Add(d)), k})
				}
			}
		}
		if independent {
			s.Required = true
		}
		choice := choices[change.Run]
		if independent {
			if choice.Run == "" {
				choice = RunWindowChoice{Run: change.Run, Start: stamp(lo), End: stamp(hi)}
			}
			var customErr error
			choice, customErr = normalizeCropWindow(choice)
			if customErr != nil {
				s.Error = customErr.Error()
			}
		}
		if c.Mode == "combine" && c.CombineRange == "custom" {
			choice = RunWindowChoice{}
		}
		s.Confirmed = choice.Confirmed
		if choice.Confirmed && s.Error == "" {
			var err error
			start, err = mergeDateTime(choice.Start)
			if err == nil {
				end, err = mergeDateTime(choice.End)
			}
			s.Start, s.End = choice.Start, choice.End
			if err != nil {
				s.Error = "请填写完整的源Run起止日期时间"
			} else if !end.After(start) {
				s.Error = "源Run裁切结束必须晚于开始"
			} else if start.Before(lo) || end.After(hi) {
				s.Error = "所选源时段超出当前Run可用范围"
			}
		} else if s.Required {
			if independent {
				s.Error = "请明确确认该Run的自定义裁切起止时间"
			} else {
				s.Error = fmt.Sprintf("源跨度%.12g h，比共同窗%.12g h多%.12g h（至少24h）；请明确选择并确认该Run的源起止时间", s.Available.Hours, w.Selected.Hours, s.ExtraHours)
			}
		}
		final := base
		if s.Error == "" && choice.Confirmed && c.CombineRange == "overlap" {
			if math.Abs(end.Sub(start).Hours()-w.Selected.Hours) > 1e-8 {
				s.Error = fmt.Sprintf("重叠模式的源时段必须恰好为共同窗%.12g h", w.Selected.Hours)
			} else {
				extra := mustTime(w.Selected.Start).Sub(start.Add(base))
				if c.Alignment == "clock" && math.Abs(math.Remainder(extra.Hours(), 24)) > 1e-7 {
					s.Error = "按钟表时刻对齐时请选择相同钟表起止的日期窗口；任意钟表时刻请改用起点归零或自定义裁切"
				} else if c.Alignment == "absolute" && extra != 0 {
					s.Error = "保留原始日期时不能平移到另一天；请选择共同日期窗口或改用钟表/起点对齐"
				} else {
					final += extra
				}
			}
		}
		if s.Error == "" && independent {
			switch c.Alignment {
			case "clock":
				final += day(anchor).Sub(day(start.Add(base)))
			case "elapsed":
				final += anchor.Sub(start.Add(base))
			}
		}
		if s.Error == "" && end.Before(start) {
			s.Error = "该Run在自定义共同范围中没有记录"
		}
		if s.Error == "" {
			s.Valid = true
			s.Start, s.End = stamp(start), stamp(end)
			s.AlignedStart, s.AlignedEnd = stamp(start.Add(final)), stamp(end.Add(final))
			change.SelectedSourceStart, change.SelectedSourceEnd = s.Start, s.End
			change.SelectedAlignedStart, change.SelectedAlignedEnd = s.AlignedStart, s.AlignedEnd
			change.AdditionalShiftHours = (final - base).Hours()
			change.ShiftHours = final.Hours()
			change.AlignedStart, change.AlignedEnd = stamp(lo.Add(final)), stamp(hi.Add(final))
			if final != base && math.Abs(math.Remainder(final.Hours(), 24)) > 1e-7 {
				p.Warnings = append(p.Warnings, change.Run+"按所选源窗口发生非整天平移；明暗统计仍采用原始时刻")
			}
			resolved[change.Run] = resolvedRunSelection{start, end, base, final}
		} else {
			failures = append(failures, change.Run+"："+s.Error)
		}
		w.RunSelections = append(w.RunSelections, s)
	}
	if len(failures) > 0 {
		return resolved, fmt.Errorf("%s", strings.Join(failures, "；"))
	}
	return resolved, nil
}
