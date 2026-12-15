package main

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

type MergeTimeRange struct {
	Start, End string
	Hours      float64
	Duration   string
}
type CombineWindow struct {
	RunSelections    []RunTimeSelection
	Mode, AnchorDate string
	Extent           *MergeTimeRange
	Overlap          *MergeTimeRange
	Selected         *MergeTimeRange
	Actual           *MergeTimeRange
}

func mergeTimeRange(a, b time.Time) *MergeTimeRange {
	return &MergeTimeRange{Start: stamp(a), End: stamp(b), Hours: b.Sub(a).Hours(), Duration: elapsedLabel(b.Sub(a).Hours())}
}
func mergeDateTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if t, e := time.Parse(layout, strings.TrimSpace(s)); e == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("请填写完整的合并日期时间，例如2026-10-16 08:00:00")
}
func cropCombineWindow(records []Record, c RunToolsConfig, p *RunPreview, anchor time.Time, windowOnly bool) ([]Record, error) {
	w := &CombineWindow{Mode: c.CombineRange, AnchorDate: anchor.Format("2006-01-02")}
	p.Window = w
	var lo, hi, unionLo, unionHi time.Time
	for i, change := range p.Changes {
		a, _ := time.Parse("2006-01-02 15:04:05", change.AlignedStart)
		b, _ := time.Parse("2006-01-02 15:04:05", change.AlignedEnd)
		if i == 0 {
			lo, hi, unionLo, unionHi = a, b, a, b
		} else {
			if a.After(lo) {
				lo = a
			}
			if b.Before(hi) {
				hi = b
			}
			if a.Before(unionLo) {
				unionLo = a
			}
			if b.After(unionHi) {
				unionHi = b
			}
		}
	}
	w.Extent = mergeTimeRange(unionLo, unionHi)
	if hi.After(lo) {
		w.Overlap = mergeTimeRange(lo, hi)
	}
	var start, end time.Time
	var err error
	if c.Mode == "crop" && c.CombineRange == "custom" {
		// Independent original-calendar crop windows are resolved per Run.
	} else if c.CombineRange == "overlap" {
		if w.Overlap == nil {
			err = fmt.Errorf("所选Run对齐后没有正时长的共同重叠范围；请调整源窗口或改用自定义合并时间")
		} else {
			start, end = lo, hi
		}
	} else {
		start, err = mergeDateTime(c.CustomStart)
		if err == nil {
			end, err = mergeDateTime(c.CustomEnd)
		}
		if err == nil && !end.After(start) {
			err = fmt.Errorf("合并结束日期时间必须晚于开始日期时间")
		}
	}
	if err != nil {
		p.Ready = false
		if windowOnly {
			p.WindowError = err.Error()
			return records, nil
		}
		return nil, err
	}
	if !start.IsZero() {
		w.Selected = mergeTimeRange(start, end)
	}
	selections, selectionError := resolveRunTimeSelections(c, p, anchor)
	if selectionError != nil {
		p.WindowError = selectionError.Error()
		p.Ready = false
		p.NeedsSelection = true
		if windowOnly {
			return records, nil
		}
		return nil, selectionError
	}
	if windowOnly {
		return records, nil
	}
	// This final calendar window includes both endpoints. Existing per-run hour
	// crop controls remain half-open and are applied before alignment.
	kept := records[:0]
	counts := map[string]int{}
	dropped := map[string]int{}
	var actualLo, actualHi time.Time
	for _, r := range records {
		selection := selections[r.Run]
		original := r.Time.Add(-selection.BaseShift)
		if original.Before(selection.Start) || original.After(selection.End) {
			dropped[r.Run]++
			p.CroppedRows++
			continue
		}
		r.Time = original.Add(selection.FinalShift)
		kept = append(kept, r)
		counts[r.Run]++
		if actualLo.IsZero() || r.Time.Before(actualLo) {
			actualLo = r.Time
		}
		if actualHi.IsZero() || r.Time.After(actualHi) {
			actualHi = r.Time
		}
	}
	for i := range p.Changes {
		p.Changes[i].WindowCroppedRows = dropped[p.Changes[i].Run]
		if counts[p.Changes[i].Run] == 0 {
			return nil, fmt.Errorf("合并范围内%s没有记录；请调整日期时间，确保每个选中的Run均保留数据", p.Changes[i].Run)
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("指定的合并范围内没有记录")
	}
	w.Actual = mergeTimeRange(actualLo, actualHi)
	return kept, nil
}

func runProcessingReport(src, out *Dataset, c RunToolsConfig, p RunPreview) []byte {
	if c.Mode == "crop" {
		return cropProcessingReport(src, out, c, p)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "TSE TimePlot %s 数据处理说明\n生成时间：%s\n\n", Version, time.Now().Format(time.RFC3339))
	fmt.Fprintf(&b, "一、处理方式\n模式：%s\n", c.Mode)
	alignment := map[string]string{"clock": "将较新Run的起始日期平移到所选Run最早的起始日期，保留钟表时刻和持续时间（整数天平移）", "elapsed": "各Run或片段起点归零，参考最早Run起点", "absolute": "保留原始绝对日期先后"}[c.Alignment]
	if c.Mode == "continuous" {
		alignment = map[string]string{"calendar": "按原日期续接，保留真实间隔", "append": "按所选顺序首尾续接，后段首点置于前段末点后一个采样间隔"}[c.Stitch]
	} else if c.Mode == "split" && c.Alignment == "clock" {
		alignment = "将片段首点所在日期平移到源Run起始日期，保留钟表时刻"
	}
	fmt.Fprintf(&b, "时间对齐：%s\n", alignment)
	if c.Mode == "combine" && p.Window != nil {
		w := p.Window
		fmt.Fprintf(&b, "起始日期参考：%s\n", w.AnchorDate)
		label := map[string]string{"overlap": "最大重叠时间合并（所有选中Run范围的交集）", "custom": "自定义合并时间"}[c.CombineRange]
		fmt.Fprintf(&b, "合并范围选项：%s\n", label)
		if w.Overlap != nil {
			fmt.Fprintf(&b, "最大共同重叠：%s 至 %s；%s；精确时长 %.12g 小时\n", w.Overlap.Start, w.Overlap.End, w.Overlap.Duration, w.Overlap.Hours)
		} else {
			b.WriteString("最大共同重叠：无正时长共同范围\n")
		}
		if w.Selected != nil {
			fmt.Fprintf(&b, "最终筛选范围：[%s, %s]（起止端点均保留）\n合并总时长：%s；精确时长 %.12g 小时（结束减开始，不额外增加采样间隔）\n", w.Selected.Start, w.Selected.End, w.Selected.Duration, w.Selected.Hours)
		}
		if w.Actual != nil {
			fmt.Fprintf(&b, "结果实际首末记录：%s 至 %s；%s\n", w.Actual.Start, w.Actual.End, w.Actual.Duration)
		}
		b.WriteString("只保留最终范围内原有记录，不插值、不补零、不重采样；两个Run不要求逐秒时间戳完全相同。内部缺失仍保留为缺失。\n")
		for _, s := range w.RunSelections {
			fmt.Fprintf(&b, "Run %s：源可用%s → %s（%.12g h）；明确选用%s → %s；需确认=%t，已确认=%t；分析时间%s → %s\n", s.Run, s.Available.Start, s.Available.End, s.Available.Hours, s.Start, s.End, s.Required, s.Confirmed, s.AlignedStart, s.AlignedEnd)
		}
	}
	if c.Mode == "continuous" {
		fmt.Fprintf(&b, "续接方式：%s；重叠策略：%s；n按核对的目标动物计数。\n", c.Stitch, c.Overlap)
	}
	if c.Mode == "split" {
		fmt.Fprintf(&b, "拆分源：%s；当前片段编号：%d；同鼠不同片段不作为独立动物。\n", c.SplitRun, c.ActiveSplit+1)
	}
	fmt.Fprintf(&b, "\n二、输入及各Run处理\n源小时裁剪使用[开始,结束)，先裁剪、再对齐、最后按合并日期时间范围筛选。\n")
	runMap := map[string]Run{}
	modes := sourceIntakeModes(src, c.IntakeMode)
	for _, r := range src.Runs {
		runMap[r.ID] = r
	}
	for _, change := range p.Changes {
		r := runMap[change.Run]
		fmt.Fprintf(&b, "\nRun：%s；文件：%s\n原始范围：%s 至 %s\n原始首末跨度：%s\n采样间隔中位数：%.12g min；日期格式：%s；编码：%s\n", change.Run, change.File, change.BeforeStart, change.BeforeEnd, elapsedLabel(mustTime(change.BeforeEnd).Sub(mustTime(change.BeforeStart)).Hours()), r.Interval, r.DateOrder, r.Encoding)
		hash := r.SHA256
		if hash == "" {
			if data, ok := src.Inputs[change.File]; ok {
				hash = fmt.Sprintf("%x", sha256.Sum256(data))
			}
		}
		fmt.Fprintf(&b, "输入SHA256：%s\n", hash)
		fmt.Fprintf(&b, "读取格式：%s；进食模式：%s；饮水模式：%s\n", r.Format, modes[r.ID]["feed"], modes[r.ID]["drink"])
		for _, choice := range c.Runs {
			if choice.ID == change.Run {
				fmt.Fprintf(&b, "源小时窗口：[%.12g, %.12g) h；附加偏移：%.12g h\n", choice.Start, choice.End, choice.Offset)
				break
			}
		}
		fmt.Fprintf(&b, "实际总平移：%.12g h（%.12g天）\n对齐后、最终筛选前：%s 至 %s\n结果记录范围：%s 至 %s\n读入记录：%d；源小时裁剪剔除：%d；最终合并窗口剔除：%d；保留：%d\n", change.ShiftHours, change.ShiftHours/24, change.AlignedStart, change.AlignedEnd, change.AfterStart, change.AfterEnd, change.InputRows, change.SourceCroppedRows, change.WindowCroppedRows, change.RetainedRows)
		if change.AdditionalShiftHours != 0 {
			fmt.Fprintf(&b, "初始对齐范围：%s 至 %s；所选源日期造成额外平移%.12g h\n", change.NominalAlignedStart, change.NominalAlignedEnd, change.AdditionalShiftHours)
		}
	}
	fmt.Fprintf(&b, "\n三、总体结果及CSV约定\n所选Run读入总行数：%d\n结果总行数：%d\n裁剪剔除总行数：%d；连续续接重叠处理行数：%d\n动物数：%d → %d\n", p.InputRows, p.OutputRows, p.CroppedRows, p.OverlapRows, p.InputAnimals, p.OutputAnimals)
	if c.Mode == "combine" {
		b.WriteString("Combine保留每个Run独立动物身份；相同笼号或编号不会合并为同一只鼠。分组与体重沿用当前填写值。\n")
	} else if c.Mode == "continuous" {
		b.WriteString("Continuous按指定映射合并同鼠身份，沿用目标动物的分组与体重，不将同鼠多文件作为多只动物。\n")
	} else {
		b.WriteString("Split保留源动物身份、分组和体重，每次只分析当前片段。\n")
	}
	if c.Mode == "combine" {
		b.WriteString("\nBOX编号对应表（按源Run原始开始时间；同起始时间按界面顺序）：\n最早Run的原BOX保留，后续Run从其最大BOX+1连续分配；每个Run内按数值BOX排序。映射按源动物表一次确定，裁剪不压缩编号。\nCSV顶部动物/体重表及主数据表的BOX同步采用结果编号；Animal No.保留带Run前缀的动物身份，分组、体重和实测值不随BOX重新分配。\n")
		for _, m := range p.BoxRenumbering {
			state := "保留记录"
			if !m.Retained {
				state = "本窗口无保留记录；编号预留"
			}
			fmt.Fprintf(&b, "第%d批 %s [%s]；动物 %s；BOX %s -> %s；%s\n", m.RunOrder, m.Run, m.File, m.Subject, m.OriginalBox, m.CombinedBox, state)
		}
	}
	b.WriteString("原始输入字节不修改。结果Date/Time为整理后日期时间；Source.DateTime/Source.Subject/Source.Run为原始来源。\nCSV为本程序可重新导入的TSE兼容规范表，气体用mL/h，Heat用kcal/h，动物编号带Run前缀以避免重复。\n")
	if c.IntakeMode == "per-run" {
		b.WriteString("源进食/饮水模式：按各源文件与变量分别处理（具体模式见每Run记录）。累计通道在每鼠每原Run内作差，首条及计数器下降处为空；增量通道保留增量。先转换为间隔增量，再按各导出通道设置表示，不跨Run差分。\n")
	} else if c.IntakeMode == "cumulative" {
		b.WriteString("源进食/饮水模式：累计值。导出时对每鼠、每原Run内保留的相邻记录作差，首条及计数器下降/重置处为空；不跨Run求差。先得到每采样间隔增量（g/mL），再按导出设置表示。\n")
	} else {
		b.WriteString("源进食/饮水模式：每采样间隔增量，保留增量值；未换算为每小时摄入量。\n")
	}
	b.WriteString("本次整理不执行RER范围或±3SD质量筛除，不按体重归一化，也不进行组间统计或批次校正；这些由后续分析设置决定。\n")
	b.WriteString(exportFormatDescription(c))
	if len(out.Warnings) > 0 {
		b.WriteString("\n四、导入及处理提示\n")
		for _, s := range uniqueStrings(out.Warnings) {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	return []byte("\ufeff" + b.String())
}
func mustTime(s string) time.Time {
	t, _ := time.Parse("2006-01-02 15:04:05", s)
	return t
}
