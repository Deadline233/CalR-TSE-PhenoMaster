package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type QCDietValue struct {
	ID       string
	KcalPerG float64
}
type QCMassValue struct {
	ID        string
	DeltaMass float64
}
type QCImportMeta struct{ Kind, Name, SHA256 string }
type QCRequest struct {
	UseRawData                          bool
	FilterSnapshotID                    string
	Config                              Config
	DietKcalPerG                        float64
	DietBySubject                       []QCDietValue
	EndpointN                           int
	EndpointMode                        string
	UseManualMass                       bool
	ManualMassChanges                   []QCMassValue
	MinCoveragePercent, MaxGapMinutes   float64
	ShowLabels, ShowReferences, ShowFit bool
	DetailID, GraphKey                  string
	Imports                             []QCImportMeta
}
type QCSubject struct {
	ID, Run                                                      string
	Group                                                        int
	KcalPerG                                                     float64
	MassSource                                                   string
	StartTime, EndTime                                           string
	StartHour, EndHour, SpanHours                                float64
	MassStart, MassEnd, DeltaMass                                *float64
	EndpointNUsed, MassRecords, MassUpdates, UniqueMass          int
	StartMeanFrom, StartMeanTo, EndMeanFrom, EndMeanTo           string
	LastMassChangeTime                                           string
	LastMassHeldHours                                            float64
	MatchedFoodG, EnergyIntake, EnergyExpenditure, EnergyBalance *float64
	ValidFoodG                                                   float64
	CoveredHours, CoveragePercent                                float64
	Intervals, ValidIntervals                                    int
	Plottable                                                    bool
	Diagnosis                                                    string
	Notes                                                        []string
}
type QCInterval struct {
	ID, Run, StartTime, EndTime                                     string
	StartHour, EndHour, Hours                                       float64
	FoodG, EEStart, EEEnd, IntakeKcal, ExpenditureKcal, BalanceKcal *float64
	Included                                                        bool
	Reason                                                          string
	CumulativeIntake, CumulativeExpenditure, CumulativeBalance      float64
}
type QCFit struct {
	N                    int
	Slope, Intercept, R2 *float64
}
type QCGraph struct {
	Key, Label, SVG string
	Chart           *Analysis `json:"-"`
}
type QCReport struct {
	FontInfo           map[string]interface{}
	DataSource         *DataSourceInfo
	Request            QCRequest
	Version, Reference string
	Subjects           []QCSubject
	Fit                QCFit
	Graphs             []QCGraph
	Warnings           []string
	Summary            map[string]int
	Intervals          []QCInterval `json:"-"`
}

func defaultQCRequest() QCRequest {
	return QCRequest{Config: defaultConfig(), EndpointN: 5, EndpointMode: "records", MinCoveragePercent: 95, ShowLabels: true, ShowReferences: true, ShowFit: true}
}
func normalizeQCConfig(c Config) Config {
	c.MissingMode = "preserve"
	c.MaxGapBins = 0
	c.PlotMode = "group"
	c.AnimalCurves = nil
	c.ShowIndividual = false
	c.Rolling = 1
	c.YMin = nil
	c.YMax = nil
	return c
}
func validateQC(r QCRequest) error {
	c := normalizeQCConfig(r.Config)
	if e := c.validate(); e != nil {
		return e
	}
	if r.EndpointN < 1 || r.EndpointN > 100 {
		return fmt.Errorf("端点平均数必须为1–100条")
	}
	if r.EndpointMode != "records" && r.EndpointMode != "updates" {
		return fmt.Errorf("请选择有效记录或数值更新段作为端点平均单位")
	}
	if !finite(r.DietKcalPerG) || r.DietKcalPerG < 0 {
		return fmt.Errorf("饲料热量必须是正数，单位kcal/g")
	}
	if !finite(r.MinCoveragePercent) || r.MinCoveragePercent < 0 || r.MinCoveragePercent > 100 {
		return fmt.Errorf("QC散点最低覆盖率必须在0–100%%之间")
	}
	if !finite(r.MaxGapMinutes) || r.MaxGapMinutes < 0 || r.MaxGapMinutes > 10080 {
		return fmt.Errorf("最长积分间隔应为0（自动）或不超过10080分钟")
	}
	seen := map[string]bool{}
	for _, v := range r.DietBySubject {
		if v.ID == "" || seen[v.ID] || !finite(v.KcalPerG) || v.KcalPerG <= 0 {
			return fmt.Errorf("分动物饲料热量有重复ID或无效值")
		}
		seen[v.ID] = true
	}
	seen = map[string]bool{}
	for _, v := range r.ManualMassChanges {
		if v.ID == "" || seen[v.ID] || !finite(v.DeltaMass) {
			return fmt.Errorf("人工体重变化有重复ID或无效值")
		}
		seen[v.ID] = true
	}
	return nil
}
func qcRecordKey(r Record) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.Subject, r.Run, stamp(r.Time), r.Row)
}
func qcMassValid(r alignedRecord, c Config) bool {
	if r.Good != nil && !r.Good["mass"] {
		return false
	}
	m, ok := r.Values["mass"]
	if !ok || !finite(m) || m <= 0 {
		return false
	}
	if c.FilterRERRange {
		if v, ok := r.Values["rer"]; ok && finite(v) && (v < rerRangeLower || v > rerRangeUpper) {
			return false
		}
	}
	return true
}
func qcEndpoint(s *QCSubject, rows []alignedRecord, r QCRequest) {
	var massRows, events []alignedRecord
	distinct := map[float64]bool{}
	for _, row := range rows {
		if !qcMassValid(row, r.Config) {
			continue
		}
		massRows = append(massRows, row)
		distinct[row.Values["mass"]] = true
		if len(events) == 0 || row.Values["mass"] != events[len(events)-1].Values["mass"] {
			events = append(events, row)
		}
	}
	s.MassRecords = len(massRows)
	s.MassUpdates = len(events)
	s.UniqueMass = len(distinct)
	s.MassSource = "instrument"
	if len(rows) > 0 {
		s.StartHour = rows[0].X
		s.EndHour = rows[len(rows)-1].X
		s.StartTime = stamp(rows[0].Aligned)
		s.EndTime = stamp(rows[len(rows)-1].Aligned)
	}
	if len(massRows) > 0 {
		first, last := massRows[0], massRows[len(massRows)-1]
		if !r.UseManualMass {
			s.StartHour = first.X
			s.EndHour = last.X
			s.StartTime = stamp(first.Aligned)
			s.EndTime = stamp(last.Aligned)
		}
		event := events[len(events)-1]
		s.LastMassChangeTime = stamp(event.Aligned)
		s.LastMassHeldHours = math.Max(0, last.X-event.X)
		if s.LastMassHeldHours > 0 {
			s.Notes = append(s.Notes, fmt.Sprintf("体重末值连续保持%.3fh；重复存储值不能证明每条均重新称量", s.LastMassHeldHours))
		}
	}
	s.SpanHours = s.EndHour - s.StartHour
	if r.UseManualMass {
		s.MassSource = "manual"
		for _, v := range r.ManualMassChanges {
			if v.ID == s.ID {
				s.DeltaMass = ptr(v.DeltaMass)
				break
			}
		}
		if s.DeltaMass == nil {
			s.Notes = append(s.Notes, "人工模式中缺少该动物的体重变化；不自动改用仪器值")
		}
		return
	}
	pool := massRows
	if r.EndpointMode == "updates" {
		pool = events
	}
	if len(pool) < 2 {
		s.Notes = append(s.Notes, "体重有效端点不足2个；静态分组体重不替代时序体重")
		return
	}
	n := r.EndpointN
	if n > len(pool)/2 {
		n = len(pool) / 2
		s.Notes = append(s.Notes, fmt.Sprintf("端点记录不足，首尾各用%d条，避免两端重复使用同条记录", n))
	}
	s.EndpointNUsed = n
	var start, end []float64
	for i := 0; i < n; i++ {
		start = append(start, pool[i].Values["mass"])
		end = append(end, pool[len(pool)-n+i].Values["mass"])
	}
	s.MassStart = ptr(mean(start))
	s.MassEnd = ptr(mean(end))
	if s.MassStart == nil || s.MassEnd == nil {
		s.Notes = append(s.Notes, "体重端点计算超出范围，请核对单位和原始值")
		return
	}
	s.DeltaMass = ptr(*s.MassEnd - *s.MassStart)
	s.StartMeanFrom = stamp(pool[0].Aligned)
	s.StartMeanTo = stamp(pool[n-1].Aligned)
	s.EndMeanFrom = stamp(pool[len(pool)-n].Aligned)
	s.EndMeanTo = stamp(pool[len(pool)-1].Aligned)
	if len(events) <= 1 {
		s.Notes = append(s.Notes, "所选时窗内体重数值未更新；请核对是否仅沿用了初始体重")
	}
	if r.EndpointMode == "records" && len(events) < len(massRows) {
		s.Notes = append(s.Notes, "端点按有效记录平均，包括重复值；不等同于独立称重事件")
	}
	if s.SpanHours > 0 && math.Max(pool[n-1].X-pool[0].X, pool[len(pool)-1].X-pool[len(pool)-n].X) > s.SpanHours*.1 {
		s.Notes = append(s.Notes, "端点平均跨越较长时段；可减少平均数或用人工称重文件复核")
	}
}
func makeQCReport(d *Dataset, r QCRequest) (*QCReport, error) {
	if d == nil || len(d.Records) == 0 {
		return nil, fmt.Errorf("请先导入TSE或CalR测量数据")
	}
	if e := validateQC(r); e != nil {
		return nil, e
	}
	r.Config = normalizeQCConfig(r.Config)
	if timePlotAbsolute(d) {
		r.Config.Align = "absolute"
		r.Config.Offsets = map[string]float64{}
	}
	c := r.Config
	// QC needs the end observation as a boundary of the final integration interval.
	inclusive := c
	inclusive.End = math.Nextafter(c.End, math.Inf(1))
	rows, ref, warnings := alignData(d, inclusive)
	if len(rows) == 0 {
		return nil, fmt.Errorf("QC时窗内没有已纳入动物的记录")
	}
	report := &QCReport{FontInfo: fontMetadata(c.FontFamily), DataSource: d.DataSource, Request: r, Version: Version, Reference: stamp(ref), Summary: map[string]int{}, Warnings: append(append([]string{}, d.Warnings...), warnings...)}
	known := map[string]bool{}
	for _, s := range d.Subjects {
		known[s.ID] = true
	}
	diet := map[string]float64{}
	for _, v := range r.DietBySubject {
		if !known[v.ID] {
			return nil, fmt.Errorf("饲料热量中的动物%s不属于当前数据集", v.ID)
		}
		diet[v.ID] = v.KcalPerG
	}
	for _, v := range r.ManualMassChanges {
		if !known[v.ID] {
			return nil, fmt.Errorf("人工体重中的动物%s不属于当前数据集", v.ID)
		}
	}
	byID := map[string][]alignedRecord{}
	for _, row := range rows {
		byID[row.Subject] = append(byID[row.Subject], row)
	}
	rawFeed := map[string]float64{}
	for _, row := range d.Records {
		if v, ok := row.Values["feed"]; ok {
			rawFeed[qcRecordKey(row)] = v
		}
	}
	masks := map[string]map[string]bool{"feed": {}, "ee": {}}
	for _, key := range []string{"feed", "ee"} {
		ac := inclusive
		ac.Metric = key
		a, e := analyse(d, ac)
		if e != nil {
			report.Warnings = append(report.Warnings, fmt.Sprintf("QC的%s没有可用分析值：%v", key, e))
			continue
		}
		report.Warnings = append(report.Warnings, a.Warnings...)
		for _, row := range a.Readings {
			masks[key][qcRecordKey(row.Record)] = row.Good[key]
		}
	}
	modes := sourceIntakeModes(d, c.IntakeMode)
	gaps := map[string]float64{}
	for _, run := range d.Runs {
		gaps[run.ID] = r.MaxGapMinutes
		if gaps[run.ID] == 0 {
			gaps[run.ID] = 3 * run.Interval
			if gaps[run.ID] <= 0 {
				gaps[run.ID] = 3 * c.BinMinutes
			}
		}
	}
	for _, template := range d.Subjects {
		rec := byID[template.ID]
		if len(rec) == 0 {
			continue
		}
		sort.SliceStable(rec, func(i, j int) bool { return rec[i].X < rec[j].X })
		density := diet[template.ID]
		if density == 0 {
			density = r.DietKcalPerG
		}
		if density <= 0 {
			return nil, fmt.Errorf("动物%s缺少饲料热量：请输入通用kcal/g或补全分动物值", template.ID)
		}
		s := QCSubject{ID: template.ID, Run: template.Run, Group: rec[0].Group, KcalPerG: density}
		qcEndpoint(&s, rec, r)
		if density > 10 {
			s.Notes = append(s.Notes, "饲料热量大于10 kcal/g，请核对是否误填了kJ/g或其他单位")
		}
		cumI, cumE, cumFood := 0., 0., 0.
		for i := 1; i < len(rec); i++ {
			before, now := rec[i-1], rec[i]
			if before.X < s.StartHour-1e-10 || now.X > s.EndHour+1e-10 {
				continue
			}
			q := QCInterval{ID: s.ID, Run: now.Run, StartTime: stamp(before.Aligned), EndTime: stamp(now.Aligned), StartHour: before.X, EndHour: now.X, Hours: now.X - before.X}
			if v, ok := now.Values["feed"]; ok {
				q.FoodG = ptr(v)
			}
			if v, ok := before.Values["ee"]; ok {
				q.EEStart = ptr(v)
			}
			if v, ok := now.Values["ee"]; ok {
				q.EEEnd = ptr(v)
			}
			var reasons []string
			if before.Run != now.Run {
				reasons = append(reasons, "源Run边界，不跨文件积分")
			}
			if now.FilterGapBefore {
				reasons = append(reasons, "清洗文件标记的已删除时点，不跨缺失积分")
			}
			if q.Hours <= 0 {
				reasons = append(reasons, "非正时间间隔")
			} else if q.Hours*60 > gaps[now.Run]+1e-7 {
				reasons = append(reasons, "时间缺口超过最长积分间隔")
			}
			foodValid := q.FoodG != nil && *q.FoodG >= 0 && masks["feed"][qcRecordKey(now.Record)]
			// Generated cumulative exports carry the exact interval increment.
			// A blank previous counter must not discard this known increment.
			_, companionIncrement := now.IntakeIntervals["feed"]
			if modes[now.Run]["feed"] == "cumulative" && !companionIncrement {
				pv, po := rawFeed[qcRecordKey(before.Record)]
				nv, no := rawFeed[qcRecordKey(now.Record)]
				if !po || !no || !finite(pv) || !finite(nv) || nv < pv {
					foodValid = false
				}
			}
			if foodValid && before.Run == now.Run {
				s.ValidFoodG += *q.FoodG
			}
			if !foodValid {
				reasons = append(reasons, "摄食增量缺失、负值、计数器重置或QC未通过")
			}
			eeValid := q.EEStart != nil && q.EEEnd != nil && *q.EEStart >= 0 && *q.EEEnd >= 0 && masks["ee"][qcRecordKey(before.Record)] && masks["ee"][qcRecordKey(now.Record)]
			if !eeValid {
				reasons = append(reasons, "EE端点缺失、负值或QC未通过")
			}
			s.Intervals++
			if len(reasons) == 0 {
				intake := *q.FoodG * density
				expenditure := (*q.EEStart*.5 + *q.EEEnd*.5) * q.Hours
				if !finite(intake) || !finite(expenditure) || !finite(cumI+intake) || !finite(cumE+expenditure) || !finite(cumI+intake-cumE-expenditure) {
					return nil, fmt.Errorf("动物%s的能量数值超出范围，请核对热量与原始单位", s.ID)
				}
				q.Included = true
				q.IntakeKcal = ptr(intake)
				q.ExpenditureKcal = ptr(expenditure)
				q.BalanceKcal = ptr(*q.IntakeKcal - *q.ExpenditureKcal)
				cumFood += *q.FoodG
				cumI += *q.IntakeKcal
				cumE += *q.ExpenditureKcal
				s.CoveredHours += q.Hours
				s.ValidIntervals++
			}
			q.Reason = strings.Join(reasons, "；")
			q.CumulativeIntake = cumI
			q.CumulativeExpenditure = cumE
			q.CumulativeBalance = cumI - cumE
			report.Intervals = append(report.Intervals, q)
		}
		if s.ValidIntervals > 0 {
			s.MatchedFoodG = ptr(cumFood)
			s.EnergyIntake = ptr(cumI)
			s.EnergyExpenditure = ptr(cumE)
			s.EnergyBalance = ptr(cumI - cumE)
		}
		if s.SpanHours > 0 {
			s.CoveragePercent = math.Min(100, 100*s.CoveredHours/s.SpanHours)
		}
		s.Plottable = s.DeltaMass != nil && s.EnergyBalance != nil && s.SpanHours > 0 && s.CoveragePercent+1e-7 >= r.MinCoveragePercent
		switch {
		case s.DeltaMass == nil:
			s.Diagnosis = "缺少可用体重变化"
		case s.EnergyBalance == nil:
			s.Diagnosis = "缺少共同有效能量区间"
		case !s.Plottable:
			s.Diagnosis = "共同有效覆盖率不足，仅表中保留"
		case math.Abs(*s.DeltaMass) < 1e-10:
			s.Diagnosis = "体重无净变化，核查称重与能量记录"
		case *s.DeltaMass**s.EnergyBalance < 0:
			s.Diagnosis = "方向不一致，需核查"
		default:
			s.Diagnosis = "方向同向或能量差接近零"
		}
		if s.CoveragePercent < 100-1e-7 {
			s.Notes = append(s.Notes, "能量总量仅覆盖共同有效时段，不外推至缺失时段；体重变化跨整个体重端点范围")
		}
		if r.Config.IntakeMode == "interval" {
			s.Notes = append(s.Notes, "按每间隔增量解释摄食；请确认不是累计通道")
		}
		report.Subjects = append(report.Subjects, s)
		report.Summary["Animals"]++
		if s.Plottable {
			report.Summary["Plotted"]++
		} else {
			report.Summary["NotPlotted"]++
		}
		if s.Diagnosis == "方向不一致，需核查" {
			report.Summary["DirectionMismatch"]++
		}
	}
	if len(report.Subjects) == 0 {
		return nil, fmt.Errorf("没有可做QC的已纳入动物")
	}
	report.Fit = qcFit(report.Subjects)
	xlo, xhi, ylo, yhi := qcScatterBounds(report)
	if !finite(xlo) || !finite(xhi) || !finite(ylo) || !finite(yhi) {
		return nil, fmt.Errorf("QC坐标范围超出可计算范围，请核对体重和能量单位")
	}
	report.Warnings = append(report.Warnings, "QC散点仅用于核查内部一致性，不依据象限、拟合残差或4/9参考斜率自动删除动物。能量为饲料可代谢热量估计的摄入减耗能，未测定个体吸收和排泄差异。")
	if d.DataSource != nil {
		report.Warnings = append(report.Warnings, dataSourceNote(d.DataSource))
	}
	report.Warnings = uniqueStrings(report.Warnings)
	report.Graphs = append(report.Graphs, QCGraph{Key: "energy_vs_mass", Label: "能量平衡与体重变化", SVG: qcScatterSVG(report)})
	detail := r.DetailID
	if detail == "" {
		detail = report.Subjects[0].ID
		report.Request.DetailID = detail
	}
	found := false
	for _, s := range report.Subjects {
		if s.ID == detail {
			found = true
			report.Graphs = append(report.Graphs, qcDetailGraphs(report, s, byID[detail])...)
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("请选择当前已纳入的QC动物")
	}
	return report, nil
}
func qcFit(subjects []QCSubject) QCFit {
	fit := QCFit{}
	var xs, ys []float64
	for _, s := range subjects {
		if s.Plottable {
			xs = append(xs, *s.DeltaMass)
			ys = append(ys, *s.EnergyBalance)
		}
	}
	fit.N = len(xs)
	if len(xs) < 3 {
		return fit
	}
	mx, my := mean(xs), mean(ys)
	xx, xy, yy := 0., 0., 0.
	for i, x := range xs {
		xx += (x - mx) * (x - mx)
		xy += (x - mx) * (ys[i] - my)
		yy += (ys[i] - my) * (ys[i] - my)
	}
	if !finite(xx) || !finite(xy) || !finite(yy) {
		return fit
	}
	if xx < 1e-14 {
		return fit
	}
	slope := xy / xx
	fit.Slope = ptr(slope)
	fit.Intercept = ptr(my - slope*mx)
	if yy > 1e-14 {
		fit.R2 = ptr(math.Min(1, math.Max(0, xy*xy/(xx*yy))))
	}
	return fit
}
func qcDetailGraphs(report *QCReport, s QCSubject, rows []alignedRecord) []QCGraph {
	c := report.Request.Config
	c.ShowSEM = false
	c.ShowIndividual = false
	c.PlotMode = "group"
	c.AnimalCurves = nil
	c.Rolling = 1
	c.Title = "Body mass - " + s.ID
	if c.PlotTitle != "" {
		c.Title = c.PlotTitle + " · " + c.Title
	}
	c.Metric = "mass"
	c.YLabel = "Body mass (g)"
	c.XLabel = "Time (h)"
	if c.PlotYLabel != "" {
		c.YLabel = c.PlotYLabel
	}
	if c.PlotXLabel != "" {
		c.XLabel = c.PlotXLabel
	}
	c.YMin, c.YMax = c.PlotYMin, c.PlotYMax
	mass := &Analysis{Config: c, Reference: report.Reference, FooterNote: fmt.Sprintf("Instrument mass records | endpoint mean n=%d (%s) | no smoothing", s.EndpointNUsed, report.Request.EndpointMode)}
	if report.Request.UseManualMass {
		mass.FooterNote = "Instrument mass records | QC mass change supplied manually | no smoothing"
	}
	ser := Series{Name: s.ID, Color: c.Colors[s.Group], N: 1}
	for _, row := range rows {
		q := Point{X: row.X}
		if qcMassValid(row, c) {
			q.Mean = ptr(row.Values["mass"])
			q.N = 1
		}
		ser.Points = append(ser.Points, q)
	}
	var graphs []QCGraph
	if hasPoints(ser.Points) {
		mass.Series = []Series{ser}
		mass.MinY, mass.MaxY = yRange(mass)
		mass.SVG = renderSVG(mass)
		graphs = append(graphs, QCGraph{Key: "mass_trace", Label: "仪器体重记录 · " + s.ID, SVG: mass.SVG, Chart: mass})
	}
	if s.EnergyBalance != nil {
		c.Title = "Observed cumulative energy - " + s.ID
		if c.PlotTitle != "" {
			c.Title = c.PlotTitle + " · " + c.Title
		}
		c.Metric = "ee"
		c.YLabel = "Observed cumulative energy (kcal)"
		if c.PlotYLabel != "" {
			c.YLabel = c.PlotYLabel
		}
		energy := &Analysis{Config: c, Reference: report.Reference, FooterNote: fmt.Sprintf("Observed paired-interval totals | coverage: %.3f%% | no gap extrapolation", s.CoveragePercent)}
		for i, name := range []string{"Observed EI", "Observed EE", "Observed EB"} {
			energy.Series = append(energy.Series, Series{Group: i, Name: name, Color: []string{"#16A34A", "#E38B2C", "#2563EB"}[i], N: 1, Points: []Point{{X: s.StartHour, Mean: ptr(0), N: 1}}})
		}
		for _, q := range report.Intervals {
			if q.ID != s.ID {
				continue
			}
			for i, v := range []float64{q.CumulativeIntake, q.CumulativeExpenditure, q.CumulativeBalance} {
				p := Point{X: q.EndHour}
				if q.Included {
					p.Mean = ptr(v)
					p.N = 1
				}
				energy.Series[i].Points = append(energy.Series[i].Points, p)
			}
		}
		energy.MinY, energy.MaxY = yRange(energy)
		energy.SVG = renderSVG(energy)
		graphs = append(graphs, QCGraph{Key: "cumulative_energy", Label: "有效共同时段累计能量 · " + s.ID, SVG: energy.SVG, Chart: energy})
	}
	return graphs
}
