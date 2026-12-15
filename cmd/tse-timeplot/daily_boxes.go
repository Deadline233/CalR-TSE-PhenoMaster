package main

import (
	"fmt"
	"math"
	"time"
)

type BoxDayWindow struct {
	Day                int
	Start, End         float64
	StartTime, EndTime string
	DurationHours      float64
	Complete           bool
	HasRecords         bool
}
type BoxDaysInfo struct {
	Reference  string
	Windows    []BoxDayWindow
	AllWindows []BoxDayWindow
}

func validateBoxDays(r BoxRequest) error {
	if !finite(r.DayOrigin) || r.DayOrigin < 0 || r.DayOrigin >= r.Config.End {
		return fmt.Errorf("第1天起点必须是分析结束前的非负小时数")
	}
	if r.FirstDay < 0 || r.LastDay < 0 || (r.FirstDay > 0 && r.LastDay > 0 && r.LastDay < r.FirstDay) {
		return fmt.Errorf("请选择有效的开始天和结束天（从第1天起计）")
	}

	return nil
}
func boxDaysForRows(d *Dataset, c Config, r BoxRequest, rows []alignedRecord, ref time.Time) (BoxDaysInfo, error) {
	if e := validateBoxDays(r); e != nil {
		return BoxDaysInfo{}, e
	}
	info := BoxDaysInfo{Reference: stamp(ref)}
	intervals := map[string]float64{}
	for _, run := range d.Runs {
		intervals[run.ID] = run.Interval / 60
	}
	present := map[int]bool{}
	coverageEnd := math.Inf(-1)
	for _, row := range rows {
		if row.X < r.DayOrigin {
			continue
		}
		day := int(math.Floor((row.X-r.DayOrigin)/24+1e-10)) + 1
		present[day] = true
		step := intervals[row.Run]
		if !finite(step) || step <= 0 {
			step = c.BinMinutes / 60
		}
		coverageEnd = math.Max(coverageEnd, row.X+step)
	}
	coverageEnd = math.Min(c.End, coverageEnd)
	lastDay := 0
	for day := range present {
		if day > lastDay {
			lastDay = day
		}
	}
	firstDay := int(math.Floor((math.Max(c.Start, r.DayOrigin)-r.DayOrigin)/24+1e-10)) + 1
	for day := firstDay; day <= lastDay; day++ {
		base := r.DayOrigin + float64(day-1)*24
		start, end := math.Max(base, c.Start), math.Min(base+24, coverageEnd)
		if end <= start+1e-9 {
			continue
		}
		w := BoxDayWindow{Day: day, Start: start, End: end, StartTime: stamp(ref.Add(time.Duration(start * float64(time.Hour)))), EndTime: stamp(ref.Add(time.Duration(end * float64(time.Hour)))), DurationHours: end - start, Complete: math.Abs((end-start)-24) < 1e-7, HasRecords: present[day]}
		info.AllWindows = append(info.AllWindows, w)
		if (r.FirstDay == 0 || day >= r.FirstDay) && (r.LastDay == 0 || day <= r.LastDay) && (w.Complete || r.IncludePartial) {
			info.Windows = append(info.Windows, w)
		}
	}
	return info, nil
}
func getBoxDays(d *Dataset, r BoxRequest) (BoxDaysInfo, error) {
	if d == nil || len(d.Records) == 0 {
		return BoxDaysInfo{}, fmt.Errorf("请先读取实验数据")
	}
	c := r.Config
	c.MissingMode = "preserve"
	c.MaxGapBins = 0
	c.PlotMode = "group"
	c.ShowIndividual = false
	c.AnimalCurves = nil
	if d.Plan != nil {
		c.Align = "absolute"
		c.Offsets = map[string]float64{}
	}
	if e := c.validate(); e != nil {
		return BoxDaysInfo{}, e
	}
	rows, ref, _ := alignData(d, c)
	return boxDaysForRows(d, c, r, rows, ref)
}
func meansForBoxDay(a *Analysis, w BoxDayWindow) []SubjectMean {
	all, light, dark := map[string][]float64{}, map[string][]float64{}, map[string][]float64{}
	for _, r := range a.Readings {
		if r.X < w.Start || r.X >= w.End || !r.Good[a.Config.Metric] {
			continue
		}
		value, ok := r.Values[a.Config.Metric]
		if !ok || !finite(value) {
			continue
		}
		all[r.Subject] = append(all[r.Subject], value)
		if lightAt(sourceTime(r.Record), a.Config) {
			light[r.Subject] = append(light[r.Subject], value)
		} else {
			dark[r.Subject] = append(dark[r.Subject], value)
		}
	}
	out := []SubjectMean{}
	for _, s := range a.Means {
		if len(all[s.ID]) == 0 {
			continue
		}
		s.N = len(all[s.ID])
		s.Overall = ptr(mean(all[s.ID]))
		s.Light = ptr(mean(light[s.ID]))
		s.Dark = ptr(mean(dark[s.ID]))
		out = append(out, s)
	}
	return out
}
func adjustDailyBoxP(report *BoxReport) { adjustBoxP(report) }

func boxWindowFields(w *BoxDayWindow) []string {
	if w == nil {
		return []string{"", "", "", "", "", "", "", ""}
	}
	return []string{fmt.Sprint(w.Day), fmt.Sprint(w.Start), fmt.Sprint(w.End), w.StartTime, w.EndTime, fmt.Sprint(w.DurationHours), fmt.Sprint(w.Complete), fmt.Sprint(w.HasRecords)}
}
