package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed ui.html
var ui []byte

type app struct {
	interfaceText       interfaceTextStore
	filterSnapshot      *FilterSnapshot
	timeCSV             *temporaryTimeCSV
	csvTempDir          string
	saveDialogMu        sync.Mutex
	csvPickPath         func() (string, error)
	exportPickPath      func(string) (string, error)
	exportPickDirectory func() (string, error)
	mu                  sync.RWMutex
	data                *Dataset
	source              *Dataset
	token, host         string
	server              *http.Server
	pages               *pageLifetime
}

func jsonReply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(400)
	_ = json.NewEncoder(w).Encode(map[string]string{"Error": e.Error()})
}
func (a *app) dataset() *Dataset { a.mu.RLock(); defer a.mu.RUnlock(); return a.data }
func (a *app) sourceDataset() *Dataset {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.source != nil {
		return a.source
	}
	return a.data
}
func (a *app) view(w http.ResponseWriter, ds *Dataset) {
	c := defaultConfig()
	for _, run := range ds.Runs {
		if run.GroupNames != [2]string{} {
			c.GroupNames = exportGroupNames(run.GroupNames)
			break
		}
	}
	end := 0.
	bin := 0.
	var earliestClock float64 = 24
	for _, r := range ds.Runs {
		t0, _ := time.Parse("2006-01-02 15:04:05", r.Start)
		clock := float64(t0.Hour()) + float64(t0.Minute())/60 + float64(t0.Second())/3600
		if clock < earliestClock {
			earliestClock = clock
		}
	}
	for _, r := range ds.Runs {
		t0, _ := time.Parse("2006-01-02 15:04:05", r.Start)
		t1, _ := time.Parse("2006-01-02 15:04:05", r.End)
		clock := float64(t0.Hour()) + float64(t0.Minute())/60 + float64(t0.Second())/3600
		duration := clock - earliestClock + t1.Sub(t0).Hours() + r.Interval/60
		if duration > end {
			end = duration
		}
		if r.Interval > bin {
			bin = r.Interval
		}
	}
	c.End = end
	if bin > 0 {
		c.BinMinutes = bin
	}
	for _, s := range ds.Subjects {
		c.Assignments = append(c.Assignments, Assignment{s.ID, s.Group, s.Mass})
	}
	allCumulative := len(ds.Runs) > 0
	for _, run := range ds.Runs {
		if run.IntakeSuggestion != "cumulative" {
			allCumulative = false
		}
	}
	if allCumulative {
		c.IntakeMode = "cumulative"
	}
	resolved := sourceIntakeModes(ds, "per-run")
	firstMode := ""
	mixed, overrides := false, false
	for _, run := range ds.Runs {
		overrides = overrides || run.InputIntakeMode != ""
		for _, key := range []string{"feed", "drink"} {
			mode := resolved[run.ID][key]
			if firstMode == "" {
				firstMode = mode
			} else if mode != firstMode {
				mixed = true
			}
		}
	}
	if overrides || mixed {
		c.IntakeMode = "per-run"
	}
	if len(ds.Runs) > 0 && ds.Runs[0].Photoperiod != nil {
		cycle := *ds.Runs[0].Photoperiod
		same := true
		for _, run := range ds.Runs[1:] {
			if run.Photoperiod == nil || *run.Photoperiod != cycle {
				same = false
				break
			}
		}
		if same {
			c.Light, c.Dark = cycle[0], cycle[1]
		}
	}
	if ds.Plan != nil {
		c.Align = "absolute"
		c.Light = ds.Plan.Light
		c.Dark = ds.Plan.Dark
		c.IntakeMode = ds.Plan.IntakeMode
		first, last := ds.Records[0].Time, ds.Records[0].Time
		for _, r := range ds.Records {
			if r.Time.Before(first) {
				first = r.Time
			}
			if r.Time.After(last) {
				last = r.Time
			}
		}
		c.End = last.Sub(first).Hours() + c.BinMinutes/60
		if ds.Plan.Mode == "crop" && last.After(first) {
			c.End = last.Sub(first).Hours()
		}
	}
	if len(ds.Metrics) > 0 {
		c.Metric = ds.Metrics[0].Key
		c.Title = ds.Metrics[0].Label
	}
	if ds.TimeState != nil {
		c = ds.TimeState.Config
	}
	source := a.sourceDataset()
	if source == nil {
		source = ds
	}
	jsonReply(w, struct {
		Subjects         []Subject
		Runs             []Run
		Metrics          []Metric
		Warnings         []string
		Config           Config
		Version          string
		SourceRuns       []Run
		SourceSubjects   []Subject
		Plan             *RunToolsConfig
		SourceHash       string
		TimePlotRestored bool
	}{ds.Subjects, ds.Runs, ds.Metrics, ds.Warnings, c, Version, source.Runs, source.Subjects, ds.Plan, sourceFingerprint(source), ds.TimeState != nil})
}
func parseConfig(r *http.Request) (Config, error) {
	c := defaultConfig()
	dec := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	dec.DisallowUnknownFields()
	e := dec.Decode(&c)
	if e != nil {
		return c, fmt.Errorf("设置解析失败：%w", e)
	}
	return c, c.validate()
}
func (a *app) handler(w http.ResponseWriter, r *http.Request) {
	prefix := "/" + a.token + "/"
	if r.Host != a.host || !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+a.host {
		http.Error(w, "Origin not allowed", 403)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if path == "" && r.Method == "GET" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		_, _ = w.Write(ui)
		return
	}
	if path == "api/interface-text" {
		a.interfaceText.handle(w, r)
		return
	}
	if r.Method == http.MethodGet && path == "interface_text.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(interfaceTextJS)
		return
	}
	if r.Method == http.MethodGet && path == "model_selection.svg" {
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write(modelSelectionSVG)
		return
	}
	if r.Method == http.MethodGet && path == "api/interface-text-catalog" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(interfaceTextCatalog)
		return
	}
	if path == "api/page-connection" && r.Method == "GET" {
		a.handlePageConnection(w, r)
		return
	}
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	if strings.HasPrefix(path, "api/box") {
		a.handleBoxes(w, r, path)
		return
	}
	if strings.HasPrefix(path, "api/qc") {
		a.handleQualityControl(w, r, path)
		return
	}
	if strings.HasPrefix(path, "api/run-") {
		a.handleRunTools(w, r, path)
		return
	}
	if strings.HasPrefix(path, "api/crop-") && path != "api/crop-import" {
		a.handleCropRuns(w, r, path)
		return
	}
	if strings.HasPrefix(path, "api/continuous-") {
		a.handleContinuous(w, r, path)
		return
	}
	switch path {
	case "api/import", "api/import-pair", "api/crop-import":
		pair := path == "api/import-pair"
		multiOptions := pair || path == "api/crop-import"
		r.Body = http.MaxBytesReader(w, r.Body, 128<<20)
		if e := r.ParseMultipartForm(8 << 20); e != nil {
			fail(w, fmt.Errorf("CSV导入失败，文件总量限制128MB：%w", e))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		files := r.MultipartForm.File["files"]
		if pair && len(files) != 2 {
			fail(w, fmt.Errorf("请在Combine runs分别选择第1和第2个CSV/CalR数据文件，再一起读取"))
			return
		}
		if len(files) == 0 || len(files) > 32 {
			fail(w, fmt.Errorf("请一次选择1–32个CSV文件"))
			return
		}
		order := r.FormValue("dateOrder")
		if path == "api/import" && order != "DMY" && order != "MDY" && order != "YMD" {
			fail(w, fmt.Errorf("请先确定源文件日期格式，选择日/月/年、月/日/年或年/月/日，再导入数据"))
			return
		}
		if order != "DMY" && order != "MDY" && order != "YMD" && order != "AUTO" {
			order = "AUTO"
		}
		ds := &Dataset{}
		var cropBase *Dataset
		if path == "api/crop-import" {
			var err error
			ds, cropBase, err = a.cropImportBase(r)
			if err != nil {
				fail(w, err)
				return
			}
			if len(ds.Runs)+len(files) > 32 {
				fail(w, fmt.Errorf("追加后最多保留32个Run，请使用替换导入开始新数据集"))
				return
			}
		}
		for i, f := range files {
			if f.Size > 64<<20 {
				fail(w, fmt.Errorf("%s超过单文件64MB限制", f.Filename))
				return
			}
			fd, e := f.Open()
			if e != nil {
				fail(w, e)
				return
			}
			b, e := io.ReadAll(io.LimitReader(fd, 64<<20))
			fd.Close()
			if e != nil {
				fail(w, e)
				return
			}
			fileOrder := order
			if multiOptions {
				fileOrder = r.FormValue(fmt.Sprintf("dateOrder%d", i+1))
				if fileOrder != "DMY" && fileOrder != "MDY" && fileOrder != "YMD" {
					fileOrder = "AUTO"
				}
			}
			if e = addFile(ds, filepath.Base(f.Filename), b, fileOrder); e != nil {
				fail(w, e)
				return
			}
			if multiOptions {
				mode := r.FormValue(fmt.Sprintf("intake%d", i+1))
				if mode != "interval" && mode != "cumulative" {
					mode = "auto"
				}
				ds.Runs[len(ds.Runs)-1].InputIntakeMode = mode
			}
		}
		if path == "api/import" {
			if _, e := restoreTimePlotImport(ds); e != nil {
				fail(w, e)
				return
			}
		}
		a.mu.Lock()
		if path == "api/crop-import" && a.sourceDatasetLocked() != cropBase {
			a.mu.Unlock()
			fail(w, fmt.Errorf("追加期间原始Run发生变化，请重新读取；本批文件未写入"))
			return
		}
		a.data = ds
		a.source = ds
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, ds)
	case "api/load-time-template":
		ds, e := timeTemplateDataset()
		if e != nil {
			fail(w, e)
			return
		}
		a.mu.Lock()
		a.data = ds
		a.source = ds
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, ds)
	case "api/clean-csv", "api/time-csv-stage", "api/time-csv-save":
		a.handleTimeCSV(w, r, path)
	case "api/example-template":
		handleExampleTemplate(w, r)
	case "api/export-save":
		a.handleExportSave(w, r)
	case "api/interface-text-export":
		r.Body = http.MaxBytesReader(w, r.Body, maxInterfaceTextBytes)
		c, e := decodeInterfaceText(r.Body)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "TSE_TimePlot_interface_text.json", "application/json; charset=utf-8")
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(c)
	case "api/sample-analysis-csv":
		var req struct {
			Config           Config
			FilterSnapshotID string
		}
		req.Config = defaultConfig()
		if e := decodeBody(r, &req); e != nil {
			fail(w, e)
			return
		}
		if !req.Config.SampleAnalysis || !req.Config.usesAnimalCurves() {
			fail(w, fmt.Errorf("请先启用个体曲线和样本数据分析，并更新Time plots"))
			return
		}
		ds, c, e := a.selectAnalysisData(req.Config, false, req.FilterSnapshotID)
		if e != nil {
			fail(w, e)
			return
		}
		out, e := analyseTimePlots(ds, c)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "TimePlot_sample_analysis.csv", "text/csv; charset=utf-8")
		_, _ = w.Write(sampleDiagnosticsCSV(out))
	case "api/render", "api/time-edits-complete", "api/svg", "api/pdf", "api/bundle":
		c, e := parseConfig(r)
		if e != nil {
			fail(w, e)
			return
		}
		ds := a.dataset()
		c.AllMetricsQC = true
		var out *Analysis
		if path == "api/time-edits-complete" && allSubjectsNon(ds, c) {
			c.PlotMode, c.ShowIndividual, c.SampleAnalysis = "group", false, false
			c.AnimalCurves = nil
			out = &Analysis{CSVOnly: true, Config: c, Summary: map[string]int{}, Warnings: []string{"全部动物为Non：只确认并导出留存记录，不生成A/B绘图或统计。"}}
		} else if path == "api/render" || path == "api/time-edits-complete" || path == "api/bundle" {
			out, e = analyseTimePlots(ds, c)
		} else {
			out, e = analyse(ds, c)
		}
		if e != nil {
			fail(w, e)
			return
		}
		if path != "api/render" && path != "api/time-edits-complete" {
			key, _ := filterSettingsKey(ds, out.Config)
			a.mu.RLock()
			s := a.filterSnapshot
			if s != nil && s.Source == ds && s.Key == key {
				out.DataSource = s.Info
			}
			a.mu.RUnlock()
		}
		switch path {
		case "api/render", "api/time-edits-complete":
			if e := a.publishFilterSnapshot(ds, out); e != nil {
				fail(w, e)
				return
			}
			jsonReply(w, out)
		case "api/svg":
			attachment(w, "timeplot.svg", "image/svg+xml")
			_, _ = io.WriteString(w, out.SVG)
		case "api/pdf":
			b, e := renderPDF(out)
			if e != nil {
				fail(w, e)
				return
			}
			attachment(w, "timeplot.pdf", "application/pdf")
			_, _ = w.Write(b)
		case "api/bundle":
			b, e := makeBundle(ds, out)
			if e != nil {
				fail(w, e)
				return
			}
			attachment(w, "TSE_TimePlot_analysis.zip", "application/zip")
			_, _ = w.Write(b)
		}
	case "api/quit":
		jsonReply(w, map[string]bool{"OK": true})
		go func() { time.Sleep(250 * time.Millisecond); a.server.Close() }()
	default:
		http.NotFound(w, r)
	}
}
func attachment(w http.ResponseWriter, name, kind string) {
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+name+"\"")
}
func csvBytes(rows [][]string) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xef, 0xbb, 0xbf})
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	_ = w.WriteAll(rows)
	return b.Bytes()
}
func fmtPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'g', 12, 64)
}
func makeSingleBundle(ds *Dataset, a *Analysis) ([]byte, error) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	put := func(name string, data []byte) error {
		w, e := zw.Create(name)
		if e != nil {
			return e
		}
		_, e = w.Write(data)
		return e
	}
	fonts, _ := json.MarshalIndent(fontMetadata(a.Config.FontFamily), "", "  ")
	if e := put("font_selection.json", fonts); e != nil {
		return nil, e
	}
	if a.TimeRequest != nil && a.TimeRequest.SampleAnalysis || a.Config.SampleAnalysis {
		if e := put("sample_analysis.csv", sampleDiagnosticsCSV(a)); e != nil {
			return nil, e
		}
		if e := put("sample_analysis_events.csv", sampleEventsCSV(a)); e != nil {
			return nil, e
		}
	}
	if a.DataSource != nil {
		meta, _ := json.MarshalIndent(a.DataSource, "", "  ")
		if e := put("data_source.json", meta); e != nil {
			return nil, e
		}
	}
	cleaned, e := cleanedSnapshotCSV(&FilterSnapshot{Source: ds, Config: a.Config, PlotConfig: a.TimeRequest, Rows: a.Readings, Info: a.DataSource})
	if e != nil {
		return nil, e
	}
	if e := put("cleaned_data.csv", cleaned); e != nil {
		return nil, e
	}
	if e := put("timeplot.svg", []byte(a.SVG)); e != nil {
		return nil, e
	}
	pdf, e := renderPDF(a)
	if e != nil {
		return nil, e
	}
	if e = put("timeplot.pdf", pdf); e != nil {
		return nil, e
	}
	settings := struct {
		Version        string
		Config         Config
		TimeRequest    *Config `json:",omitempty"`
		Runs           []Run
		Subjects       []Subject
		Warnings       []string
		RERRangeBounds [2]float64
		Summary        map[string]int
		RunPlan        *RunToolsConfig
	}{Version, a.Config, a.TimeRequest, ds.Runs, ds.Subjects, a.Warnings, [2]float64{rerRangeLower, rerRangeUpper}, a.Summary, ds.Plan}
	conf, _ := json.MarshalIndent(settings, "", "  ")
	if e = put("settings.json", conf); e != nil {
		return nil, e
	}
	meanRows := [][]string{{"subject", "run", "group", "mass_g", "valid_readings", "overall_mean", "light_mean", "dark_mean"}}
	for _, r := range a.Means {
		meanRows = append(meanRows, []string{r.ID, r.Run, a.Config.GroupNames[r.Group], fmt.Sprint(r.Mass), fmt.Sprint(r.N), fmtPtr(r.Overall), fmtPtr(r.Light), fmtPtr(r.Dark)})
	}
	_ = put("animal_means.csv", csvBytes(meanRows))
	statRows := [][]string{{"period", "method", "n_A", "n_B", "mean_A", "mean_B", "B_minus_A", "CI95_low", "CI95_high", "p_group", "p_group_mass_interaction", "residual_df", "note", "p_mass", "group_F", "mass_F", "initial_interaction_F", "initial_interaction_residual_df", "reference_mass_g", "model_formula"}}
	for _, r := range a.Stats {
		d := r.ModelDetails
		if d == nil {
			d = &BoxDiagnostics{}
		}
		statRows = append(statRows, []string{r.Period, r.Method, fmt.Sprint(r.N[0]), fmt.Sprint(r.N[1]), fmtPtr(r.Mean[0]), fmtPtr(r.Mean[1]), fmtPtr(r.Difference), fmtPtr(r.Low), fmtPtr(r.High), fmtPtr(r.P), fmtPtr(r.InteractionP), fmtPtr(d.DegreesFreedom), r.Note, fmtPtr(d.MassP), fmtPtr(d.GroupF), fmtPtr(d.MassF), fmtPtr(d.InteractionF), fmtPtr(d.InteractionDF), fmtPtr(d.ReferenceMass), d.Formula})
	}
	_ = put("statistics.csv", csvBytes(statRows))
	pointRows := [][]string{{"group", "type", "time_h", "mean", "SEM", "effective_n_or_window_min_n", "interpolated_bin_count", "contains_interpolation"}}
	for _, s := range a.Series {
		for _, kind := range []string{"unsmoothed", "smoothed"} {
			pts := s.Raw
			if kind == "smoothed" {
				pts = s.Points
			}
			for _, p := range pts {
				pointRows = append(pointRows, []string{s.Name, kind, fmt.Sprint(p.X), fmtPtr(p.Mean), fmtPtr(p.SEM), fmt.Sprint(p.N), fmt.Sprint(p.ImputedBins), fmt.Sprint(p.ImputedBins > 0)})
			}
		}
	}
	_ = put("plot_data.csv", csvBytes(pointRows))
	individualRows := [][]string{{"subject", "group", "color", "metric", "type", "time_h", "value", "has_valid_window", "interpolated_bin_count", "contains_interpolation"}}
	for _, ind := range a.Individuals {
		for _, kind := range []string{"unsmoothed", "smoothed"} {
			points := ind.Raw
			if kind == "smoothed" {
				points = ind.Points
			}
			for _, p := range points {
				individualRows = append(individualRows, []string{ind.ID, a.Config.GroupNames[ind.Group], ind.Color, a.Config.Metric, kind, fmt.Sprint(p.X), fmtPtr(p.Mean), fmt.Sprint(p.Mean != nil), fmt.Sprint(p.ImputedBins), fmt.Sprint(p.ImputedBins > 0)})
			}
		}
	}
	_ = put("individual_plot_data.csv", csvBytes(individualRows))
	fillRows := [][]string{{"curve_type", "subject", "group", "displayed", "time_h", "interpolated_value", "interpolated_SEM", "left_observed_time_h", "right_observed_time_h", "gap_bins", "common_source_runs"}}
	for _, v := range a.Imputations {
		fillRows = append(fillRows, []string{v.Curve, v.Subject, a.Config.GroupNames[v.Group], fmt.Sprint(v.Displayed), fmt.Sprint(v.X), fmt.Sprint(v.Value), fmtPtr(v.SEM), fmt.Sprint(v.LeftX), fmt.Sprint(v.RightX), fmt.Sprint(v.GapBins), v.SourceRuns})
	}
	_ = put("plot_imputations.csv", csvBytes(fillRows))
	axisRows := [][]string{{"elapsed_h", "aligned_datetime", "clock", "phase"}}
	if a.Config.PhaseTicks {
		ref, _ := time.Parse("2006-01-02 15:04:05", a.Reference)
		for _, t := range phaseAxisTicks(ref, a.Config) {
			axisRows = append(axisRows, []string{fmt.Sprint(t.Elapsed), t.DateTime, t.Clock, t.Phase})
		}
	}
	_ = put("time_axis_ticks.csv", csvBytes(axisRows))
	excl := [][]string{{"subject", "run", "original_datetime", "metric", "value", "reason", "lower_threshold", "upper_threshold"}}
	for _, r := range a.Excluded {
		excl = append(excl, []string{r.Subject, r.Run, r.Time, r.Metric, fmt.Sprint(r.Value), r.Reason, fmtPtr(r.Lower), fmtPtr(r.Upper)})
	}
	_ = put("excluded_data.csv", csvBytes(excl))
	pointExclusions := [][]string{{"subject", "run", "original_datetime", "trigger_RER", "RER_lower_inclusive", "RER_upper_inclusive", "excluded_scope", "filter_rule", "trigger_metrics"}}
	for _, r := range a.ExcludedTimepoints {
		rer, lower, upper := "", "", ""
		if r.Rule == "rer_range" {
			rer, lower, upper = fmt.Sprint(r.RER), fmt.Sprint(rerRangeLower), fmt.Sprint(rerRangeUpper)
		}
		pointExclusions = append(pointExclusions, []string{r.Subject, r.Run, r.Time, rer, lower, upper,
			"all metrics for this animal and timestamp", r.Rule, strings.Join(r.TriggerMetrics, ", ")})
	}
	_ = put("excluded_timepoints.csv", csvBytes(pointExclusions))
	// Export the exact retained status, including original and aligned times.
	raw := [][]string{{"subject", "run", "group", "original_datetime", "aligned_datetime", "elapsed_h", "metric", "value", "included_after_QC"}}
	rows, _, _ := alignData(ds, a.Config)
	excluded := map[string]bool{}
	for _, r := range a.Excluded {
		excluded[r.Subject+"@"+r.Run+"@"+r.Time+"@"+r.Metric] = true
	}
	for _, r := range rows {
		if v, ok := r.Values[a.Config.Metric]; ok {
			raw = append(raw, []string{r.Subject, r.Run, a.Config.GroupNames[r.Group], stamp(sourceTime(r.Record)), stamp(r.Aligned), fmt.Sprint(r.X), a.Config.Metric, fmt.Sprint(v), fmt.Sprint(!excluded[r.Subject+"@"+r.Run+"@"+stamp(sourceTime(r.Record))+"@"+a.Config.Metric])})
		}
	}
	_ = put("selected_metric_readings.csv", csvBytes(raw))
	for name, data := range ds.Inputs {
		_ = put("input/"+filepath.Base(name), data)
	}
	notes := "TSE TimePlot " + Version + "\nSVG/PDF contain vector curves and text. No raster chart image is embedded.\nTime window is [Start, End). Units: hours, 24-hour wall-clock light/dark times.\nAll input CSVs retained unchanged. Each file is a distinct run; each run:animal is an independent subject unless excluded.\nRolling uses complete fixed-bin windows after the configured display-only gap treatment; no zero padding. Center and SEM boundaries are smoothed separately, for illustration only.\nInferential statistics use unsmoothed, per-animal means. Batch is not included in the built-in models. RER, body temperature, wheel running and physical activity use one-way ANOVA. VO2, VCO2, EE, food and water use total-mass models with an interaction check.\nThe user-selectable RER range filter is off by default. When enabled, RER below 0.5 or above 1.3 excludes all available metrics for that animal and timestamp; endpoints are retained and missing RER does not trigger this rule. This occurs before optional group-by-photoperiod 3SD filtering. A 3SD rejection in any tested metric excludes the entire animal-time record. Missing source values alone do not trigger rejection. Cumulative intake is differenced before rejection so discarded intervals are not combined into the next point. excluded_timepoints.csv records whole-row exclusions; excluded_data.csv lists metric-level exclusions with generic threshold columns.\nsettings.json retains assignment, offsets, QC settings and input file SHA256 values. Statistics are not a validation of experimental design.\n"
	notes += "Individual mode draws only the selected 1-8 animals, each with its own color and endpoint ID. Each animal is binned and smoothed separately with the same 1-12 complete-bin rolling rule. No individual SEM is drawn. The selection controls curves only; QC and group statistics still use all assigned animals. individual_plot_data.csv contains plotted animals before and after smoothing; plot_data.csv retains the group curves for audit. Short-gap linear interpolation uses bounded observed brackets sharing a source Run; long gaps and boundaries are not extrapolated. plot_imputations.csv audits every filled display bin; point CSVs flag windows containing interpolated bins. Original readings, QC, animal means, P values, daily boxes and energy-balance integrals do not include interpolated plot values. Endpoint labels use the last valid smoothed point, may be moved with a leader line to prevent overlap, and wrap long IDs without truncating.\n"
	_ = put("analysis_notes.txt", []byte(notes))
	e = zw.Close()
	return b.Bytes(), e
}
func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}
func main() {
	noBrowser := flag.Bool("no-browser", false, "do not open the browser")
	port := flag.Int("port", 0, "loopback port (0 chooses an available port)")
	demoOut := flag.String("render-demo", "", "export a complete analysis of the Time plots template to this directory")
	showVersion := flag.Bool("version", false, "print version")
	interfaceTextFile := flag.String("interface-text-file", "", "path to the local interface text JSON configuration")
	flag.Parse()
	if *showVersion {
		fmt.Println("TSE TimePlot " + Version)
		return
	}
	if *demoOut != "" {
		ds, e := timeTemplateDataset()
		if e != nil {
			log.Fatal(e)
		}
		c := defaultConfig()
		c.Rolling = 5
		c.End = 48
		c.ShowGrid = true
		for _, s := range ds.Subjects {
			c.Assignments = append(c.Assignments, Assignment{s.ID, s.Group, s.Mass})
		}
		a, e := analyse(ds, c)
		if e != nil {
			log.Fatal(e)
		}
		if e = os.MkdirAll(*demoOut, 0755); e != nil {
			log.Fatal(e)
		}
		_ = os.WriteFile(filepath.Join(*demoOut, "demo.svg"), []byte(a.SVG), 0644)
		p, e := renderPDF(a)
		if e != nil {
			log.Fatal(e)
		}
		_ = os.WriteFile(filepath.Join(*demoOut, "demo.pdf"), p, 0644)
		b, e := makeBundle(ds, a)
		if e != nil {
			log.Fatal(e)
		}
		_ = os.WriteFile(filepath.Join(*demoOut, "demo_analysis.zip"), b, 0644)
		for name, b := range ds.Inputs {
			_ = os.WriteFile(filepath.Join(*demoOut, name), b, 0644)
		}
		fmt.Println("Demo exported to", *demoOut)
		return
	}
	ln, e := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if e != nil {
		startupError("无法启动本地界面：" + e.Error())
		return
	}
	secret := make([]byte, 24)
	if _, e = rand.Read(secret); e != nil {
		startupError(e.Error())
		return
	}
	a := &app{token: hex.EncodeToString(secret), host: ln.Addr().String()}
	a.interfaceText.path = *interfaceTextFile
	defer a.cleanupTimeCSV()
	srv := &http.Server{Handler: http.HandlerFunc(a.handler), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second}
	a.server = srv
	stopSignals := make(chan os.Signal, 1)
	doneSignals := make(chan struct{})
	signal.Notify(stopSignals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stopSignals)
	defer close(doneSignals)
	go func() {
		select {
		case <-stopSignals:
			_ = srv.Close()
		case <-doneSignals:
		}
	}()
	a.pages = newPageLifetime(5*time.Second, func() { _ = srv.Close() })
	url := "http://" + a.host + "/" + a.token + "/"
	fmt.Println("TSE TimePlot", Version, "\n", url)
	if !*noBrowser {
		go func() {
			time.Sleep(250 * time.Millisecond)
			if e := openBrowser(url); e != nil {
				startupError("请在浏览器打开本地程序地址：\n" + url)
			}
		}()
	}
	if e = srv.Serve(ln); e != nil && e != http.ErrServerClosed {
		startupError(e.Error())
	}
}
