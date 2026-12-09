package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

type RunChoice struct {
	ID                 string
	Use                bool
	Start, End, Offset float64
	Order              int
}
type SplitSegment struct {
	Name       string
	Start, End float64
}
type RunToolsConfig struct {
	ExportDateOrder, ExportFeedMode, ExportDrinkMode                  string
	SourceHash, SourceIntakeMode                                      string
	RunWindows                                                        []RunWindowChoice
	FontFamily                                                        string
	Mode, Alignment, Stitch, Overlap, SplitRun, PreviewBy, IntakeMode string
	PreviewAxis                                                       string
	CombineRange, CustomStart, CustomEnd                              string
	Runs                                                              []RunChoice
	Segments                                                          []SplitSegment
	ActiveSplit                                                       int
	SubjectMap                                                        map[string]string
	Assignments                                                       []Assignment
	Light, Dark                                                       float64
}
type RunChange struct {
	NominalAlignedStart, NominalAlignedEnd                  string
	SelectedSourceStart, SelectedSourceEnd                  string
	SelectedAlignedStart, SelectedAlignedEnd                string
	AdditionalShiftHours                                    float64
	Run, File, BeforeStart, BeforeEnd, AfterStart, AfterEnd string
	AlignedStart, AlignedEnd                                string
	InputRows, RetainedRows                                 int
	SourceCroppedRows, WindowCroppedRows                    int
	ShiftHours                                              float64
}
type SplitInfo struct {
	Name          string
	Start, End    float64
	Rows, Animals int
}
type RunPreview struct {
	AnalysisSVG                                                                  string
	SourceHash                                                                   string
	Overview                                                                     *RunOverview
	Ready, NeedsSelection                                                        bool
	BoxRenumbering                                                               []BoxRenumbering
	Mode                                                                         string
	InputRows, OutputRows, InputAnimals, OutputAnimals, CroppedRows, OverlapRows int
	Changes                                                                      []RunChange
	Splits                                                                       []SplitInfo
	Warnings                                                                     []string
	BeforeSVG, AfterSVG                                                          string
	Window                                                                       *CombineWindow
	WindowError                                                                  string
}

func defaultRunTools() RunToolsConfig {
	return RunToolsConfig{ExportDateOrder: "DMY", ExportFeedMode: "interval", ExportDrinkMode: "interval", Mode: "combine", Alignment: "clock", Stitch: "calendar", Overlap: "error", PreviewBy: "run", PreviewAxis: "auto", IntakeMode: "interval", CombineRange: "overlap", Light: 7, Dark: 19}
}
func runDuration(r Run) float64 {
	a, _ := time.Parse("2006-01-02 15:04:05", r.Start)
	b, _ := time.Parse("2006-01-02 15:04:05", r.End)
	return b.Sub(a).Hours() + r.Interval/60
}
func copyValues(v map[string]float64) map[string]float64 {
	m := map[string]float64{}
	for k, x := range v {
		m[k] = x
	}
	return m
}
func prepareRuns(src *Dataset, c RunToolsConfig) (*Dataset, RunPreview, error) {
	return prepareRunsInternal(src, c, false)
}
func prepareRunsInternal(src *Dataset, c RunToolsConfig, windowOnly bool) (*Dataset, RunPreview, error) {
	fail := func(s string) (*Dataset, RunPreview, error) { return nil, RunPreview{}, fmt.Errorf("%s", s) }
	format, e := normalizeCSVExportFormat(processingExportFormat(c))
	if e != nil {
		return nil, RunPreview{}, e
	}
	c.ExportDateOrder, c.ExportFeedMode, c.ExportDrinkMode = format.DateOrder, format.FeedMode, format.DrinkMode

	if !validFontFamily(c.FontFamily) {
		return fail("请选择列表中的绘图字体")
	}
	if src == nil || len(src.Records) == 0 {
		return fail("请先导入TSE CSV")
	}
	if c.SourceHash != "" && c.SourceHash != sourceFingerprint(src) {
		return fail("原始导入文件已变化，请重新读取范围并选择裁切/合并窗口")
	}
	if c.Mode != "combine" && c.Mode != "continuous" && c.Mode != "split" && c.Mode != "crop" {
		return fail("请选择Combine、Continuous或Split")
	}
	if c.Mode == "combine" || c.Mode == "crop" {
		if c.CombineRange == "" {
			c.CombineRange = "overlap"
		}
		if c.CombineRange != "overlap" && c.CombineRange != "custom" {
			return fail("请选择最大重叠时间或自定义合并时间")
		}
	}
	if c.Alignment != "clock" && c.Alignment != "elapsed" && c.Alignment != "absolute" {
		return fail("无效的对齐方式")
	}
	if c.Stitch != "calendar" && c.Stitch != "append" {
		return fail("无效的续接方式")
	}
	if c.Overlap != "error" && c.Overlap != "first" && c.Overlap != "last" {
		return fail("无效的重叠策略")
	}
	if c.PreviewAxis == "" {
		c.PreviewAxis = "auto"
	}
	if c.PreviewAxis != "auto" && c.PreviewAxis != "continuous" && c.PreviewAxis != "durations" {
		return fail("无效的范围图时间显示方式")
	}
	if c.IntakeMode != "interval" && c.IntakeMode != "cumulative" && c.IntakeMode != "per-run" {
		return fail("无效的摄食/饮水输入模式")
	}
	if !finite(c.Light) || !finite(c.Dark) || c.Light < 0 || c.Light >= 24 || c.Dark < 0 || c.Dark >= 24 || c.Light == c.Dark {
		return fail("请设置不同的开关灯时刻")
	}
	if c.Mode == "crop" && !windowOnly {
		c.SourceIntakeMode = c.IntakeMode
		src = intervalSourceDataset(src, c.IntakeMode)
		c.IntakeMode = "interval"
	}
	if c.Mode == "crop" {
		active := 0
		if len(c.Runs) == 0 {
			active = len(src.Runs)
		} else {
			for _, r := range c.Runs {
				if r.Use {
					active++
				}
			}
		}
		if active == 1 {
			c.CombineRange = "custom"
			c.Alignment = "absolute"
		}
		if c.CombineRange == "custom" {
			for i, v := range c.RunWindows {
				normalized, err := normalizeCropWindow(v)
				if err != nil {
					return nil, RunPreview{}, fmt.Errorf("%s：%w", v.Run, err)
				}
				c.RunWindows[i] = normalized
			}
		}
	}
	templates := map[string]Subject{}
	for _, s := range src.Subjects {
		templates[s.ID] = s
	}
	for _, a := range c.Assignments {
		if s, ok := templates[a.ID]; ok {
			if a.Group < -1 || a.Group > 1 || a.Mass < 0 || !finite(a.Mass) {
				return fail("无效的分组或体重")
			}
			s.Group = a.Group
			s.Mass = a.Mass
			templates[a.ID] = s
		}
	}
	runMap := map[string]Run{}
	for _, r := range src.Runs {
		runMap[r.ID] = r
	}
	if len(c.Runs) == 0 {
		for i, r := range src.Runs {
			c.Runs = append(c.Runs, RunChoice{r.ID, true, 0, runDuration(r), 0, i + 1})
		}
	}
	choices := []RunChoice{}
	seen := map[string]bool{}
	for _, r := range c.Runs {
		if c.Mode == "split" {
			break
		}
		if !r.Use {
			continue
		}
		origin, ok := runMap[r.ID]
		if !ok || seen[r.ID] {
			return fail("Run不存在或重复")
		}
		seen[r.ID] = true
		if !finite(r.Start) || !finite(r.End) || !finite(r.Offset) || r.Start < 0 || r.End <= r.Start || r.End > runDuration(origin)+1e-5 || math.Abs(r.Offset) > 87600 {
			return fail("裁剪范围或偏移无效；小时数相对于各Run原始起点")
		}
		choices = append(choices, r)
	}
	if len(choices) == 0 && c.Mode != "split" {
		return fail("至少选择一个Run")
	}
	sort.SliceStable(choices, func(i, j int) bool { return choices[i].Order < choices[j].Order })
	if c.Mode == "split" {
		if _, ok := runMap[c.SplitRun]; !ok {
			return fail("请选择要拆分的原始Run")
		}
		if len(c.Segments) == 0 || len(c.Segments) > 32 || c.ActiveSplit < 0 || c.ActiveSplit >= len(c.Segments) {
			return fail("请添加1–32个拆分窗口并选择当前分析片段")
		}
		for _, s := range c.Segments {
			if !finite(s.Start) || !finite(s.End) || s.Start < 0 || s.End <= s.Start || s.End > runDuration(runMap[c.SplitRun])+1e-5 {
				return fail("拆分窗口超出原Run范围")
			}
		}
		choices = []RunChoice{{ID: c.SplitRun, Use: true, Start: c.Segments[c.ActiveSplit].Start, End: c.Segments[c.ActiveSplit].End, Order: 1}}
	}
	preview := RunPreview{Mode: c.Mode, SourceHash: sourceFingerprint(src), Overview: makeRunOverview(src), Ready: true}
	inputAnimalIDs := map[string]bool{}
	rowsByRun := map[string][]Record{}
	for _, r := range src.Records {
		rowsByRun[r.Run] = append(rowsByRun[r.Run], r)
	}
	anchor, _ := time.Parse("2006-01-02 15:04:05", runMap[choices[0].ID].Start)
	for _, r := range choices {
		a, _ := time.Parse("2006-01-02 15:04:05", runMap[r.ID].Start)
		if a.Before(anchor) {
			anchor = a
		}
	}
	var output []Record
	outputTemplates := map[string]Subject{}
	var previousEnd time.Time
	type span struct{ lo, hi time.Time }
	prior := map[string][]span{}
	baseRun := choices[0].ID
	for _, choice := range choices {
		rr := runMap[choice.ID]
		start, _ := time.Parse("2006-01-02 15:04:05", rr.Start)
		var selected []Record
		preview.InputRows += len(rowsByRun[rr.ID])
		for _, r := range rowsByRun[rr.ID] {
			inputAnimalIDs[r.Subject] = true
		}
		for _, r := range rowsByRun[rr.ID] {
			x := r.Time.Sub(start).Hours()
			if x >= choice.Start-1e-9 && x < choice.End-1e-9 {
				selected = append(selected, r)
			}
		}
		preview.CroppedRows += len(rowsByRun[rr.ID]) - len(selected)
		if len(selected) == 0 {
			return fail("裁剪窗口没有记录：" + rr.ID)
		}
		first, last := selected[0].Time, selected[0].Time
		for _, r := range selected {
			if r.Time.Before(first) {
				first = r.Time
			}
			if r.Time.After(last) {
				last = r.Time
			}
		}
		shift := time.Duration(choice.Offset * float64(time.Hour))
		if c.Mode != "continuous" {
			if c.Alignment == "clock" {
				if c.Mode == "split" {
					shift += day(anchor).Sub(day(first))
				} else {
					shift += day(anchor).Sub(day(start))
				}
			}
			if c.Alignment == "elapsed" {
				shift += anchor.Sub(first)
			}
		} else if c.Stitch == "append" && !previousEnd.IsZero() {
			shift += previousEnd.Add(time.Duration(rr.Interval * float64(time.Minute))).Sub(first)
		}
		if math.Abs(math.Remainder(shift.Hours(), 24)) > 1e-7 {
			preview.Warnings = append(preview.Warnings, rr.ID+"发生非整天平移；时间轴阴影使用整理后时刻，明暗统计仍按原始钟表时刻")
		}
		mapped := []Record{}
		currentSpans := map[string]span{}
		targets := map[string]string{}
		for _, r := range selected {
			oldID := r.Subject
			target := oldID
			if c.Mode == "continuous" && r.Run != baseRun {
				target = c.SubjectMap[oldID]
				s, ok := templates[target]
				if !ok || s.Run != baseRun {
					return fail("Continuous需要为每只后续Run动物指定首个Run中的对应动物：" + oldID)
				}
			}
			if c.Mode == "continuous" {
				if previous, ok := targets[target]; ok && previous != oldID {
					return fail("同一Run内不能将两只动物映射到同一只目标动物")
				}
				targets[target] = oldID
			}
			if r.OriginalTime.IsZero() {
				r.OriginalTime = r.Time
			}
			if r.SourceSubject == "" {
				r.SourceSubject = oldID
			}
			r.Subject = target
			r.Time = r.Time.Add(shift)
			if !windowOnly && c.Mode != "crop" {
				r.Values = copyValues(r.Values)
			}
			mapped = append(mapped, r)
			outputTemplates[target] = templates[target]
			s, ok := currentSpans[target]
			if !ok {
				s = span{r.Time, r.Time}
			}
			if r.Time.Before(s.lo) {
				s.lo = r.Time
			}
			if r.Time.After(s.hi) {
				s.hi = r.Time
			}
			currentSpans[target] = s
		}
		if c.Mode == "continuous" {
			for id, spanNow := range currentSpans {
				for _, old := range prior[id] {
					if !spanNow.hi.Before(old.lo) && !spanNow.lo.After(old.hi) && c.Overlap == "error" {
						return fail("同一动物的记录时段重叠：" + id + "；请裁剪窗口或选择保留先前/后续Run")
					}
				}
			}
			if c.Overlap == "last" {
				keep := output[:0]
				for _, r := range output {
					s, ok := currentSpans[r.Subject]
					if ok && !r.Time.Before(s.lo) && !r.Time.After(s.hi) {
						preview.OverlapRows++
						continue
					}
					keep = append(keep, r)
				}
				output = keep
			}
			for _, r := range mapped {
				covered := false
				if c.Overlap == "first" {
					for _, s := range prior[r.Subject] {
						if !r.Time.Before(s.lo) && !r.Time.After(s.hi) {
							covered = true
							break
						}
					}
				}
				if covered {
					preview.OverlapRows++
					continue
				}
				output = append(output, r)
			}
			for id, s := range currentSpans {
				prior[id] = append(prior[id], s)
			}
		} else {
			output = append(output, mapped...)
		}
		end := last.Add(shift)
		if previousEnd.IsZero() || end.After(previousEnd) {
			previousEnd = end
		}
		preview.Changes = append(preview.Changes, RunChange{Run: rr.ID, File: rr.File, BeforeStart: rr.Start, BeforeEnd: rr.End, NominalAlignedStart: stamp(first.Add(shift)), NominalAlignedEnd: stamp(last.Add(shift)), AlignedStart: stamp(first.Add(shift)), AlignedEnd: stamp(last.Add(shift)), ShiftHours: shift.Hours(), InputRows: len(rowsByRun[rr.ID]), SourceCroppedRows: len(rowsByRun[rr.ID]) - len(selected)})
	}
	preview.InputAnimals = len(inputAnimalIDs)
	if c.Mode == "combine" || c.Mode == "crop" {
		var err error
		output, err = cropCombineWindow(output, c, &preview, anchor, windowOnly)
		if err != nil {
			return nil, preview, err
		}
		if windowOnly {
			preview.BeforeSVG = runTimelineSVGStyled(src, c.PreviewBy, c.PreviewAxis, c.FontFamily)
			return nil, preview, nil
		}
	}
	if len(output) == 0 {
		return fail("整理后没有保留记录")
	}
	if c.Mode == "combine" {
		mappings, warnings, err := renumberCombinedBoxes(src, choices, outputTemplates, output)
		if err != nil {
			return fail(err.Error())
		}
		preview.BoxRenumbering = mappings
		preview.Warnings = append(preview.Warnings, warnings...)
	}
	if c.Mode == "crop" {
		preview.Warnings = append(preview.Warnings, "Crop分别裁切各Run，不重编号BOX、不合并动物身份。逐Run CSV保留本次导入的原日期；应用到Time plots使用所选时间对齐方案。摄入已在完整源记录上转换为间隔增量，不重复差分。")
	}
	out := &Dataset{Records: output, Inputs: src.Inputs, Metrics: append([]Metric(nil), src.Metrics...), Warnings: append([]string(nil), src.Warnings...), Plan: &c}
	sort.Slice(out.Records, func(i, j int) bool {
		a, b := out.Records[i], out.Records[j]
		if a.Subject == b.Subject {
			return a.Time.Before(b.Time)
		}
		return a.Subject < b.Subject
	})
	runBounds := map[string]Run{}
	subMap := map[string]Subject{}
	for _, r := range out.Records {
		s, ok := subMap[r.Subject]
		if !ok {
			s = outputTemplates[r.Subject]
			s.Count = 0
			s.Start = stamp(r.Time)
			s.End = s.Start
		}
		s.Count++
		if stamp(r.Time) < s.Start {
			s.Start = stamp(r.Time)
		}
		if stamp(r.Time) > s.End {
			s.End = stamp(r.Time)
		}
		subMap[r.Subject] = s
		rr, ok := runBounds[r.Run]
		if !ok {
			rr = runMap[r.Run]
			rr.Count = 0
			rr.Start = stamp(r.Time)
			rr.End = rr.Start
		}
		rr.Count++
		if stamp(r.Time) < rr.Start {
			rr.Start = stamp(r.Time)
		}
		if stamp(r.Time) > rr.End {
			rr.End = stamp(r.Time)
		}
		runBounds[r.Run] = rr
	}
	for _, s := range subMap {
		out.Subjects = append(out.Subjects, s)
	}
	sort.Slice(out.Subjects, func(i, j int) bool { return out.Subjects[i].ID < out.Subjects[j].ID })
	for _, r := range choices {
		if v, ok := runBounds[r.ID]; ok {
			out.Runs = append(out.Runs, v)
		}
	}
	for i := range preview.Changes {
		v := runBounds[preview.Changes[i].Run]
		preview.Changes[i].RetainedRows = v.Count
		preview.Changes[i].AfterStart = v.Start
		preview.Changes[i].AfterEnd = v.End
	}
	preview.InputAnimals = len(inputAnimalIDs)
	preview.OutputRows = len(out.Records)
	preview.OutputAnimals = len(out.Subjects)
	if c.Mode == "combine" {
		preview.Warnings = append(preview.Warnings, "Combine将各Run作为独立动物批次；BOX按原始Run起始时间排序，最早Run保留原BOX，后续Run接续最大编号。动物身份、分组和体重保留；对齐本身不进行批次效应校正。")
	}
	if c.Mode == "continuous" {
		preview.Warnings = append(preview.Warnings, "Continuous按核对的动物映射续接；n按真实动物ID计数。累计摄入量不跨原Run边界作差，体重使用目标动物表，可在分析前修改。")
	}
	if c.Mode == "split" {
		for i, s := range c.Segments {
			info := SplitInfo{Name: s.Name, Start: s.Start, End: s.End}
			ids := map[string]bool{}
			st, _ := time.Parse("2006-01-02 15:04:05", runMap[c.SplitRun].Start)
			for _, r := range rowsByRun[c.SplitRun] {
				x := r.Time.Sub(st).Hours()
				if x >= s.Start-1e-9 && x < s.End-1e-9 {
					info.Rows++
					ids[r.Subject] = true
				}
			}
			info.Animals = len(ids)
			preview.Splits = append(preview.Splits, info)
			if i == c.ActiveSplit && info.Rows == 0 {
				return fail("当前拆分窗口没有记录")
			}
		}
		preview.Warnings = append(preview.Warnings, "Split可导出全部片段；每次只应用一个片段进行分析，避免将同鼠不同阶段当作独立动物。")
	}
	out.Warnings = append(out.Warnings, preview.Warnings...)
	preview.BeforeSVG = runTimelineSVGStyled(src, c.PreviewBy, c.PreviewAxis, c.FontFamily)
	preview.AfterSVG = runTimelineSVGStyled(out, c.PreviewBy, c.PreviewAxis, c.FontFamily)
	if c.Mode == "crop" {
		original := cropOriginalDates(out, preview)
		preview.AnalysisSVG = preview.AfterSVG
		preview.AfterSVG = runTimelineSVGStyled(original, c.PreviewBy, c.PreviewAxis, c.FontFamily)
	}
	return out, preview, nil
}

func runTimelineSVG(d *Dataset, by string) string {
	return runTimelineSVGWithMode(d, by, "auto")
}

func preparedCSV(d *Dataset, intake string) []byte {
	return preparedCSVGroups(d, intake, nil)
}
func preparedCSVGroups(d *Dataset, intake string, groupNames *[2]string) []byte {
	return preparedCSVGroupsFormat(d, intake, groupNames, nil)
}
func preparedCSVGroupsFormat(d *Dataset, intake string, groupNames *[2]string, format *CSVExportFormat) []byte {
	f := defaultCSVExportFormat()
	if format != nil {
		f = *format
	}

	modes := sourceIntakeModes(d, intake)
	subjects, records := d.Subjects, d.Records
	if d.Plan != nil && d.Plan.Mode == "combine" {
		subjects = append([]Subject(nil), subjects...)
		sort.SliceStable(subjects, func(i, j int) bool { return boxSubjectLess(subjects[i], subjects[j]) })
		rank := map[string]int{}
		for i, s := range subjects {
			rank[s.ID] = i
		}
		records = append([]Record(nil), records...)
		sort.SliceStable(records, func(i, j int) bool {
			if records[i].Subject != records[j].Subject {
				return rank[records[i].Subject] < rank[records[j].Subject]
			}
			return records[i].Time.Before(records[j].Time)
		})
	}
	rows := [][]string{{"TSE TimePlot " + Version + " prepared data; intake exported as interval increments"}, {"", "TSE PhenoMaster compatible Format 1"}}
	if d.Plan != nil {
		rows = append(rows, []string{"Export_Photoperiod", fmt.Sprint(d.Plan.Light), fmt.Sprint(d.Plan.Dark)})
	}
	if format != nil {
		if f.FeedMode == "cumulative" || f.DrinkMode == "cumulative" {
			rows[0][0] = "TSE TimePlot " + Version + " prepared data; intake follows Export_Intake_Modes"
		}
		rows = append(rows, []string{"Export_Date_Order", f.DateOrder}, []string{"Export_Intake_Modes", "feed", f.FeedMode, "drink", f.DrinkMode})
		if f.FeedMode == "cumulative" || f.DrinkMode == "cumulative" {
			rows = append(rows, []string{"Export_Cumulative_Rule", "known_interval_sum_from_zero", "per_animal_and_source_Run", "missing_intervals_blank", "companion_increments_for_roundtrip"})
		}
	}
	names := [2]string{}
	animalHeader := []string{"Box", "Animal No.", "Weight [g]", "Group"}
	if groupNames != nil {
		names = exportGroupNames(*groupNames)
		rows = append(rows, []string{"TSE TimePlot group names", names[0], names[1]})
		animalHeader = append(animalHeader, "Group.Code")
	}
	rows = append(rows, animalHeader)
	byID := map[string]Subject{}
	for _, s := range subjects {
		byID[s.ID] = s
		animal := []string{s.Cage, s.ID, fmt.Sprint(s.Mass), fmt.Sprint(s.Group)}
		if groupNames != nil {
			animal[3] = exportGroupName(s.Group, names)
			animal = append(animal, fmt.Sprint(exportGroupCode(s.Group)))
		}
		rows = append(rows, animal)
	}
	header := []string{"Date", "Time", "Animal No.", "Box", "VO2(3)", "VCO2(3)", "RER", "H(3)", "XT+YT", "Feed", "Drink", "Weight", "TempC", "Source.DateTime", "Source.Subject", "Source.Run", "Group"}
	units := []string{"", "", "", "", "[ml/h]", "[ml/h]", "", "[kcal/h]", "[Cnt]", "[g]", "[ml]", "[g]", "[C]", "", "", "", ""}
	// Append optional channels after the legacy columns, preserving their indices.
	optionalNames := map[string]string{"bodytemp": "TempT", "wheel": "WheelDistance", "wheelturns": "WheelRotations", "ambulation": "xyamb"}
	var extra []Metric
	for _, metric := range d.Metrics {
		if name := optionalNames[metric.Key]; name != "" {
			extra = append(extra, metric)
			header = append(header, name)
			units = append(units, "["+metric.Unit+"]")
		}
	}
	if groupNames != nil {
		header = append(header, "Group.Code")
		units = append(units, "")
	}
	timePlotOffset := len(header)
	if d.TimeExport != nil {
		header = append(header, timePlotRowColumns...)
		units = append(units, "", "", "", "")
	}
	for _, channel := range []string{"feed", "drink"} {
		mode := f.FeedMode
		if channel == "drink" {
			mode = f.DrinkMode
		}
		if mode == "cumulative" {
			if channel == "feed" {
				header = append(header, "Export.Feed.Interval")
				units = append(units, "[g]")
			} else {
				header = append(header, "Export.Drink.Interval")
				units = append(units, "[ml]")
			}
		}
	}
	hasFilterGaps := false
	hasLegacyInterpolation := false
	hasInterrupt := d.Plan != nil && d.Plan.Mode == "continuous_auto"
	for _, r := range records {
		hasFilterGaps = hasFilterGaps || r.FilterGapBefore
		hasLegacyInterpolation = hasLegacyInterpolation || r.ContinuousInterpolated
		hasInterrupt = hasInterrupt || r.ContinuousInterrupt
	}
	if hasLegacyInterpolation {
		header = append(header, "Continuous.Interpolated", "Continuous.Left", "Continuous.Right")
		units = append(units, "", "", "")
	}
	if hasFilterGaps {
		header = append(header, "Filter.GapBefore")
		units = append(units, "")
	}
	if hasInterrupt {
		header = append(header, "Continuous.Interrupt")
		units = append(units, "")
	}
	rows = append(rows, []string{}, header, units)
	previous := map[string]map[string]float64{}
	sums := map[string]map[string]float64{}
	for _, r := range records {
		subject := byID[r.Subject]
		date, clock := r.Time.Format(exportDateLayout(f.DateOrder)), r.Time.Format("15:04:05")
		if r.ContinuousInterrupt {
			row := make([]string, len(header))
			row[0], row[1], row[3], row[len(row)-1] = date, clock, subject.Cage, "TRUE"
			if d.TimeExport != nil {
				// Time plots' reversible export also needs its per-record identity.
				row[2] = r.Subject
				copy(row[timePlotOffset:], []string{r.PlotInputTime.Format(time.RFC3339Nano), r.Run, fmt.Sprint(r.Row), fmt.Sprint(r.PlotOrder)})
			}
			rows = append(rows, row)
			continue
		}
		vals := intervalRecordValues(r, modes, previous)
		increments := copyValues(vals)
		key := r.Subject + "\x00" + r.Run
		if sums[key] == nil {
			sums[key] = map[string]float64{}
		}
		for _, channel := range []string{"feed", "drink"} {
			mode := f.FeedMode
			if channel == "drink" {
				mode = f.DrinkMode
			}
			if mode == "cumulative" {
				if v, ok := vals[channel]; ok {
					sums[key][channel] += v
					vals[channel] = sums[key][channel]
				}
			}
		}
		row := []string{date, clock, r.Subject, subject.Cage}
		for _, m := range []string{"vo2", "vco2", "rer", "ee", "activity", "feed", "drink", "mass", "temp"} {
			s := ""
			if v, ok := vals[m]; ok {
				s = fmt.Sprint(v)
			}
			row = append(row, s)
		}
		source := r.SourceSubject
		if source == "" {
			source = r.Subject
		}
		group := fmt.Sprint(subject.Group)
		if groupNames != nil {
			group = exportGroupName(subject.Group, names)
		}
		sourceRun := r.SourceRun
		if sourceRun == "" {
			sourceRun = r.Run
		}
		row = append(row, stamp(sourceTime(r)), source, sourceRun, group)
		for _, metric := range extra {
			field := ""
			if v, ok := vals[metric.Key]; ok {
				field = fmt.Sprint(v)
			}
			row = append(row, field)
		}
		if groupNames != nil {
			row = append(row, fmt.Sprint(exportGroupCode(subject.Group)))
		}
		if d.TimeExport != nil {
			row = append(row, r.PlotInputTime.Format(time.RFC3339Nano), r.Run, fmt.Sprint(r.Row), fmt.Sprint(r.PlotOrder))
		}
		for _, channel := range []string{"feed", "drink"} {
			mode := f.FeedMode
			if channel == "drink" {
				mode = f.DrinkMode
			}
			if mode == "cumulative" {
				text := ""
				if v, ok := increments[channel]; ok {
					text = fmt.Sprint(v)
				}
				row = append(row, text)
			}
		}
		if hasLegacyInterpolation {
			row = append(row, fmt.Sprint(r.ContinuousInterpolated), r.ContinuousLeft, r.ContinuousRight)
		}
		if hasFilterGaps {
			row = append(row, fmt.Sprint(r.FilterGapBefore))
		}
		if hasInterrupt {
			row = append(row, "FALSE")
		}
		rows = append(rows, row)
	}
	return csvBytes(rows)
}
func runBundle(src *Dataset, c RunToolsConfig) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(n string, b []byte) error {
		w, e := z.Create(n)
		if e != nil {
			return e
		}
		_, e = w.Write(b)
		return e
	}
	count := 1
	if c.Mode == "split" {
		count = len(c.Segments)
	}
	if count == 0 {
		return nil, fmt.Errorf("请添加拆分窗口")
	}
	for i := 0; i < count; i++ {
		if c.Mode == "split" {
			c.ActiveSplit = i
		}
		d, p, e := prepareRuns(src, c)
		if e != nil {
			return nil, e
		}
		name := "prepared"
		if c.Mode == "combine" {
			name = "combined"
		}
		if c.Mode == "split" {
			name = fmt.Sprintf("split_%02d", i+1)
		}
		payload, exportErr := preparedCSVExport(d, c.IntakeMode, processingExportFormat(*d.Plan))
		if exportErr != nil {
			return nil, exportErr
		}
		if e = put(name+".csv", payload); e != nil {
			return nil, e
		}
		normalized := *d.Plan
		reportName := name + "_processing.txt"
		if c.Mode == "combine" {
			reportName = "processing_report.txt"
		}
		if e = put(reportName, runProcessingReport(src, d, normalized, p)); e != nil {
			return nil, e
		}
		meta, _ := json.MarshalIndent(struct {
			Plan   RunToolsConfig
			Report RunPreview
		}{normalized, p}, "", "  ")
		_ = put(name+"_plan.json", meta)
		if e = put(name+"_ranges_before.svg", []byte(p.BeforeSVG)); e != nil {
			return nil, e
		}
		if e = put(name+"_ranges_after.svg", []byte(p.AfterSVG)); e != nil {
			return nil, e
		}
	}
	for n, b := range src.Inputs {
		if e := put("input/"+strings.ReplaceAll(n, "\\", "_"), b); e != nil {
			return nil, e
		}
	}
	_ = put("README.txt", []byte("Prepared CSV follows the selected Export_Date_Order and Export_Intake_Modes. Cumulative columns retain companion increments for exact reimport. Source.DateTime/Subject/Run retain provenance. Import using the declared date order and per-file intake settings. Split files belong to the same animals; do not pool them as independent subjects. Original input bytes are retained.\n"))
	if e := z.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}
