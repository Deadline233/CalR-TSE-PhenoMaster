package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type alignedRecord struct {
	Record
	Group   int
	X       float64
	Aligned time.Time
	Good    map[string]bool
}
type phaseKey struct {
	Group  int
	Light  bool
	Metric string
}
type bounds struct{ Low, High float64 }
type accumulator struct {
	Sum float64
	N   int
}

func (a *accumulator) add(v float64) { a.Sum += v; a.N++ }

func alignData(ds *Dataset, c Config) ([]alignedRecord, time.Time, []string) {
	starts := timePlotRunStarts(ds)
	refDay := day(ds.Records[0].Time)
	anchor := ds.Records[0].Time
	for _, t := range starts {
		if day(t).Before(refDay) {
			refDay = day(t)
		}
		if t.Before(anchor) {
			anchor = t
		}
	}
	offsets := map[string]time.Duration{}
	var warnings []string
	var firstClock *int
	for run, t := range starts {
		s := time.Duration(c.Offsets[run] * float64(time.Hour))
		if c.Align == "clock" {
			s += refDay.Sub(day(t))
		}
		if c.Align == "elapsed" {
			// Keep the reference run's clock phase even when every run starts at x=0.
			s += anchor.Sub(t)
		}
		if math.Abs(math.Remainder(c.Offsets[run], 24)) > 1e-8 {
			warnings = append(warnings, "附加时间偏移改变了光周期相位；明暗阴影参考对齐后的共同时间轴，明暗期统计仍按原始记录时刻计算")
		}
		offsets[run] = s
		clock := t.Hour()*60 + t.Minute()
		if firstClock == nil {
			v := clock
			firstClock = &v
		} else if *firstClock != clock && c.Align == "elapsed" {
			warnings = append(warnings, "不同run的起始钟表时刻不同；按各run起点归零会改变光周期相位，阴影仅参考共同时间轴")
		}
	}
	var reference time.Time
	for run, start := range starts {
		t := start.Add(offsets[run])
		if reference.IsZero() || t.Before(reference) {
			reference = t
		}
	}
	assignments := map[string]Assignment{}
	for _, s := range ds.Subjects {
		assignments[s.ID] = Assignment{ID: s.ID, Group: s.Group, Mass: s.Mass}
	}
	for _, a := range c.Assignments {
		assignments[a.ID] = a
	}
	rows := make([]alignedRecord, 0, len(ds.Records))
	previous := map[string]map[string]float64{}
	intakeModes := sourceIntakeModes(ds, c.IntakeMode)
	for _, r := range ds.Records {
		a, ok := assignments[r.Subject]
		if !ok || a.Group < 0 {
			continue
		}
		t := r.Time.Add(offsets[r.Run])
		x := t.Sub(reference).Hours()
		vals := intervalRecordValues(r, intakeModes, previous)
		if x < c.Start || x >= c.End {
			continue
		}
		r.Values = vals
		good := map[string]bool{}
		for k, v := range vals {
			good[k] = finite(v)
		}
		if ds.FilterData != nil {
			mask := ds.FilterData.Good[filterRecordKey(r)]
			for k := range good {
				good[k] = good[k] && mask[k]
			}
		}
		rows = append(rows, alignedRecord{Record: r, Group: a.Group, X: x, Aligned: t, Good: good})
	}
	return rows, reference, warnings
}
func analyse(ds *Dataset, c Config) (*Analysis, error) {
	if ds == nil || len(ds.Records) == 0 {
		return nil, fmt.Errorf("请先导入TSE CSV文件")
	}
	if timePlotAbsolute(ds) {
		c.Align = "absolute"
		c.Offsets = map[string]float64{}
	}
	if e := c.validate(); e != nil {
		return nil, e
	}
	if ds.FilterData == nil {
		if fixed := restoredTimePlotFilter(ds, c); fixed != nil {
			copy := *ds
			copy.FilterData = fixed
			ds = &copy
		}
	}
	if c.MissingMode == "" {
		c.MissingMode = "linear"
	}
	if e := resolveAnimalCurves(ds, &c); e != nil {
		return nil, e
	}
	okMetric := false
	for _, m := range ds.Metrics {
		if m.Key == c.Metric {
			okMetric = true
		}
	}
	if !okMetric {
		return nil, fmt.Errorf("输入文件没有所选指标 %s", c.Metric)
	}
	rows, ref, warnings := alignData(ds, c)
	if len(rows) == 0 {
		return nil, fmt.Errorf("分析时窗内没有已分组的记录，请检查分组与时间范围")
	}
	a := &Analysis{TimePlotAxis: true, FontInfo: fontMetadata(c.FontFamily), Config: c, Reference: stamp(ref), Warnings: append(append([]string{}, ds.Warnings...), warnings...), Summary: map[string]int{}}
	if c.FilterRERRange && ds.FilterData == nil {
		hasRER := false
		for _, m := range ds.Metrics {
			if m.Key == "rer" {
				hasRER = true
				break
			}
		}
		if !hasRER {
			return nil, fmt.Errorf("没有可用RER数据，无法执行0.5–1.3整行筛除；请补充RER或关闭此选项")
		}
		missing := 0
		for i := range rows {
			r := &rows[i]
			v, ok := r.Values["rer"]
			if !ok || !finite(v) {
				missing++
				continue
			}
			if v >= rerRangeLower && v <= rerRangeUpper {
				continue
			}
			a.ExcludedTimepoints = append(a.ExcludedTimepoints, ExcludedTimepoint{
				Subject: r.Subject, Run: r.Run, Time: stamp(sourceTime(r.Record)),
				RER: v, Rule: "rer_range", TriggerMetrics: []string{"rer"},
			})
			keys := make([]string, 0, len(r.Values))
			for k := range r.Values {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				r.Good[k] = false
				var lo, hi *float64
				if k == "rer" {
					lo, hi = ptr(rerRangeLower), ptr(rerRangeUpper)
				}
				reason := fmt.Sprintf("RER outside [0.5, 1.3] (RER=%g); all metrics at this animal/time", v)
				a.Excluded = append(a.Excluded, Exclusion{r.Subject, r.Run, stamp(sourceTime(r.Record)), k, reason, r.Values[k], lo, hi})
			}
		}
		a.Summary["RERRangeMissingRows"] = missing
		a.Warnings = append(a.Warnings, fmt.Sprintf("已启用RER范围整行筛除：RER<0.5或>1.3，剔除%d条同鼠同时间记录的全部指标；保留边界值；随后才计算可选±3SD", len(a.ExcludedTimepoints)))
		if missing > 0 {
			a.Warnings = append(a.Warnings, fmt.Sprintf("时窗内%d条记录缺失RER；缺失不等于超界，本范围规则不自动整行剔除这些记录", missing))
		}
	}
	if c.RemoveOutliers && ds.FilterData == nil {
		collected := map[phaseKey][]float64{}
		keys := []string{c.Metric}
		if isGas(c.Metric) {
			keys = []string{"rer", "vo2", "vco2", "ee"}
		}
		if c.AllMetricsQC {
			keys = []string{"rer", "vo2", "vco2", "ee"}
			for _, m := range ds.Metrics {
				if !isGas(m.Key) {
					keys = append(keys, m.Key)
				}
			}
		}
		for _, r := range rows {
			for _, k := range keys {
				if v, ok := r.Values[k]; ok && r.Good[k] {
					pk := phaseKey{r.Group, lightAt(sourceTime(r.Record), c), k}
					collected[pk] = append(collected[pk], v)
				}
			}
		}
		cuts := map[phaseKey]bounds{}
		for pk, v := range collected {
			if len(v) >= 3 {
				m, s := mean(v), sd(v)
				if s > 0 {
					cuts[pk] = bounds{m - 3*s, m + 3*s}
				}
			}
		}
		a.FilterCuts = cuts
		rejected := 0
		for i := range rows {
			r := &rows[i]
			light := lightAt(sourceTime(r.Record), c)
			var triggers []string
			for _, k := range keys {
				v, has := r.Values[k]
				cut, valid := cuts[phaseKey{r.Group, light, k}]
				if has && r.Good[k] && valid && (v < cut.Low || v > cut.High) {
					r.Good[k] = false
					a.Excluded = append(a.Excluded, Exclusion{r.Subject, r.Run, stamp(sourceTime(r.Record)), k, "group/photoperiod > 3 SD", v, ptr(cut.Low), ptr(cut.High)})
					triggers = append(triggers, k)
				}
			}
			if len(triggers) == 0 {
				continue
			}
			rejected++
			at := stamp(sourceTime(r.Record))
			a.ExcludedTimepoints = append(a.ExcludedTimepoints, ExcludedTimepoint{
				Subject: r.Subject, Run: r.Run, Time: at, Rule: "three_sd", TriggerMetrics: triggers,
			})
			var retained []string
			for k, good := range r.Good {
				if good {
					retained = append(retained, k)
				}
			}
			sort.Strings(retained)
			reason := "whole-row 3 SD exclusion; trigger: " + strings.Join(triggers, ", ")
			for _, k := range retained {
				r.Good[k] = false
				a.Excluded = append(a.Excluded, Exclusion{r.Subject, r.Run, at, k, reason, r.Values[k], nil, nil})
			}
		}
		a.Warnings = append(a.Warnings, fmt.Sprintf("按组和明暗期的±3SD筛除整行：任一受检指标越界，删除同鼠同时间记录的全部指标。本次删除%d行。", rejected))
	}
	a.DataSource = ds.DataSource
	if ds.FilterData != nil {
		a.Excluded = append([]Exclusion(nil), ds.FilterData.Excluded...)
		a.ExcludedTimepoints = append([]ExcludedTimepoint(nil), ds.FilterData.ExcludedTimepoints...)
		a.Warnings = append(a.Warnings, dataSourceNote(ds.DataSource))
	}
	a.Readings = rows
	nbin := int(math.Ceil((c.End-c.Start)*60/c.BinMinutes - 1e-9))
	cells := map[string]map[int]*accumulator{}
	cellSources := map[string]map[int]uint64{}
	groupSources := [2][]uint64{make([]uint64, nbin), make([]uint64, nbin)}
	runBits := map[string]uint64{}
	vals := map[string][]float64{}
	lvals := map[string][]float64{}
	dvals := map[string][]float64{}
	groupOf := map[string]int{}
	for _, r := range rows {
		groupOf[r.Subject] = r.Group
		v, exists := r.Values[c.Metric]
		if !exists || !r.Good[c.Metric] {
			continue
		}
		b := int(math.Floor((r.X-c.Start)*60/c.BinMinutes + 1e-8))
		if b < 0 || b >= nbin {
			continue
		}
		if cells[r.Subject] == nil {
			cells[r.Subject] = map[int]*accumulator{}
		}
		if cells[r.Subject][b] == nil {
			cells[r.Subject][b] = &accumulator{}
		}
		cells[r.Subject][b].add(v)
		bit := runBits[r.Run]
		if bit == 0 && len(runBits) < 64 {
			bit = uint64(1) << uint(len(runBits))
			runBits[r.Run] = bit
		}
		if cellSources[r.Subject] == nil {
			cellSources[r.Subject] = map[int]uint64{}
		}
		cellSources[r.Subject][b] |= bit
		groupSources[r.Group][b] |= bit
		vals[r.Subject] = append(vals[r.Subject], v)
		if lightAt(sourceTime(r.Record), c) {
			lvals[r.Subject] = append(lvals[r.Subject], v)
		} else {
			dvals[r.Subject] = append(dvals[r.Subject], v)
		}
	}
	if len(vals) == 0 {
		if c.FilterRERRange {
			return nil, fmt.Errorf("应用RER 0.5–1.3整行筛除后，所选指标在时窗内没有有效读数；请核查时窗或关闭此选项")
		}
		return nil, fmt.Errorf("所选指标在时窗内没有有效读数")
	}
	masses := map[string]float64{}
	for _, s := range ds.Subjects {
		masses[s.ID] = s.Mass
	}
	for _, s := range c.Assignments {
		masses[s.ID] = s.Mass
	}
	ids := make([]string, 0, len(vals))
	for id := range vals {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	runOf := map[string]string{}
	for _, s := range ds.Subjects {
		runOf[s.ID] = s.Run
	}
	var counts [2]int
	for _, id := range ids {
		g := groupOf[id]
		counts[g]++
		a.Means = append(a.Means, SubjectMean{id, runOf[id], g, masses[id], len(vals[id]), ptr(mean(vals[id])), ptr(mean(lvals[id])), ptr(mean(dvals[id]))})
	}
	if c.usesAnimalCurves() {
		for _, selected := range c.AnimalCurves {
			pts := make([]Point, nbin)
			sources := make([]uint64, nbin)
			for b := 0; b < nbin; b++ {
				p := Point{X: c.Start + (float64(b)+0.5)*c.BinMinutes/60}
				if cell := cells[selected.ID][b]; cell != nil {
					p.Mean = ptr(cell.Sum / float64(cell.N))
					p.N = 1
				}
				pts[b] = p
				sources[b] = cellSources[selected.ID][b]
			}
			ind := Individual{ID: selected.ID, Color: selected.Color, Group: groupOf[selected.ID], Raw: pts, Points: a.smoothPlot(pts, sources, runBits, "individual", selected.ID, groupOf[selected.ID], true)}
			if !hasPoints(ind.Points) {
				a.Warnings = append(a.Warnings, fmt.Sprintf("所选动物%s在当前指标/时窗/QC及滚动设置下没有完整有效窗口，未绘制其曲线；可减小滚动点数或调整时窗", selected.ID))
				continue
			}
			a.Individuals = append(a.Individuals, ind)
		}
	}
	for g := 0; g < 2; g++ {
		ser := Series{Group: g, Name: c.GroupNames[g], Color: c.Colors[g], N: counts[g]}
		for b := 0; b < nbin; b++ {
			var ys []float64
			for _, id := range ids {
				if groupOf[id] == g {
					if cell := cells[id][b]; cell != nil {
						ys = append(ys, cell.Sum/float64(cell.N))
					}
				}
			}
			p := Point{X: c.Start + (float64(b)+0.5)*c.BinMinutes/60, N: len(ys)}
			if len(ys) > 0 {
				p.Mean = ptr(mean(ys))
				if len(ys) > 1 {
					p.SEM = ptr(sd(ys) / math.Sqrt(float64(len(ys))))
				}
			}
			ser.Raw = append(ser.Raw, p)
		}
		ser.Points = a.smoothPlot(ser.Raw, groupSources[g], runBits, "group", "", g, c.PlotMode != "individual")
		a.Series = append(a.Series, ser)
	}
	hasCurve := false
	if c.PlotMode == "individual" {
		hasCurve = len(a.Individuals) > 0
	} else {
		for _, s := range a.Series {
			if hasPoints(s.Points) {
				hasCurve = true
			}
		}
	}
	if !hasCurve {
		return nil, fmt.Errorf("没有可绘制的完整滚动窗口：请减小滚动点数、调整分箱或短缺失阈值；长缺失和边界不外推")
	}
	if counts[0] == 0 || counts[1] == 0 {
		a.Warnings = append(a.Warnings, "至少一组没有有效动物；当前仅绘制有数据的一组，不提供两组检验")
	}
	if len(ds.Runs) > 1 {
		a.Warnings = append(a.Warnings, "跨批次合并仅对齐时间；内置组间检验未调整批次，批次与组别混杂时不能解释为独立处理效应")
	}
	if c.Metric == "feed" || c.Metric == "drink" {
		a.Warnings = append(a.Warnings, "摄食/饮水按所选每间隔增量或累计差分解释；不同run采样间隔不一致时，不宜直接比较每间隔量")
	}
	if c.Rolling > 1 {
		a.Warnings = append(a.Warnings, "滚动只用于绘图；先按所选策略补有两端观测的短缺口，再计算1–12点均值。长缺口、跨源Run和边界不外推；统计不使用补点。")
	}
	if a.Summary["InterpolatedPlotBins"] > 0 {
		a.Warnings = append(a.Warnings, fmt.Sprintf("显示曲线补了%d个短缺失分箱；也可能包括QC后形成的空箱，仅用于展示，原始读数、剔除名单、每鼠均值和P值均未加入补点。", a.Summary["InterpolatedPlotBins"]))
	}
	for _, period := range []string{"Overall", "Light", "Dark"} {
		a.Stats = append(a.Stats, compareMeans(a.Means, period, metricFor(c.Metric).MassDependent))
	}
	a.Summary["AnimalsA"] = counts[0]
	a.Summary["AnimalsB"] = counts[1]
	a.Summary["RawRowsInWindow"] = len(rows)
	a.Summary["ExcludedMetricEntries"] = len(a.Excluded)
	a.Summary["RERRangeExcludedRows"] = 0
	a.Summary["ThreeSDExcludedRows"] = 0
	for _, excluded := range a.ExcludedTimepoints {
		if excluded.Rule == "rer_range" {
			a.Summary["RERRangeExcludedRows"]++
		} else if excluded.Rule == "three_sd" {
			a.Summary["ThreeSDExcludedRows"]++
		}
	}
	a.Summary["RowsAfterRERRange"] = len(rows) - a.Summary["RERRangeExcludedRows"]
	a.Summary["Runs"] = len(ds.Runs)
	a.Summary["PlottedAnimals"] = len(a.Individuals)
	a.MinY, a.MaxY = yRange(a)
	if e := fitAnimalLabels(a); e != nil {
		return nil, e
	}
	a.SVG = renderSVG(a)
	return a, nil
}
func isGas(k string) bool { return k == "rer" || k == "vo2" || k == "vco2" || k == "ee" }
func rolling(p []Point, m int, mode string) []Point {
	if m == 1 {
		return append([]Point(nil), p...)
	}
	var out []Point
	// Complete fixed-time windows after optional bounded interpolation. Any
	// remaining missing bin invalidates its window; never zero-pad boundaries.
	for i := 0; i+m <= len(p); i++ {
		q := Point{N: math.MaxInt}
		sum, se, x := 0., 0., 0.
		good, hasSEM := true, true
		for j := i; j < i+m; j++ {
			r := p[j]
			q.ImputedBins += r.ImputedBins
			x += r.X
			if r.Mean == nil {
				good = false
			} else {
				sum += *r.Mean
			}
			if r.SEM == nil {
				hasSEM = false
			} else {
				se += *r.SEM
			}
			if r.N < q.N {
				q.N = r.N
			}
		}
		q.X = x / float64(m)
		if mode == "trailing" {
			q.X = p[i+m-1].X
		}
		if good {
			q.Mean = ptr(sum / float64(m))
			if hasSEM {
				q.SEM = ptr(se / float64(m))
			}
		}
		out = append(out, q)
	}
	return out
}
func yRange(a *Analysis) (float64, float64) {
	lo, hi := math.Inf(1), math.Inf(-1)
	if a.Config.PlotMode != "individual" {
		for _, s := range a.Series {
			for _, p := range s.Points {
				if p.Mean != nil {
					l, h := *p.Mean, *p.Mean
					if a.Config.ShowSEM && p.SEM != nil {
						l -= *p.SEM
						h += *p.SEM
					}
					lo = math.Min(lo, l)
					hi = math.Max(hi, h)
				}
			}
		}
	}
	if a.Config.usesAnimalCurves() {
		for _, s := range a.Individuals {
			for _, p := range s.Points {
				if p.Mean != nil {
					lo = math.Min(lo, *p.Mean)
					hi = math.Max(hi, *p.Mean)
				}
			}
		}
	}
	if !finite(lo) || !finite(hi) {
		lo, hi = 0, 1
	}
	pad := (hi - lo) * 0.12
	if hi-lo <= math.Max(1, math.Max(math.Abs(lo), math.Abs(hi)))*1e-12 {
		pad = math.Max(0.05, math.Abs(lo)*0.1)
	}
	lo -= pad
	hi += pad
	if a.Config.YMin != nil {
		lo = *a.Config.YMin
	}
	if a.Config.YMax != nil {
		hi = *a.Config.YMax
	}
	if hi <= lo {
		hi = lo + 1
	}
	return lo, hi
}
