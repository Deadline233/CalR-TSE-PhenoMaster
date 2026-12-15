package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"time"
)

type DataSourceInfo struct {
	Mode, SnapshotID, SettingsHash, CreatedAt                   string
	Verified, FilterRERRange, RemoveOutliers                    bool
	InputRows, KeptRows, RemovedRows, MaskedCells, BoundaryRows int
	Start, End                                                  float64
	Metrics                                                     []string
}
type SharedFilter struct {
	Good               map[string]map[string]bool
	Excluded           []Exclusion
	ExcludedTimepoints []ExcludedTimepoint
}
type FilterSnapshot struct {
	PlotConfig *Config
	Source     *Dataset
	Config     Config
	Key        string
	Info       *DataSourceInfo
	Filter     *SharedFilter
	Rows       []alignedRecord
}

func filterRecordKey(r Record) string {
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d", r.Subject, r.Run, r.Time.UnixNano(), r.Row)
}

// Only fields that change retained measurements belong in the fingerprint.
// Rolling, plotting selections/colors, binning and the displayed metric do not.
func filterSettingsKey(d *Dataset, c Config) (string, error) {
	if d == nil {
		return "", fmt.Errorf("请先导入数据")
	}
	if timePlotAbsolute(d) {
		c.Align = "absolute"
		c.Offsets = map[string]float64{}
	}
	assignments := map[string]Assignment{}
	for _, s := range d.Subjects {
		assignments[s.ID] = Assignment{ID: s.ID, Group: s.Group, Mass: s.Mass}
	}
	for _, v := range c.Assignments {
		if _, ok := assignments[v.ID]; ok {
			assignments[v.ID] = v
		}
	}
	var ordered []Assignment
	for _, a := range assignments {
		ordered = append(ordered, a)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	key := struct {
		Start, End, Light, Dark        float64
		Align, IntakeMode              string
		Offsets                        map[string]float64
		FilterRERRange, RemoveOutliers bool
		Assignments                    []Assignment
	}{c.Start, c.End, c.Light, c.Dark, c.Align, c.IntakeMode, c.Offsets, c.FilterRERRange, c.RemoveOutliers, ordered}
	b, e := json.Marshal(key)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func dataSourceNote(info *DataSourceInfo) string {
	if info == nil {
		return ""
	}
	if info.Mode == "raw" {
		return "数据来源：用户手动确认使用未剔除原始数据；未应用Time plots快照、RER范围或±3SD筛除。"
	}
	note := ""
	if !info.FilterRERRange && !info.RemoveOutliers {
		note = "本次未启用RER范围或±3SD，未按异常规则删除数据。"
	}
	return note + fmt.Sprintf("数据来源：Time plots已核验的筛除快照 %s；时窗内%d行，剔除%d整行；沿用已计算的筛除阈值。", info.SnapshotID, info.InputRows, info.RemovedRows)
}

var dataSourceColumns = []string{"data_source", "filter_snapshot_id", "source_verified", "source_rows_removed", "source_cells_masked"}

func dataSourceFields(info *DataSourceInfo) []string {
	if info == nil {
		return []string{"unspecified", "", "false", "", ""}
	}
	return []string{info.Mode, info.SnapshotID, fmt.Sprint(info.Verified), fmt.Sprint(info.RemovedRows), fmt.Sprint(info.MaskedCells)}
}

// The inclusive QC endpoint is classified using the fixed thresholds estimated
// in the Time plots half-open analysis window, never by fitting new thresholds.
func boundaryGood(row alignedRecord, c Config, cuts map[phaseKey]bounds) map[string]bool {
	good := map[string]bool{}
	for k, v := range row.Values {
		good[k] = finite(v)
	}
	if c.FilterRERRange {
		if v, ok := row.Values["rer"]; ok && finite(v) && (v < rerRangeLower || v > rerRangeUpper) {
			for k := range good {
				good[k] = false
			}
			return good
		}
	}
	if c.RemoveOutliers {
		for k, v := range row.Values {
			cut, ok := cuts[phaseKey{row.Group, lightAt(sourceTime(row.Record), c), k}]
			if good[k] && ok && (v < cut.Low || v > cut.High) {
				for metric := range good {
					good[metric] = false
				}
				break
			}
		}
	}
	return good
}

func (a *app) publishFilterSnapshot(d *Dataset, out *Analysis) error {
	plot := out.Config
	if out.TimeRequest != nil {
		plot = *out.TimeRequest
	}
	plot.Align, plot.Offsets = out.Config.Align, out.Config.Offsets
	key, e := filterSettingsKey(d, out.Config)
	if e != nil {
		return e
	}
	a.mu.RLock()
	old := a.filterSnapshot
	same := old != nil && old.Source == d && old.Key == key
	a.mu.RUnlock()
	if same {
		a.mu.RLock()
		current := a.data == d && a.filterSnapshot == old
		a.mu.RUnlock()
		if current {
			info, e := a.stageTimeCSV(old, plot.GroupNames, plot)
			if e != nil {
				return e
			}
			out.DataSource, out.TemporaryCSV = old.Info, info
			return nil
		}
	}
	info := &DataSourceInfo{Mode: "filtered", SettingsHash: key, CreatedAt: time.Now().UTC().Format(time.RFC3339), Verified: true, FilterRERRange: out.Config.FilterRERRange, RemoveOutliers: out.Config.RemoveOutliers, InputRows: len(out.Readings), Start: out.Config.Start, End: out.Config.End}
	for _, m := range d.Metrics {
		info.Metrics = append(info.Metrics, m.Key)
	}
	secret := make([]byte, 12)
	if _, e = rand.Read(secret); e != nil {
		return e
	}
	info.SnapshotID = hex.EncodeToString(secret)
	filter := &SharedFilter{Good: map[string]map[string]bool{}, Excluded: append([]Exclusion(nil), out.Excluded...), ExcludedTimepoints: append([]ExcludedTimepoint(nil), out.ExcludedTimepoints...)}
	for _, row := range out.Readings {
		good := map[string]bool{}
		valid := 0
		masked := 0
		for k, v := range row.Values {
			good[k] = row.Good[k] && finite(v)
			if good[k] {
				valid++
			} else if finite(v) {
				masked++
			}
		}
		if valid > 0 {
			info.KeptRows++
			info.MaskedCells += masked
		} else {
			info.RemovedRows++
		}
		filter.Good[filterRecordKey(row.Record)] = good
	}
	inclusive := out.Config
	inclusive.End = math.Nextafter(inclusive.End, math.Inf(1))
	boundary, _, _ := alignData(d, inclusive)
	for _, row := range boundary {
		if row.X >= out.Config.End {
			filter.Good[filterRecordKey(row.Record)] = boundaryGood(row, out.Config, out.FilterCuts)
			info.BoundaryRows++
		}
	}
	snapshot := &FilterSnapshot{Source: d, Config: out.Config, Key: key, Info: info, Filter: filter, Rows: out.Readings}
	a.mu.Lock()
	if a.data != d {
		a.mu.Unlock()
		return fmt.Errorf("导入或Combine结果已变化，请重新运行Time plots")
	}
	a.clearFilterSnapshotLocked()
	a.filterSnapshot = snapshot
	a.mu.Unlock()
	csv, e := a.stageTimeCSV(snapshot, plot.GroupNames, plot)
	if e != nil {
		return e
	}
	out.DataSource, out.TemporaryCSV = info, csv
	return nil
}

func (a *app) getFilterSnapshot(id string) (*FilterSnapshot, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	s := a.filterSnapshot
	if s == nil || s.Source != a.data {
		return nil, fmt.Errorf("请先完成Time plots分析并确认筛除结果，再运行Box plots或Quality Control；如确需未剔除原始数据，请手动勾选对应选项")
	}
	if id == "" || s.Info.SnapshotID != id {
		return nil, fmt.Errorf("Time plots筛除快照缺失或已更新，请重新分析并使用最新结果")
	}
	return s, nil
}

func (a *app) selectAnalysisData(c Config, raw bool, id string) (*Dataset, Config, error) {
	if raw {
		d := a.dataset()
		if d == nil {
			return nil, c, fmt.Errorf("请先导入数据")
		}
		c.FilterRERRange = false
		c.RemoveOutliers = false
		copy := *d
		copy.FilterData = nil
		copy.DataSource = &DataSourceInfo{Mode: "raw", Verified: true, Start: c.Start, End: c.End}
		return &copy, c, nil
	}
	s, e := a.getFilterSnapshot(id)
	if e != nil {
		return nil, c, e
	}
	key, e := filterSettingsKey(s.Source, c)
	if e != nil {
		return nil, c, e
	}
	if key != s.Key {
		return nil, c, fmt.Errorf("分析时窗、分组、体重、光周期、摄入模式或筛除设置已更改；请先重新运行Time plots，禁止使用陈旧筛除数据")
	}
	copy := *s.Source
	copy.FilterData = s.Filter
	copy.DataSource = s.Info
	return &copy, c, nil
}

// CSV counts describe exported rows, including Non retention. The filtering
// DataSourceInfo continues to count A/B rows only.
type CSVExportCounts struct {
	ExportRows, ExportAnimals, NonRows, NonAnimals int
}

func cleanedSnapshotCSV(s *FilterSnapshot) ([]byte, error) {
	b, _, e := buildTimeCSV(s)
	return b, e
}
func buildTimeCSV(s *FilterSnapshot) ([]byte, CSVExportCounts, error) {
	d := *s.Source
	d.TimeExport = newTimePlotState(s)
	d.Records, d.Subjects = nil, nil
	order := map[string]int{}
	for i, r := range s.Source.Records {
		order[filterRecordKey(r)] = i
	}
	counts := CSVExportCounts{}
	used := map[string]bool{}
	gapBefore := map[string]bool{}
	appendRow := func(row alignedRecord, values map[string]float64, gap bool) {
		r := row.Record
		r.PlotInputTime, r.PlotOrder = row.Time, order[filterRecordKey(row.Record)]
		r.Values, r.FilterGapBefore, r.Time = values, gap, row.Aligned
		if r.OriginalTime.IsZero() {
			r.OriginalTime = sourceTime(row.Record)
		}
		if r.SourceSubject == "" {
			r.SourceSubject = row.Subject
		}
		d.Records = append(d.Records, r)
		if !r.ContinuousInterrupt {
			used[r.Subject] = true
		}
	}
	for _, row := range s.Rows {
		key := row.Subject + "\x00" + row.Run
		gapBefore[key] = gapBefore[key] || row.FilterGapBefore
		if row.ContinuousInterrupt {
			appendRow(row, nil, false)
			gapBefore[key] = true
			continue
		}
		values := map[string]float64{}
		for k, v := range row.Values {
			if row.Good[k] && finite(v) {
				values[k] = v
			}
		}
		if len(values) == 0 {
			gapBefore[key] = true
			continue
		}
		appendRow(row, values, gapBefore[key])
		gapBefore[key] = false
	}
	assign := map[string]Assignment{}
	for _, subject := range s.Source.Subjects {
		assign[subject.ID] = Assignment{ID: subject.ID, Group: subject.Group, Mass: subject.Mass}
	}
	for _, v := range s.Config.Assignments {
		if _, ok := assign[v.ID]; ok {
			assign[v.ID] = v
		}
	}
	// Non has no A/B distribution and must not contribute to any A/B threshold.
	// Retain its source readings within the same window, with the same alignment
	// and full-source interval conversion, without inventing a third-group test.
	nonConfig := s.Config
	nonConfig.Assignments = nil
	for _, subject := range s.Source.Subjects {
		v := assign[subject.ID]
		v.Group = -1
		if assign[subject.ID].Group < 0 {
			v.Group = 0
		}
		nonConfig.Assignments = append(nonConfig.Assignments, v)
	}
	nonRows, _, _ := alignData(s.Source, nonConfig)
	for _, row := range nonRows {
		values := map[string]float64{}
		for k, v := range row.Values {
			if finite(v) {
				values[k] = v
			}
		}
		appendRow(row, values, row.FilterGapBefore)
	}
	kept := d.Records[:0]
	for _, row := range d.Records {
		if row.ContinuousInterrupt && !used[row.Subject] {
			continue // No matching animal measurement in this export window.
		}
		kept = append(kept, row)
		if assign[row.Subject].Group < 0 {
			counts.NonRows++
		}
	}
	d.Records = kept
	for _, subject := range s.Source.Subjects {
		if !used[subject.ID] {
			continue
		}
		v := assign[subject.ID]
		subject.Group, subject.Mass = v.Group, v.Mass
		d.Subjects = append(d.Subjects, subject)
		if v.Group < 0 {
			counts.NonAnimals++
		}
	}
	counts.ExportRows, counts.ExportAnimals = len(d.Records), len(d.Subjects)
	if counts.ExportRows == 0 {
		return nil, counts, fmt.Errorf("当前时窗内没有可导出的A/B有效读数或Non留存记录")
	}
	payload := preparedCSVGroups(&d, "interval", &s.Config.GroupNames)
	metaRows := timePlotHeader(d.TimeExport)
	if s.Info != nil {
		metaRows = append(metaRows, [][]string{
			{"Filter_Source", "Time plots", s.Info.SnapshotID, s.Info.SettingsHash},
			{"Filter_Window_h", fmt.Sprint(s.Config.Start), fmt.Sprint(s.Config.End), "[start,end)"},
			{"Filter_Rules", "RER_range", fmt.Sprint(s.Config.FilterRERRange), "three_SD", fmt.Sprint(s.Config.RemoveOutliers), "A/B only"},
			{"Filter_Intake_Mode", "interval"},
			{"Export_Group_Codes", "0=A", "1=B", "2=Non"},
			{"Export_Non_Mode", "retained_unfiltered", "within_analysis_window", "excluded_from_A_B_analysis"},
			{"Export_Row_Counts", "A_B_filtered", fmt.Sprint(counts.ExportRows - counts.NonRows), "Non_retained", fmt.Sprint(counts.NonRows), "total", fmt.Sprint(counts.ExportRows)},
		}...)
	}
	meta := csvBytes(metaRows)
	return append(meta, payload[3:]...), counts, nil
}
