package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

func defaultCropTools() RunToolsConfig {
	c := defaultRunTools()
	c.Mode = "crop"
	c.IntakeMode = "per-run"
	c.FontFamily = "Arial"
	return c
}

func cropRunDataset(d *Dataset, run string) (*Dataset, error) {
	if run == "" && len(d.Runs) == 1 {
		run = d.Runs[0].ID
	}
	var rows []Record
	for _, r := range d.Records {
		if r.Run == run {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("请选择一个有保留记录的Run导出CSV")
	}
	return datasetWithProcessingRows(d, rows), nil
}
func runOverviewCSV(o *RunOverview) []byte {
	rows := [][]string{{"run", "file", "start", "end", "test_hours_end_minus_start", "sample_interval_minutes", "longest_sample_gap_minutes", "rows", "animals", "unique_timestamps"}}
	for _, r := range o.Runs {
		rows = append(rows, []string{r.Run, r.File, r.Start, r.End, fmt.Sprint(r.Hours), fmt.Sprint(r.IntervalMinutes), fmt.Sprint(r.LongestSampleGapMinutes), fmt.Sprint(r.Rows), fmt.Sprint(r.Animals), fmt.Sprint(r.UniqueTimestamps)})
	}
	return csvBytes(rows)
}
func runGapsCSV(o *RunOverview) []byte {
	rows := [][]string{{"previous_run", "next_run", "previous_end", "next_start", "signed_start_minus_previous_end_h", "positive_gap_h", "actual_overlap_h"}}
	for _, r := range o.Gaps {
		rows = append(rows, []string{r.From, r.To, r.FromEnd, r.ToStart, fmt.Sprint(r.SignedHours), fmt.Sprint(r.GapHours), fmt.Sprint(r.OverlapHours)})
	}
	return csvBytes(rows)
}
func cropProcessingReport(src, out *Dataset, c RunToolsConfig, p RunPreview) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "TSE TimePlot %s · Crop runs处理说明\n生成时间：%s\n源文件指纹：%s\n\n", Version, time.Now().In(time.FixedZone("UTC+08", 8*3600)).Format(time.RFC3339), sourceFingerprint(src))
	o := makeRunOverview(src)
	fmt.Fprintf(&b, "一、原始导入范围\nRun数%d；动物%d；记录%d\n", o.RunCount, o.Animals, o.Rows)
	if o.Calendar != nil {
		fmt.Fprintf(&b, "整体日历跨度：%s → %s；%.12g h\n各Run测试时长之和：%.12g h；各Run首末范围并集：%.12g h\n", o.Calendar.Start, o.Calendar.End, o.Calendar.Hours, o.TotalRunHours, o.UnionRunHours)
	}
	b.WriteString("测试总时长按末次−首次，不额外加一个采样周期，不乘动物数；并集不重复计算日历重叠。内部缺测不等于连续实测，另列采样间隔与最长缺口。Run间隔按原始开始时间排序后相邻Run计算。\n")
	for _, r := range o.Runs {
		fmt.Fprintf(&b, "%s %s：%s → %s；测试%.12g h；采样中位%.12g min；最长相邻采样缺口%.12g min\n", r.Run, r.File, r.Start, r.End, r.Hours, r.IntervalMinutes, r.LongestSampleGapMinutes)
	}
	for _, g := range o.Gaps {
		fmt.Fprintf(&b, "%s → %s：后者起点−前者终点 %.12g h；正间隔%.12g h；实际相交%.12g h\n", g.From, g.To, g.SignedHours, g.GapHours, g.OverlapHours)
	}
	fmt.Fprintf(&b, "\n二、裁切规则\n模式%s；应用到分析的对齐方式%s\n比最大共同窗口多至少24h（含48h与24h相差24h）时，必须明确确认该Run的源裁切时段；按钟表对齐只允许整天平移。自定义模式逐Run指定源日期时间。裁切起止均包含，只保留已有记录，不补点、不补零。\n", c.CombineRange, c.Alignment)
	b.WriteString("自定义裁切可选起始+结束、起始+时长、结束+时长，另一项自动计算；时长单位h，时间精确到整秒。仅纳入一个Run时只采用自定义模式并保留原始日期。\n")
	if p.Window != nil {
		if p.Window.Overlap != nil {
			w := p.Window.Overlap
			fmt.Fprintf(&b, "初始对齐后的最大共同窗：%s → %s；%.12g h\n", w.Start, w.End, w.Hours)
		}
		for _, s := range p.Window.RunSelections {
			fmt.Fprintf(&b, "%s [%s]：可用%s → %s；源裁切[%s, %s]；应用到分析[%s, %s]；需确认=%t，已确认=%t\n", s.Run, s.File, s.Available.Start, s.Available.End, s.Start, s.End, s.AlignedStart, s.AlignedEnd, s.Required, s.Confirmed)
		}
	}
	modes := sourceIntakeModes(src, c.SourceIntakeMode)
	for _, r := range src.Runs {
		fmt.Fprintf(&b, "输入%s：SHA256=%s；日期%s；编码%s；feed=%s，drink=%s\n", r.ID, r.SHA256, r.DateOrder, r.Encoding, modes[r.ID]["feed"], modes[r.ID]["drink"])
	}
	for _, r := range p.Changes {
		fmt.Fprintf(&b, "结果%s：源小时裁剪%d行；最终窗口剔除%d行；保留%d行；分析总平移%.12g h\n", r.Run, r.SourceCroppedRows, r.WindowCroppedRows, r.RetainedRows, r.ShiftHours)
	}
	fmt.Fprintf(&b, "\n三、结果及导出\n结果%d行、%d只动物；总裁剪%d行。\n", p.OutputRows, p.OutputAnimals, p.CroppedRows)
	b.WriteString("Crop不合并动物身份，不重新分配BOX。每个cropped_Rxx.csv保留本次导入文件的原日期时间；分析范围图及应用到Time plots使用所选对齐方式。Source.DateTime/Subject/Run保留更早来源信息。内部摄入在完整源记录中转换为间隔增量后裁切；CSV再按各导出通道设置表示。首条无前值或计数器下降为空。\n原始输入字节保留在包内input。应用或恢复原始数据后，Time plots筛除快照失效，须重新分析；本裁切不执行异常筛除或组间统计。\n")
	b.WriteString(exportFormatDescription(c))
	for _, w := range uniqueStrings(append(append([]string(nil), src.Warnings...), p.Warnings...)) {
		fmt.Fprintf(&b, "- %s\n", w)
	}
	return []byte("\ufeff" + b.String())
}
func cropBundle(src, out *Dataset, p RunPreview) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	put := func(name string, data []byte) error {
		w, e := z.Create(name)
		if e != nil {
			return e
		}
		_, e = w.Write(data)
		return e
	}
	original := cropOriginalDates(out, p)
	for _, r := range original.Runs {
		one, e := cropRunDataset(original, r.ID)
		if e != nil {
			return nil, e
		}
		payload, exportErr := preparedCSVExport(one, "interval", processingExportFormat(*out.Plan))
		if exportErr != nil {
			return nil, exportErr
		}
		if e = put("cropped_"+r.ID+".csv", payload); e != nil {
			return nil, e
		}
	}
	meta, _ := json.MarshalIndent(struct {
		Plan   *RunToolsConfig
		Report RunPreview
	}{out.Plan, p}, "", "  ")
	for _, f := range []struct {
		name string
		data []byte
	}{{"processing_report.txt", cropProcessingReport(src, out, *out.Plan, p)}, {"crop_plan.json", meta}, {"run_spans.csv", runOverviewCSV(makeRunOverview(src))}, {"run_gaps.csv", runGapsCSV(makeRunOverview(src))}, {"original_ranges.svg", []byte(p.BeforeSVG)}, {"cropped_ranges.svg", []byte(p.AfterSVG)}, {"analysis_ranges.svg", []byte(runTimelineSVGStyled(out, out.Plan.PreviewBy, out.Plan.PreviewAxis, out.Plan.FontFamily))}} {
		if e := put(f.name, f.data); e != nil {
			return nil, e
		}
	}
	for name, data := range src.Inputs {
		if e := put("input/"+filepath.Base(name), data); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

func (a *app) handleCropRuns(w http.ResponseWriter, r *http.Request, path string) {
	src := a.sourceDataset()
	if src == nil {
		fail(w, fmt.Errorf("请先在Crop runs导入1–32个Run文件"))
		return
	}
	request := struct {
		RunToolsConfig
		ExportRun string
	}{RunToolsConfig: defaultCropTools()}
	if e := decodeBody(r, &request); e != nil {
		fail(w, e)
		return
	}
	c := request.RunToolsConfig
	c.Mode = "crop"
	if path == "api/crop-reset" {
		if c.SourceHash != "" && c.SourceHash != sourceFingerprint(src) {
			fail(w, fmt.Errorf("原始导入已变化，请刷新裁切范围"))
			return
		}
		a.mu.Lock()
		if a.sourceDatasetLocked() != src {
			a.mu.Unlock()
			fail(w, fmt.Errorf("原始导入已变化"))
			return
		}
		a.data = src
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, src)
		return
	}
	if path == "api/crop-window" {
		_, p, e := prepareRunsInternal(src, c, true)
		if e != nil {
			fail(w, e)
			return
		}
		jsonReply(w, p)
		return
	}
	out, p, e := prepareRuns(src, c)
	if e != nil {
		fail(w, e)
		return
	}
	switch path {
	case "api/crop-preview":
		jsonReply(w, p)
	case "api/crop-apply":
		a.mu.Lock()
		if a.sourceDatasetLocked() != src {
			a.mu.Unlock()
			fail(w, fmt.Errorf("原始文件已变化，请重新预览裁切"))
			return
		}
		if a.source == nil {
			a.source = src
		}
		a.data = out
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, out)
	case "api/crop-csv":
		one, e := cropRunDataset(cropOriginalDates(out, p), request.ExportRun)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "cropped_"+one.Runs[0].ID+".csv", "text/csv; charset=utf-8")
		payload, e := preparedCSVExport(one, "interval", processingExportFormat(*out.Plan))
		if e != nil {
			fail(w, e)
			return
		}
		_, _ = w.Write(payload)
	case "api/crop-report":
		attachment(w, "crop_processing_report.txt", "text/plain; charset=utf-8")
		_, _ = w.Write(cropProcessingReport(src, out, *out.Plan, p))
	case "api/crop-bundle":
		data, e := cropBundle(src, out, p)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "cropped_runs.zip", "application/zip")
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}
func (a *app) sourceDatasetLocked() *Dataset {
	if a.source != nil {
		return a.source
	}
	return a.data
}
