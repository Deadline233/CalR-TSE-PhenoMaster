package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The main table remains cleaned, unsmoothed measurements. This context stores
// identities and timing, never the deleted values or the original raw files.
type TimePlotState struct {
	Schema                        int
	Version, Reference, FilterKey string
	ForceAbsolute                 bool
	RunStarts                     map[string]time.Time
	Runs                          []Run
	Subjects                      []Subject
	Metrics                       []Metric
	SourceIntake                  map[string]map[string]string
	Config                        Config `json:"-"`
}

var timePlotRowColumns = []string{"TimePlot.InputTime", "TimePlot.Run", "TimePlot.Row", "TimePlot.Order"}

func timePlotSettingsKey(c Config) string {
	b, _ := json.Marshal(c)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func timePlotAbsolute(d *Dataset) bool {
	return d.Plan != nil || d.TimeState != nil && d.TimeState.ForceAbsolute
}

func timePlotRunStarts(d *Dataset) map[string]time.Time {
	starts := map[string]time.Time{}
	if d.TimeState != nil {
		for run, at := range d.TimeState.RunStarts {
			starts[run] = at
		}
	}
	for _, r := range d.Records {
		if at, ok := starts[r.Run]; !ok || r.Time.Before(at) {
			starts[r.Run] = r.Time
		}
	}
	return starts
}

func timePlotConfig(s *FilterSnapshot) Config {
	if s.PlotConfig != nil {
		return *s.PlotConfig
	}
	return s.Config
}

func newTimePlotState(s *FilterSnapshot) *TimePlotState {
	c := timePlotConfig(s)
	if timePlotAbsolute(s.Source) {
		c.Align, c.Offsets = "absolute", map[string]float64{}
	}
	_, ref, _ := alignData(s.Source, c)
	key, _ := filterSettingsKey(s.Source, c)
	state := &TimePlotState{Schema: 1, Version: Version, Reference: stamp(ref), FilterKey: key, ForceAbsolute: timePlotAbsolute(s.Source), RunStarts: timePlotRunStarts(s.Source), Runs: append([]Run(nil), s.Source.Runs...), Subjects: append([]Subject(nil), s.Source.Subjects...), Metrics: append([]Metric(nil), s.Source.Metrics...), SourceIntake: sourceIntakeModes(s.Source, c.IntakeMode), Config: c}
	for i := range state.Runs {
		state.Runs[i].TimeImport = nil
	}
	assign := map[string]Assignment{}
	for _, a := range c.Assignments {
		assign[a.ID] = a
	}
	for i := range state.Subjects {
		if a, ok := assign[state.Subjects[i].ID]; ok {
			state.Subjects[i].Group, state.Subjects[i].Mass = a.Group, a.Mass
		}
	}
	return state
}

// Scalars are readable CSV cells; compound values use JSON in one quoted cell.
// All persisted Config fields are written and required on import, so newly
// added controls cannot silently disappear from a saved drawing.
func timePlotHeader(s *TimePlotState) [][]string {
	ctx, _ := json.Marshal(s)
	ref, _ := time.Parse("2006-01-02 15:04:05", s.Reference)
	rows := [][]string{{"TimePlot.Schema", "1"}, {"TimePlot.Reference", s.Reference}, {"TimePlot.StartTime", stamp(ref.Add(time.Duration(s.Config.Start * float64(time.Hour))))}, {"TimePlot.EndTime", stamp(ref.Add(time.Duration(s.Config.End * float64(time.Hour))))}, {"TimePlot.CSVIntake", "interval"}, {"TimePlot.Context", string(ctx)}}
	v, typ := reflect.ValueOf(s.Config), reflect.TypeOf(s.Config)
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Tag.Get("json") == "-" {
			continue
		}
		field := v.Field(i)
		cell := ""
		switch field.Kind() {
		case reflect.String:
			cell = field.String()
		case reflect.Float64:
			cell = strconv.FormatFloat(field.Float(), 'g', -1, 64)
		case reflect.Int:
			cell = strconv.FormatInt(field.Int(), 10)
		case reflect.Bool:
			cell = strconv.FormatBool(field.Bool())
		case reflect.Ptr:
			if !field.IsNil() {
				cell = strconv.FormatFloat(field.Elem().Float(), 'g', -1, 64)
			}
		default:
			b, _ := json.Marshal(field.Interface())
			cell = string(b)
		}
		rows = append(rows, []string{"TimePlot." + f.Name, cell})
	}
	return rows
}

func parseTimePlotHeader(rows [][]string) (*TimePlotState, error) {
	values := map[string]string{}
	for _, row := range rows {
		if len(row) == 0 || !strings.HasPrefix(row[0], "TimePlot.") {
			continue
		}
		// Spreadsheet-style CSV writers may pad rows to the data table's width
		// or omit an empty value's trailing separator. Keep the value verbatim.
		cell := ""
		if len(row) >= 2 {
			cell = row[1]
			for _, extra := range row[2:] {
				if strings.TrimSpace(extra) != "" {
					return nil, fmt.Errorf("%s设置行只能包含字段和值，后面的列须为空白", row[0])
				}
			}
		}
		if _, ok := values[row[0]]; ok {
			return nil, fmt.Errorf("%s设置重复", row[0])
		}
		values[row[0]] = cell
	}
	if len(values) == 0 {
		return nil, nil
	}
	if values["TimePlot.Schema"] != "1" {
		return nil, fmt.Errorf("不支持或缺少TimePlot.Schema绘图设置版本")
	}
	state := &TimePlotState{}
	dec := json.NewDecoder(strings.NewReader(values["TimePlot.Context"]))
	dec.DisallowUnknownFields()
	if e := dec.Decode(state); e != nil {
		return nil, fmt.Errorf("TimePlot.Context无效：%w", e)
	}
	if state.Schema != 1 || len(state.RunStarts) == 0 || len(state.Runs) == 0 || len(state.Subjects) == 0 {
		return nil, fmt.Errorf("TimePlot.Context缺少批次、动物或时间参考")
	}
	if len(state.Runs) > 64 || len(state.Subjects) > 10000 {
		return nil, fmt.Errorf("TimePlot.Context批次或动物数量超出范围")
	}
	ref, e := time.Parse("2006-01-02 15:04:05", state.Reference)
	if e != nil {
		return nil, fmt.Errorf("TimePlot.Reference时间无效")
	}
	v, typ := reflect.ValueOf(&state.Config).Elem(), reflect.TypeOf(state.Config)
	known := map[string]bool{"TimePlot.Schema": true, "TimePlot.Reference": true, "TimePlot.StartTime": true, "TimePlot.EndTime": true, "TimePlot.CSVIntake": true, "TimePlot.Context": true}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if f.Tag.Get("json") == "-" {
			continue
		}
		key := "TimePlot." + f.Name
		known[key] = true
		cell, ok := values[key]
		if !ok && (f.Name == "ShowStartArrow" || f.Name == "StartArrowText") {
			continue
		}
		if !ok {
			return nil, fmt.Errorf("绘图设置缺少%s", key)
		}
		field := v.Field(i)
		var e error
		switch field.Kind() {
		case reflect.String:
			field.SetString(cell)
		case reflect.Float64:
			var n float64
			n, e = strconv.ParseFloat(cell, 64)
			if e == nil && !finite(n) {
				e = fmt.Errorf("必须为有限数值")
			}
			if e == nil {
				field.SetFloat(n)
			}
		case reflect.Int:
			var n int64
			n, e = strconv.ParseInt(cell, 10, 64)
			if e == nil {
				field.SetInt(n)
			}
		case reflect.Bool:
			cell = strings.ToLower(strings.TrimSpace(cell))
			if cell != "true" && cell != "false" {
				e = fmt.Errorf("必须为true或false")
			} else {
				field.SetBool(cell == "true")
			}
		case reflect.Ptr:
			if cell != "" {
				var n float64
				n, e = strconv.ParseFloat(cell, 64)
				if e == nil && !finite(n) {
					e = fmt.Errorf("必须为有限数值")
				}
				if e == nil {
					field.Set(reflect.ValueOf(&n))
				}
			}
		default:
			e = json.Unmarshal([]byte(cell), field.Addr().Interface())
		}
		if e != nil {
			return nil, fmt.Errorf("%s设置无效：%w", key, e)
		}
	}
	for key := range values {
		if !known[key] {
			return nil, fmt.Errorf("未知绘图设置%s", key)
		}
	}
	if !matchesSavedTime(values["TimePlot.Reference"], ref) || values["TimePlot.CSVIntake"] != "interval" {
		return nil, fmt.Errorf("绘图时间参考或CSV摄入类型声明不一致")
	}
	if e := state.Config.validate(); e != nil {
		return nil, fmt.Errorf("保存的绘图设置无效：%w", e)
	}
	for key, hours := range map[string]float64{"TimePlot.StartTime": state.Config.Start, "TimePlot.EndTime": state.Config.End} {
		if !matchesSavedTime(values[key], ref.Add(time.Duration(hours*float64(time.Hour)))) {
			return nil, fmt.Errorf("%s与起止小时设置不一致", key)
		}
	}
	return state, nil
}

// The readable timestamps can be formatted by a spreadsheet. Check them at
// their displayed precision; the exact analysis reference stays in Context.
func matchesSavedTime(cell string, expected time.Time) bool {
	cell = strings.TrimSpace(cell)
	for _, date := range []string{"2006-1-2", "2006/1/2"} {
		if at, err := time.Parse(date+" 15:04:05", cell); err == nil {
			return at.Equal(expected.Truncate(time.Second))
		}
		if at, err := time.Parse(date+" 15:04", cell); err == nil {
			return at.Equal(expected.Truncate(time.Minute))
		}
	}
	return false
}

func restoredTimePlotFilter(d *Dataset, c Config) *SharedFilter {
	if d.TimeState == nil {
		return nil
	}
	key, e := filterSettingsKey(d, c)
	if e != nil || key != d.TimeState.FilterKey {
		return nil
	}
	f := &SharedFilter{Good: map[string]map[string]bool{}}
	for _, r := range d.Records {
		good := map[string]bool{}
		for k, v := range r.Values {
			good[k] = finite(v)
		}
		f.Good[filterRecordKey(r)] = good
	}
	return f
}

// Used only for a standalone Time plots import. Data-processing tools can
// continue to read the same file as ordinary cleaned interval measurements.
func restoreTimePlotImport(d *Dataset) (bool, error) {
	var state *TimePlotState
	for _, run := range d.Runs {
		if run.TimeImport != nil {
			state = run.TimeImport
			break
		}
	}
	if state == nil {
		return false, nil
	}
	if len(d.Runs) != 1 {
		return false, fmt.Errorf("带Time plots绘图设置的结果CSV请单独导入以还原；合并多个文件请使用Data processing tools")
	}
	importedRun := d.Runs[0]
	templates := map[string]Subject{}
	runMap := map[string]Run{}
	for _, r := range state.Runs {
		if r.ID == "" || state.RunStarts[r.ID].IsZero() {
			return false, fmt.Errorf("保存的Run时间参考无效")
		}
		if _, ok := runMap[r.ID]; ok {
			return false, fmt.Errorf("保存的Run编号重复")
		}
		runMap[r.ID] = r
	}
	for _, s := range state.Subjects {
		if _, ok := runMap[s.Run]; !ok || s.ID == "" {
			return false, fmt.Errorf("保存的动物所属Run无效")
		}
		if _, ok := templates[s.ID]; ok {
			return false, fmt.Errorf("保存的动物ID重复")
		}
		templates[s.ID] = s
	}
	ids := map[string]string{}
	bodySubjects := map[string]Subject{}
	for _, s := range d.Subjects {
		original, ok := templates[s.Animal]
		if !ok {
			return false, fmt.Errorf("结果表动物%s不在绘图设置中", s.Animal)
		}
		ids[s.ID] = original.ID
		bodySubjects[original.ID] = s
	}
	seenOrder := map[int]bool{}
	var firstDay, anchor time.Time
	for _, at := range state.RunStarts {
		if firstDay.IsZero() || day(at).Before(firstDay) {
			firstDay = day(at)
		}
		if anchor.IsZero() || at.Before(anchor) {
			anchor = at
		}
	}
	for i := range d.Records {
		r := &d.Records[i]
		original := templates[ids[r.Subject]]
		if original.ID == "" || original.Run != r.PlotSourceRun || r.PlotInputTime.IsZero() || r.PlotOrder < 0 || seenOrder[r.PlotOrder] {
			return false, fmt.Errorf("TimePlot逐条时间/动物/批次/顺序字段不一致")
		}
		seenOrder[r.PlotOrder] = true
		shift := time.Duration(state.Config.Offsets[original.Run] * float64(time.Hour))
		if !state.ForceAbsolute {
			switch state.Config.Align {
			case "clock":
				shift += firstDay.Sub(day(state.RunStarts[original.Run]))
			case "elapsed":
				shift += anchor.Sub(state.RunStarts[original.Run])
			}
		} else {
			shift = 0
		}
		if !r.PlotInputTime.Add(shift).Truncate(time.Second).Equal(r.Time) {
			return false, fmt.Errorf("动物%s的Date/Time与TimePlot.InputTime对齐设置不一致", original.ID)
		}
		r.Subject, r.Run, r.Row, r.File = original.ID, original.Run, r.PlotSourceRow, importedRun.File
		r.Time = r.PlotInputTime
		// The UI retains the original source-intake choice. Known exported
		// increments prevent another counter difference under that choice.
		r.IntakeIntervals = map[string]*float64{}
		for _, k := range []string{"feed", "drink"} {
			if n, ok := r.Values[k]; ok {
				v := n
				r.IntakeIntervals[k] = &v
			} else {
				r.IntakeIntervals[k] = nil
			}
		}
	}
	sort.SliceStable(d.Records, func(i, j int) bool { return d.Records[i].PlotOrder < d.Records[j].PlotOrder })
	d.Subjects = nil
	d.Runs = nil
	for i, a := range state.Config.Assignments {
		if body, ok := bodySubjects[a.ID]; ok {
			state.Config.Assignments[i].Group, state.Config.Assignments[i].Mass = body.Group, body.Mass
		}
	}
	for _, original := range state.Subjects {
		if body, ok := bodySubjects[original.ID]; ok {
			original.Group, original.Mass, original.Cage = body.Group, body.Mass, body.Cage
		}
		original.File = importedRun.File
		original.Count = 0
		for _, r := range d.Records {
			if r.Subject == original.ID {
				original.Count++
				if original.Count == 1 {
					original.Start = stamp(r.Time)
				}
				original.End = stamp(r.Time)
			}
		}
		d.Subjects = append(d.Subjects, original)
	}
	for _, original := range state.Runs {
		original.TimeImport = nil
		original.File, original.SHA256, original.DateOrder = importedRun.File, importedRun.SHA256, "DMY"
		original.InputIntakeMode, original.FeedInputMode, original.DrinkInputMode, original.IntakeSuggestion = "interval", "interval", "interval", "interval"
		if modes := state.SourceIntake[original.ID]; modes != nil {
			original.InputIntakeMode = "auto"
			original.FeedInputMode, original.DrinkInputMode = modes["feed"], modes["drink"]
			if original.FeedInputMode == original.DrinkInputMode {
				original.IntakeSuggestion = original.FeedInputMode
			}
		}
		original.Count = 0
		for _, r := range d.Records {
			if r.Run == original.ID {
				if original.Count == 0 || stamp(r.Time) < original.Start {
					original.Start = stamp(r.Time)
				}
				if original.Count == 0 || stamp(r.Time) > original.End {
					original.End = stamp(r.Time)
				}
				original.Count++
			}
		}
		d.Runs = append(d.Runs, original)
	}
	d.Metrics = append([]Metric(nil), state.Metrics...)
	d.TimeState = state
	if _, e := selectedTimeMetrics(d, state.Config); e != nil {
		return false, e
	}
	for _, a := range state.Config.AnimalCurves {
		if _, ok := templates[a.ID]; !ok {
			return false, fmt.Errorf("保存的个体曲线动物不存在：%s", a.ID)
		}
	}
	d.Warnings = append(d.Warnings, "已恢复Time plots完整绘图设置、原动物ID、Run与时间参考。数据表是筛除后的间隔值；原摄入选项作为已保存设置还原，不再次差分。同一筛除设置不重新估计3SD；CSV不含已删除读数或时窗外数据。")
	return true, nil
}

func parseTimePlotRecord(r *Record, row, header []string) error {
	for _, key := range timePlotRowColumns {
		if idx(header, key) < 0 {
			return fmt.Errorf("恢复绘图缺少%s列", key)
		}
	}
	at, e := time.Parse(time.RFC3339Nano, value(row, idx(header, timePlotRowColumns[0])))
	if e != nil {
		return fmt.Errorf("TimePlot.InputTime无效")
	}
	r.PlotInputTime = at
	r.PlotSourceRun = value(row, idx(header, timePlotRowColumns[1]))
	r.PlotSourceRow, e = strconv.Atoi(value(row, idx(header, timePlotRowColumns[2])))
	if e != nil || r.PlotSourceRow < 0 {
		return fmt.Errorf("TimePlot.Row无效")
	}
	r.PlotOrder, e = strconv.Atoi(value(row, idx(header, timePlotRowColumns[3])))
	if e != nil || r.PlotOrder < 0 {
		return fmt.Errorf("TimePlot.Order无效")
	}
	return nil
}
