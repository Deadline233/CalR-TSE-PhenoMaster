package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type ContinuousRequest struct {
	RunToolsConfig
	FirstRun, SecondRun  string
	SameAnimalsConfirmed bool
	GapBinMinutes        *float64
}
type ContinuousAnimal struct {
	Box, FirstSubject, SecondSubject, FirstAnimal, SecondAnimal string
	Matched                                                     bool
}
type ContinuousPreview struct {
	Ready, AutomaticChecksPassed                                             bool
	SourceHash, Rule, SecondCutoff                                           string
	First, Second, Result                                                    *MergeTimeRange
	GapSeconds                                                               int64
	GapMinutes, ShiftHours, InterruptStepMinutes                             float64
	InputRows, OutputRows, OutputAnimals, InterruptRows, DiscardedSecondRows int
	Animals                                                                  []ContinuousAnimal
	Errors, Warnings                                                         []string
	BeforeSVG, AfterSVG                                                      string
}

func defaultContinuousRequest() ContinuousRequest {
	c := defaultRunTools()
	c.Mode = "continuous_auto"
	c.Alignment = "absolute"
	c.Stitch = "append"
	c.IntakeMode = "per-run"
	c.FontFamily = "Arial"
	return ContinuousRequest{RunToolsConfig: c}
}

func formatContinuousGap(seconds int64) string {
	minutes := fmt.Sprintf("%d 分 %d 秒", seconds%3600/60, seconds%60)
	if seconds >= 86400 {
		return fmt.Sprintf("%d 天 %d 小时 %s", seconds/86400, seconds%86400/3600, minutes)
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d 小时 %s", seconds/3600, minutes)
	}
	return minutes
}

func continuousBox(s Subject) string {
	if n, ok := numericBox(s.Cage); ok {
		return fmt.Sprint(n)
	}
	return strings.TrimSpace(s.Cage)
}

func prepareContinuous(src *Dataset, req ContinuousRequest) (*Dataset, ContinuousPreview, error) {
	p := ContinuousPreview{Ready: false}
	if src == nil || len(src.Records) == 0 {
		return nil, p, fmt.Errorf("请先读取两份Run文件")
	}
	c := req.RunToolsConfig
	f, e := normalizeCSVExportFormat(processingExportFormat(c))
	if e != nil {
		return nil, p, e
	}
	c.ExportDateOrder, c.ExportFeedMode, c.ExportDrinkMode = f.DateOrder, f.FeedMode, f.DrinkMode
	if !validFontFamily(c.FontFamily) {
		return nil, p, fmt.Errorf("请选择绘图字体")
	}
	if c.IntakeMode != "per-run" && c.IntakeMode != "interval" && c.IntakeMode != "cumulative" {
		return nil, p, fmt.Errorf("源摄入模式无效")
	}
	if !finite(c.Light) || !finite(c.Dark) || c.Light < 0 || c.Light >= 24 || c.Dark < 0 || c.Dark >= 24 || c.Light == c.Dark {
		return nil, p, fmt.Errorf("请设置不同的有效开关灯时刻")
	}
	p.SourceHash = sourceFingerprint(src)
	if c.SourceHash != "" && c.SourceHash != p.SourceHash {
		return nil, p, fmt.Errorf("原始Run已变化，请重新选择并预览续接")
	}
	runMap := map[string]Run{}
	for _, r := range src.Runs {
		runMap[r.ID] = r
	}
	first, firstOK := runMap[req.FirstRun]
	second, secondOK := runMap[req.SecondRun]
	if !firstOK || !secondOK || first.ID == second.ID {
		p.Errors = append(p.Errors, "请选择两份不同的Run，第一份必须是较早的实验")
		p.BeforeSVG = runTimelineSVGStyled(src, "run", c.PreviewAxis, c.FontFamily)
		return nil, p, nil
	}
	a, b := mustTime(first.Start), mustTime(first.End)
	x, y := mustTime(second.Start), mustTime(second.End)
	p.First, p.Second = mergeTimeRange(a, b), mergeTimeRange(x, y)
	p.GapSeconds = x.Unix() - b.Unix()
	p.GapMinutes = float64(p.GapSeconds) / 60
	if !x.After(a) {
		p.Errors = append(p.Errors, "文件顺序错误：第二份实验起始时间必须晚于第一份，请交换文件顺序")
	}
	if x.Before(b) {
		p.Errors = append(p.Errors, "两份实验时间重叠：第二份须从第一份结束后开始，请先裁切或核对时间")
	}
	selected := []Record{}
	firstAnimals, secondAnimals := map[string]Subject{}, map[string]Subject{}
	assign := map[string]Assignment{}
	for _, v := range c.Assignments {
		if v.Group < -1 || v.Group > 1 || !finite(v.Mass) || v.Mass < 0 {
			return nil, p, fmt.Errorf("分组或体重设置无效")
		}
		assign[v.ID] = v
	}
	for _, s := range src.Subjects {
		if s.Run != first.ID && s.Run != second.ID {
			continue
		}
		if v, ok := assign[s.ID]; ok {
			s.Group, s.Mass = v.Group, v.Mass
		}
		box := continuousBox(s)
		if box == "" {
			p.Errors = append(p.Errors, s.ID+"缺少BOX笼位")
			continue
		}
		target := firstAnimals
		if s.Run == second.ID {
			target = secondAnimals
		}
		if _, exists := target[box]; exists {
			p.Errors = append(p.Errors, s.Run+"存在重复笼位 "+box)
		}
		target[box] = s
	}
	boxes := []string{}
	for box := range firstAnimals {
		boxes = append(boxes, box)
	}
	sort.Slice(boxes, func(i, j int) bool {
		ni, oi := numericBox(boxes[i])
		nj, oj := numericBox(boxes[j])
		if oi != oj {
			return oi
		}
		if oi {
			return ni < nj
		}
		return boxes[i] < boxes[j]
	})
	for _, box := range boxes {
		one := firstAnimals[box]
		two, ok := secondAnimals[box]
		matched := ok && one.Animal == two.Animal
		p.Animals = append(p.Animals, ContinuousAnimal{box, one.ID, two.ID, one.Animal, two.Animal, matched})
		if !ok {
			p.Errors = append(p.Errors, "第二份缺少BOX "+box)
		} else if !matched {
			p.Errors = append(p.Errors, fmt.Sprintf("BOX %s动物编号不一致：%s / %s，请核查是否同一只动物", box, one.Animal, two.Animal))
		}
		if ok && one.Group != two.Group {
			p.Warnings = append(p.Warnings, "BOX "+box+"分组不同，结果沿用第一份的分组")
		}
	}
	for box := range secondAnimals {
		if _, ok := firstAnimals[box]; !ok {
			p.Errors = append(p.Errors, "第二份新增BOX "+box+"，两份笼位集合必须完全相同")
		}
	}
	if len(boxes) == 0 {
		p.Errors = append(p.Errors, "没有可核对的动物")
	}
	for _, r := range src.Records {
		if r.Run == first.ID || r.Run == second.ID {
			selected = append(selected, r)
		}
	}
	p.InputRows = len(selected)
	before := datasetWithProcessingRows(src, selected)
	var gap *continuousRangeGap
	if x.After(a) && !x.Before(b) {
		gap = &continuousRangeGap{from: b, to: x, label: formatContinuousGap(p.GapSeconds)}
	}
	p.BeforeSVG = renderRunTimelineSVG(before, "run", c.PreviewAxis, c.FontFamily, gap)
	cutoff := x
	shift := time.Duration(0)
	bin := first.Interval
	if req.GapBinMinutes != nil {
		bin = *req.GapBinMinutes
	} else if !finite(bin) || bin <= 0 {
		bin = second.Interval
	}
	seconds := math.Round(bin * 60)
	if !finite(seconds) || seconds < 1 || seconds > 86400 {
		p.Errors = append(p.Errors, "请在 Time plots 设置有效的分箱时长，换算后须在 1 秒到 24 小时之间")
	} else {
		p.InterruptStepMinutes = seconds / 60
	}
	step := time.Duration(seconds) * time.Second
	if p.GapSeconds <= 3600 {
		p.Rule = "mark_short_gap"
	} else {
		p.Rule = "stitch_at_clock_time"
		if y.Sub(x) <= 24*time.Hour {
			p.Errors = append(p.Errors, "间隔超过1小时：第二份测试总时长必须严格大于24小时")
		}
		clock := b.Sub(day(b))
		cutoff = day(x).Add(clock)
		if cutoff.Before(x) {
			cutoff = cutoff.Add(24 * time.Hour)
		}
		if !y.After(cutoff) {
			p.Errors = append(p.Errors, "第二份找不到第一份结束钟表时刻之后的有效数据，请核对范围")
		}
		shift = b.Sub(cutoff)
		p.SecondCutoff = stamp(cutoff)
		p.ShiftHours = shift.Hours()
	}
	p.AutomaticChecksPassed = len(p.Errors) == 0
	if !req.SameAnimalsConfirmed {
		p.Errors = append(p.Errors, "请核对笼位与编号，并勾选确认两份文件中同笼位确为同一只动物")
	}
	if len(p.Errors) > 0 {
		return nil, p, nil
	}
	interval := intervalSourceDataset(src, c.IntakeMode)
	c.SourceIntakeMode, c.IntakeMode, c.Mode, c.Alignment, c.Stitch = c.IntakeMode, "interval", "continuous_auto", "absolute", "append"
	c.Runs = []RunChoice{{ID: first.ID, Use: true, Order: 1}, {ID: second.ID, Use: true, Order: 2}}
	out := &Dataset{Inputs: src.Inputs, Metrics: append([]Metric(nil), src.Metrics...), Warnings: append([]string(nil), src.Warnings...), Plan: &c}
	byFirst, bySecond := map[string][]Record{}, map[string][]Record{}
	for _, r := range interval.Records {
		if r.Run == first.ID {
			byFirst[r.Subject] = append(byFirst[r.Subject], r)
		}
		if r.Run == second.ID {
			bySecond[r.Subject] = append(bySecond[r.Subject], r)
		}
	}
	for _, m := range p.Animals {
		one := append([]Record(nil), byFirst[m.FirstSubject]...)
		two := append([]Record(nil), bySecond[m.SecondSubject]...)
		if len(one) == 0 || len(two) == 0 {
			return nil, p, fmt.Errorf("BOX %s缺少有效记录", m.Box)
		}
		sort.SliceStable(one, func(i, j int) bool { return one[i].Time.Before(one[j].Time) })
		sort.SliceStable(two, func(i, j int) bool { return two[i].Time.Before(two[j].Time) })
		appendReal := func(r Record) {
			oldRun := r.Run
			if r.SourceRun == "" {
				r.SourceRun = oldRun
			}
			if r.SourceSubject == "" {
				r.SourceSubject = r.Subject
			}
			if r.OriginalTime.IsZero() {
				r.OriginalTime = r.Time
			}
			r.Subject, r.Run = m.FirstSubject, first.ID
			if r.ContinuousInterpolated || r.ContinuousInterrupt {
				r.ContinuousInterrupt, r.ContinuousInterpolated = true, false
				r.ContinuousLeft, r.ContinuousRight = "", ""
				r.Values, r.IntakeIntervals = nil, nil
			}
			if oldRun == second.ID {
				r.Time = r.Time.Add(shift)
			}
			out.Records = append(out.Records, r)
		}
		for _, r := range one {
			appendReal(r)
		}

		keptSecond := 0
		for _, r := range two {
			if p.Rule == "stitch_at_clock_time" && !r.Time.After(cutoff) {
				p.DiscardedSecondRows++
				continue
			}
			if !r.Time.Add(shift).After(one[len(one)-1].Time) {
				p.DiscardedSecondRows++
				continue
			}
			if keptSecond == 0 {
				left, right := one[len(one)-1].Time, r.Time.Add(shift)
				for at := left.Add(step); at.Before(right); at = at.Add(step) {
					if p.InterruptRows >= 500000 {
						return nil, p, fmt.Errorf("空白断点行超过50万条，请核对分箱时长")
					}
					p.InterruptRows++
					out.Records = append(out.Records, Record{Subject: m.FirstSubject, Run: first.ID, Time: at, ContinuousInterrupt: true, Row: len(src.Records) + p.InterruptRows})
				}
			}
			appendReal(r)
			keptSecond++
		}
		if keptSecond == 0 {
			return nil, p, fmt.Errorf("BOX %s在第二份续接界点后没有有效记录，请核对该动物的实验范围", m.Box)
		}
		s := firstAnimals[m.Box]
		s.Count = 0
		s.Start = ""
		s.End = ""
		s.Run = first.ID
		out.Subjects = append(out.Subjects, s)
	}
	lo, hi := out.Records[0].Time, out.Records[0].Time
	for _, r := range out.Records {
		if r.Time.Before(lo) {
			lo = r.Time
		}
		if r.Time.After(hi) {
			hi = r.Time
		}
	}
	for i := range out.Subjects {
		for _, r := range out.Records {
			if r.Subject == out.Subjects[i].ID {
				out.Subjects[i].Count++
				if out.Subjects[i].Start == "" {
					out.Subjects[i].Start = stamp(r.Time)
				}
				out.Subjects[i].End = stamp(r.Time)
			}
		}
	}
	combined := first
	combined.TimeImport = nil
	combined.Start, combined.End, combined.Count = stamp(lo), stamp(hi), len(out.Records)
	combined.File = first.File + " + " + second.File
	combined.SHA256 = ""
	combined.InputIntakeMode, combined.FeedInputMode, combined.DrinkInputMode, combined.IntakeSuggestion = "interval", "interval", "interval", "interval"
	out.Runs = []Run{combined}
	p.OutputRows, p.OutputAnimals, p.Result, p.Ready = len(out.Records), len(out.Subjects), mergeTimeRange(lo, hi), true
	p.Warnings = append(p.Warnings, fmt.Sprintf("续接结果为同一批%d只动物的一个连续Run，不重编号BOX、不扩大动物样本量。", p.OutputAnimals))
	if p.InterruptRows > 0 {
		p.Warnings = append(p.Warnings, "断点行仅记录日期、时间、BOX和Continuous.Interrupt标记。所有测量值留空。")
	}
	out.Warnings = append(out.Warnings, p.Warnings...)
	p.AfterSVG = runTimelineSVGStyled(out, "run", c.PreviewAxis, c.FontFamily)
	return out, p, nil
}

func continuousCSV(d *Dataset, p ContinuousPreview) ([]byte, error) {
	b, e := preparedCSVExport(d, "interval", processingExportFormat(*d.Plan))
	if e != nil {
		return nil, e
	}
	meta := csvBytes([][]string{{"Continuous_Rule", p.Rule}, {"Continuous_Gap_Minutes", fmt.Sprint(p.GapMinutes)}, {"Continuous_Second_Cutoff", p.SecondCutoff}, {"Continuous_Mice", "same_animals_same_cages_confirmed"}})
	return append(meta, b[3:]...), nil
}

func continuousReport(d *Dataset, p ContinuousPreview) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "TSE TimePlot %s · Continuous runs\n首段：%s → %s\n第二段：%s → %s\n原始间隔：%s（%d秒）；自动方式：%s\n", Version, p.First.Start, p.First.End, p.Second.Start, p.Second.End, formatContinuousGap(p.GapSeconds), p.GapSeconds, p.Rule)
	b.WriteString("先检查文件时间先后、无跨段重叠、BOX集合及动物编号一致，并确认实际为同一批动物。笼位相同不能单凭程序证明生物学身份。\n间隔≤1h（含恰好1h）：保留真实日期。\n间隔>1h：第二段必须严格>24h；寻找其中第一次出现首段结束钟表时刻的时间界点，剔除该界点及以前的第二段记录，并将后续数据续接到首段末尾。\n")
	fmt.Fprintf(&b, "第二段裁切界点：%s；平移%.12g h\n输出按BOX数值升序，每个BOX按时间升序。\n按%g分钟分箱为续接后的空档填写时间和BOX，所有测量值留空。\n输入%d行；输出%d行；新增空白断点%d行；第二段剔除%d行；动物%d只\n结果：%s → %s；%.12g h\n", p.SecondCutoff, p.ShiftHours, p.InterruptStepMinutes, p.InputRows, p.OutputRows, p.InterruptRows, p.DiscardedSecondRows, p.OutputAnimals, p.Result.Start, p.Result.End, p.Result.Hours)
	for _, a := range p.Animals {
		fmt.Fprintf(&b, "BOX %s：%s (%s) ↔ %s (%s)\n", a.Box, a.FirstSubject, a.FirstAnimal, a.SecondSubject, a.SecondAnimal)
	}
	b.WriteString("真实记录的Source.DateTime/Source.Subject/Source.Run保留来源。Continuous.Interrupt=TRUE表示空白断点，FALSE表示真实行。原输入字节保留在包内input。\n")
	b.WriteString(strings.ReplaceAll(exportFormatDescription(*d.Plan), "每个源Run", "本次连续Run"))
	for _, w := range p.Warnings {
		fmt.Fprintf(&b, "- %s\n", w)
	}
	return []byte("\ufeff" + b.String())
}

func (a *app) handleContinuous(w http.ResponseWriter, r *http.Request, path string) {
	req := defaultContinuousRequest()
	if e := decodeBody(r, &req); e != nil {
		fail(w, e)
		return
	}
	src := a.sourceDataset()
	out, p, e := prepareContinuous(src, req)
	if e != nil {
		fail(w, e)
		return
	}
	if path == "api/continuous-preview" {
		jsonReply(w, p)
		return
	}
	if !p.Ready {
		fail(w, fmt.Errorf("%s", strings.Join(p.Errors, "；")))
		return
	}
	switch path {
	case "api/continuous-apply":
		a.mu.Lock()
		if a.sourceDatasetLocked() != src {
			a.mu.Unlock()
			fail(w, fmt.Errorf("原文件已变化，请重新预览"))
			return
		}
		if a.source == nil {
			a.source = src
		}
		a.data = out
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, out)
	case "api/continuous-csv":
		b, e := continuousCSV(out, p)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "continuous.csv", "text/csv; charset=utf-8")
		_, _ = w.Write(b)
	case "api/continuous-report":
		attachment(w, "continuous_report.txt", "text/plain; charset=utf-8")
		_, _ = w.Write(continuousReport(out, p))
	case "api/continuous-bundle":
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		put := func(name string, data []byte) error {
			f, e := z.Create(name)
			if e != nil {
				return e
			}
			_, e = f.Write(data)
			return e
		}
		csv, e := continuousCSV(out, p)
		if e != nil {
			fail(w, e)
			return
		}
		meta, _ := json.MarshalIndent(struct {
			Request ContinuousRequest
			Preview ContinuousPreview
		}{req, p}, "", "  ")
		files := map[string][]byte{"continuous.csv": csv, "continuous_report.txt": continuousReport(out, p), "continuous_plan.json": meta, "original_ranges.svg": []byte(p.BeforeSVG), "continuous_ranges.svg": []byte(p.AfterSVG)}
		for name, raw := range src.Inputs {
			files["input/"+filepath.Base(name)] = raw
		}
		for name, raw := range files {
			if e = put(name, raw); e != nil {
				fail(w, e)
				return
			}
		}
		if e = z.Close(); e != nil {
			fail(w, e)
			return
		}
		attachment(w, "continuous_runs.zip", "application/zip")
		_, _ = w.Write(b.Bytes())
	default:
		http.NotFound(w, r)
	}
}
