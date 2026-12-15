package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/go-pdf/fpdf"
	"html"
	"math"
	"sort"
	"strings"
	"time"
)

type BoxRequest struct {
	SignificanceMode        string
	XTickDirection          string
	YTickDirection          string
	ComparisonLineStyle     string
	ComparisonPosition      string
	MeanMarker              string
	MeanColors              [2]string
	SplitPeriods            bool
	PeriodGap               *float64 `json:",omitempty"`
	UseRawData              bool
	FilterSnapshotID        string
	Config                  Config
	Metrics                 []string
	Period                  string
	ShowPoints, ShowStats   bool
	Daily, IncludePartial   bool
	FirstDay, LastDay       int
	DayOrigin               float64
	PAdjust, GraphKey       string
	TestMethod, FamilyScope string
}
type BoxSubject struct {
	ID, Run     string
	Group       int
	Mass, Value float64
	N           int
}
type BoxSummary struct {
	Group, N                        int
	Q1, Median, Q3, Low, High, Mean *float64
	SD, SEM                         *float64
}
type BoxPhase struct {
	Period      string
	Subjects    []BoxSubject
	Groups      []BoxSummary
	Stats       StatResult
	AdjustedP   *float64
	Diagnostics BoxDiagnostics
	Correction  BoxCorrection
}
type BoxGraph struct {
	RegressionSVG       map[string]string `json:",omitempty"`
	Key                 string
	DisplayPeriod       string `json:",omitempty"`
	Window              *BoxDayWindow
	Metric, Label, Unit string
	Phases              []BoxPhase
	SVG                 string
	Excluded            []Exclusion         `json:"-"`
	ExcludedTimepoints  []ExcludedTimepoint `json:"-"`
	MinY, MaxY          float64
}
type BoxReport struct {
	FontInfo   map[string]interface{}
	DataSource *DataSourceInfo
	Request    BoxRequest
	Graphs     []BoxGraph
	Warnings   []string
	Reference  string
	Windows    []BoxDayWindow
	Readings   map[string][]BoxReading `json:"-"`
	FigureHash string                  `json:",omitempty"`
	dataGraphs []BoxGraph
}

func defaultBoxRequest() BoxRequest {
	c := defaultConfig()
	c.Colors = [2]string{"#96ACD3", "#DACEB8"}
	return BoxRequest{SignificanceMode: "stars", XTickDirection: "out", YTickDirection: "out", ComparisonLineStyle: "line", ComparisonPosition: "top", MeanMarker: "diamond", Config: c, Metrics: []string{"rer"}, Period: "All", ShowPoints: true, ShowStats: true, TestMethod: "calr", PAdjust: "none", FamilyScope: "per_metric"}
}
func quantile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return math.NaN()
	}
	x := append([]float64(nil), v...)
	sort.Float64s(x)
	h := float64(len(x)-1) * p
	i := int(math.Floor(h))
	j := int(math.Ceil(h))
	return x[i] + (h-float64(i))*(x[j]-x[i])
}
func boxSummary(g int, v []float64) BoxSummary {
	s := BoxSummary{Group: g, N: len(v)}
	if len(v) == 0 {
		return s
	}
	q1, q2, q3 := quantile(v, .25), quantile(v, .5), quantile(v, .75)
	iqr := q3 - q1
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, x := range v {
		if x >= q1-1.5*iqr && x <= q3+1.5*iqr {
			lo = math.Min(lo, x)
			hi = math.Max(hi, x)
		}
	}
	s.Q1, s.Median, s.Q3, s.Low, s.High, s.Mean = ptr(q1), ptr(q2), ptr(q3), ptr(lo), ptr(hi), ptr(mean(v))
	if len(v) > 1 {
		s.SD = ptr(sd(v))
		s.SEM = ptr(sd(v) / math.Sqrt(float64(len(v))))
	}
	return s
}
func makeBoxReport(d *Dataset, r BoxRequest) (*BoxReport, error) {
	if e := normalizeBoxStatistics(&r); e != nil {
		return nil, e
	}
	r.Config.MissingMode = "preserve"
	r.Config.MaxGapBins = 0
	r.Config.PlotMode = "group"
	r.Config.ShowIndividual = false
	r.Config.AnimalCurves = nil
	if e := r.Config.validate(); e != nil {
		return nil, e
	}
	if len(r.Metrics) == 0 {
		return nil, fmt.Errorf("请至少选择一项组间比较指标")
	}
	if r.Daily {
		if e := validateBoxDays(r); e != nil {
			return nil, e
		}
	}
	periods := []string{r.Period}
	switch r.Period {
	case "All":
		periods = []string{"Overall", "Light", "Dark"}
	case "Phases":
		periods = []string{"Light", "Dark"}
	case "Overall", "Dark", "Light":
	default:
		return nil, fmt.Errorf("无效的箱线图时段")
	}
	allowed := map[string]bool{"vo2": true, "vco2": true, "rer": true, "ee": true, "feed": true, "drink": true,
		"activity": true, "ambulation": true, "bodytemp": true, "wheel": true, "wheelturns": true}
	seen := map[string]bool{}
	report := &BoxReport{FontInfo: fontMetadata(r.Config.FontFamily), Request: r, Readings: map[string][]BoxReading{}, DataSource: d.DataSource}
	for _, key := range r.Metrics {
		if !allowed[key] || seen[key] {
			return nil, fmt.Errorf("无效或重复的箱线图指标：%s", key)
		}
		seen[key] = true
		c := r.Config
		c.Metric = key
		c.Rolling = 1
		c.ShowIndividual = false
		c.PlotMode = "group"
		c.AnimalCurves = nil
		c.YMin = nil
		c.YMax = nil
		a, e := analyse(d, c)
		if e != nil {
			return nil, fmt.Errorf("%s：%w", key, e)
		}
		report.Reference = a.Reference
		for _, row := range a.Readings {
			if value, ok := row.Values[key]; ok && finite(value) {
				report.Readings[key] = append(report.Readings[key], BoxReading{Subject: row.Subject, Run: row.Run, Group: row.Group, X: row.X, Value: value, Included: row.Good[key], Light: lightAt(sourceTime(row.Record), a.Config), SourceTime: stamp(sourceTime(row.Record)), AlignedTime: stamp(row.Aligned)})
			}
		}
		m := metricFor(key)
		label := m.Label
		if key == "ee" {
			label = "Heat / EE"
		}
		windows := []*BoxDayWindow{nil}
		if r.Daily {
			ref, _ := time.Parse("2006-01-02 15:04:05", a.Reference)
			info, e := boxDaysForRows(d, a.Config, r, a.Readings, ref)
			if e != nil {
				return nil, e
			}
			if len(info.Windows) == 0 {
				return nil, fmt.Errorf("所选范围没有可用的24h窗口；请核对起点/天数，或勾选包含不足24h的首尾片段")
			}
			if len(info.Windows) > 366 {
				return nil, fmt.Errorf("单次逐日比较最多366个窗口，请缩小开始天和结束天")
			}
			if report.Windows == nil {
				report.Windows = info.Windows
			}
			windows = nil
			for i := range info.Windows {
				w := info.Windows[i]
				windows = append(windows, &w)
			}
		}
		for _, window := range windows {
			means := a.Means
			graphKey := key
			if window != nil {
				means = meansForBoxDay(a, *window)
				graphKey = fmt.Sprintf("%s_day%02d", key, window.Day)
			}
			graph := BoxGraph{Key: graphKey, Window: window, Metric: key, Label: label, Unit: m.Unit, Excluded: a.Excluded, ExcludedTimepoints: a.ExcludedTimepoints}
			lo, hi := math.Inf(1), math.Inf(-1)
			for _, period := range periods {
				phase := BoxPhase{Period: period}
				counts := map[string]int{}
				for _, v := range report.Readings[key] {
					if readingInBox(v, window, period) && v.Included {
						counts[v.Subject]++
					}
				}
				var values [2][]float64
				for _, row := range means {
					value := row.Overall
					if period == "Light" {
						value = row.Light
					}
					if period == "Dark" {
						value = row.Dark
					}
					if value == nil {
						continue
					}
					phase.Subjects = append(phase.Subjects, BoxSubject{ID: row.ID, Run: row.Run, Group: row.Group, Mass: row.Mass, Value: *value, N: counts[row.ID]})
					values[row.Group] = append(values[row.Group], *value)
					lo = math.Min(lo, *value)
					hi = math.Max(hi, *value)
				}
				for g := 0; g < 2; g++ {
					phase.Groups = append(phase.Groups, boxSummary(g, values[g]))
				}
				phase.Stats, phase.Diagnostics = compareBoxMeans(means, period, m.MassDependent, r.TestMethod)
				graph.Phases = append(graph.Phases, phase)
			}
			if !finite(lo) || !finite(hi) {
				lo, hi = 0, 1
			}
			pad := (hi - lo) * .18
			if pad == 0 || hi-lo <= math.Max(math.Abs(lo), math.Abs(hi))*1e-12 {
				pad = math.Max(.05, math.Abs(lo)*.12)
			}
			graph.MinY, graph.MaxY = lo-pad, hi+pad
			report.Graphs = append(report.Graphs, graph)
		}
		report.Warnings = append(report.Warnings, a.Warnings...)
	}
	if r.Daily {
		// A common y range per metric makes the daily panels visually comparable.
		limits := map[string][2]float64{}
		for _, g := range report.Graphs {
			valid := false
			for _, p := range g.Phases {
				valid = valid || len(p.Subjects) > 0
			}
			if !valid {
				continue
			}
			v, ok := limits[g.Metric]
			if !ok {
				v = [2]float64{g.MinY, g.MaxY}
			} else {
				v[0] = math.Min(v[0], g.MinY)
				v[1] = math.Max(v[1], g.MaxY)
			}
			limits[g.Metric] = v
		}
		for i := range report.Graphs {
			if v, ok := limits[report.Graphs[i].Metric]; ok {
				report.Graphs[i].MinY, report.Graphs[i].MaxY = v[0], v[1]
			}
		}
		report.Warnings = append(report.Warnings, "逐日窗口以测试共同时间参考加第1天起点划分，窗口包含开始、不包含结束；明期可能由窗口首尾两段组成。QC先在整个所选分析时窗计算，再按天汇总；滚动和分箱不改变日均值或P值。逐日检验是各天内的两组比较，不是跨日重复测量或组别×时间检验。")
	}
	adjustBoxP(report)
	if r.SplitPeriods && len(periods) > 1 {
		report.dataGraphs = report.Graphs
		report.Graphs = make([]BoxGraph, 0, len(report.dataGraphs)*len(periods))
		for _, graph := range report.dataGraphs {
			for _, phase := range graph.Phases {
				g := graph
				g.DisplayPeriod = phase.Period
				g.Key += "_" + strings.ToLower(phase.Period)
				g.Phases = []BoxPhase{phase}
				report.Graphs = append(report.Graphs, g)
			}
		}
	}
	for i := range report.Graphs {
		graph := &report.Graphs[i]
		graph.MinY, graph.MaxY = plotYBounds(graph.MinY, graph.MaxY, r.Config)
		graph.SVG = boxSVG(*graph, r)
		if metricFor(graph.Metric).MassDependent {
			graph.RegressionSVG = make(map[string]string, len(graph.Phases))
			for _, phase := range graph.Phases {
				graph.RegressionSVG[phase.Period] = regressionSVG(*graph, phase, r)
			}
		}
	}
	report.Warnings = append(report.Warnings, "RER、动物体温、跑轮和活动量采用单因素 ANOVA。VO₂、VCO₂、Heat/EE、进食和饮水先检验组别与总质量的交互作用。原始交互 P < 0.05 时保留交互 GLM，P ≥ 0.05 时采用共同斜率 ANCOVA。散点和箱体来自未平滑的单鼠观测均值。", boxCorrectionNote(r))
	if d.DataSource != nil {
		report.Warnings = append(report.Warnings, dataSourceNote(d.DataSource))
	}
	report.Warnings = uniqueStrings(report.Warnings)
	return report, nil
}
func uniqueStrings(x []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range x {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
func boxPeriod(p string) string {
	switch p {
	case "Overall":
		return "Overall"
	case "Light":
		return "Light"
	default:
		return "Dark"
	}
}
func pLabel(s StatResult) string {
	if s.P == nil {
		return "P: not estimable"
	}
	m := "ANOVA"
	if strings.HasPrefix(s.Method, "Student") {
		m = "Student t"
	}
	if strings.HasPrefix(s.Method, "Welch") {
		m = "Welch t"
	}
	if strings.HasPrefix(s.Method, "Mann") {
		m = "MW U"
	}
	if strings.Contains(s.Method, "ANCOVA") {
		m = "ANCOVA"
	}
	if strings.HasPrefix(s.Method, "GLM") {
		m = "GLM"
	}
	if *s.P < .0001 {
		return m + " P<0.0001"
	}
	return fmt.Sprintf("%s P=%.4f", m, *s.P)
}
func drawBox(p painter, g BoxGraph, r BoxRequest) {
	c := r.Config
	p = uniformBoxLinePainter{p, c.LineWidth}
	w, h, fs := c.Width, c.Height, c.FontSize
	left, right, top, bottom := 92., w-30, 108., h-105
	p.Rect(0, 0, w, h, "#FFFFFF", 1)
	title := g.Label + fmt.Sprintf(" - group comparison [%g-%g h]", c.Start, c.End)
	statsY := 89.
	if g.Window != nil {
		title = g.Label + fmt.Sprintf(" - Day %d [%s-%s]", g.Window.Day, elapsedLabel(g.Window.Start), elapsedLabel(g.Window.End))
		if !g.Window.Complete {
			title += " (partial)"
		}
		p.Text(left, 88, g.Window.StartTime+" -> "+g.Window.EndTime, math.Min(13, fs*.72), "#64748B", "start", 0)
		top, statsY = 124, 106
	}
	if c.PlotTitle != "" {
		title = c.PlotTitle + " · " + g.Label
		if g.Window != nil {
			title += fmt.Sprintf(" - Day %d", g.Window.Day)
		}
	}
	if g.DisplayPeriod != "" {
		title += " · " + boxPeriod(g.DisplayPeriod)
	}
	p.Text(left, 29, title, math.Min(fs*1.1, (w-left-20)/math.Max(1, textWidthUnits(title))), "#172B4D", "start", 0)
	drawBoxLegend(p, c, left, right)
	ym := func(y float64) float64 { return bottom - (y-g.MinY)/(g.MaxY-g.MinY)*(bottom-top) }
	step := niceStep((g.MaxY - g.MinY) / 6)
	for v := math.Ceil(g.MinY/step) * step; v <= g.MaxY+step*1e-8; v += step {
		y := ym(v)
		if c.ShowGrid {
			p.Line([]xy{{left, y}, {right, y}}, "#DDE3ED", .7, 1)
		}
		p.Text(left-12, y+fs*.3, labelNumber(v, step), fs*.78, "#334155", "end", 0)
		tickEnd := left - 5
		if r.YTickDirection == "in" {
			tickEnd = left + 5
		}
		p.Line([]xy{{left, y}, {tickEnd, y}}, "#334155", 1, 1)
	}
	p.Line([]xy{{left, top}, {left, bottom}, {right, bottom}}, "#334155", 1.2, 1)
	panelsLeft, panelW, gap := boxPeriodGeometry(left, right, len(g.Phases), r.PeriodGap)
	for i, phase := range g.Phases {
		center := panelsLeft + float64(i)*(panelW+gap) + panelW/2
		bw := math.Min(56, panelW*.24)
		halfPair := panelW * .27
		if r.ShowStats {
			label := boxSignificanceLabel(phase, r)
			xA, xB := center-halfPair, center+halfPair
			barY := top - 9
			labelY := statsY
			if r.ComparisonPosition == "near" && len(phase.Subjects) > 0 {
				highest := phase.Subjects[0].Value
				for _, subject := range phase.Subjects[1:] {
					highest = math.Max(highest, subject.Value)
				}
				// Anchor to the highest observation, even when dots are hidden.
				// If the manual Y range clips it, use the nearest plot edge.
				barY = math.Min(bottom, math.Max(top, ym(highest))) - math.Max(12, 9+c.LineWidth)
				labelY = barY - math.Max(5, c.LineWidth*.5+3)
			}
			comparison := []xy{{xA, barY}, {xB, barY}}
			if r.ComparisonLineStyle == "bracket" {
				comparison = []xy{{xA, barY + 5}, {xA, barY}, {xB, barY}, {xB, barY + 5}}
			}
			p.Line(comparison, "#334155", 1.2, 1)
			p.Text(center, labelY, label, math.Min(math.Min(12, fs*.75), panelW/(float64(len(label))*.55)), "#334155", "middle", 0)
		}
		if len(phase.Subjects) == 0 {
			p.Text(center, (top+bottom)/2, "No valid animal means", math.Min(12, fs*.75), "#64748B", "middle", 0)
		}
		for group, s := range phase.Groups {
			x := center + (float64(group)*2-1)*halfPair
			color := c.Colors[group]
			if s.N > 0 {
				p.Clip(left, top, right-left, bottom-top)
				p.Line([]xy{{x, ym(*s.Low)}, {x, ym(*s.High)}}, color, 1.4, 1)
				for _, y := range []float64{*s.Low, *s.High} {
					p.Line([]xy{{x - bw*.3, ym(y)}, {x + bw*.3, ym(y)}}, color, 1.4, 1)
				}
				y1, y3 := ym(*s.Q1), ym(*s.Q3)
				p.Rect(x-bw/2, y3, bw, math.Max(.5, y1-y3), color, .25)
				p.Line([]xy{{x - bw/2, y3}, {x + bw/2, y3}, {x + bw/2, y1}, {x - bw/2, y1}, {x - bw/2, y3}}, color, 1.5, 1)
				p.Line([]xy{{x - bw/2, ym(*s.Median)}, {x + bw/2, ym(*s.Median)}}, color, 2, 1)
				meanColor := r.MeanColors[group]
				if meanColor == "" {
					meanColor = color
				}
				if r.ShowPoints {
					n := 0
					for _, subject := range phase.Subjects {
						if subject.Group != group {
							continue
						}
						dx := float64((n*7)%11) - 5
						p.Dot(x+dx*math.Min(1, bw/18), ym(subject.Value), 2.6, color, .9)
						n++
					}
				}
				drawBoxMean(p, r.MeanMarker, meanColor, x, ym(*s.Mean))
				p.Unclip()
			}
			tickEnd := bottom + 5
			if r.XTickDirection == "in" {
				tickEnd = bottom - 5
			}
			p.Line([]xy{{x, bottom}, {x, tickEnd}}, "#334155", 1, 1)
			name := c.GroupNames[group]
			nameSize := math.Min(math.Min(13, fs*.8), panelW*.32/math.Max(1, textWidthUnits(name)))
			p.Text(x, bottom+22, name, nameSize, "#334155", "middle", 0)
		}
		periodLabel := boxPeriod(phase.Period)
		if g.Window != nil && phase.Period == "Overall" {
			periodLabel = "24 h"
			if !g.Window.Complete {
				periodLabel = "Partial day"
			}
		}
		p.Text(center, bottom+47, periodLabel, fs*.86, "#172B4D", "middle", 0)
	}
	yl := g.Label
	if g.Unit != "" {
		yl += " (" + g.Unit + ")"
	}
	if c.PlotYLabel != "" {
		yl = c.PlotYLabel
	}
	p.Text(25, (top+bottom)/2, yl, fs*.9, "#172B4D", "middle", -90)
	xl := "Period"
	if c.PlotXLabel != "" {
		xl = c.PlotXLabel
	}
	p.Text((left+right)/2, h-40, xl, fs, "#172B4D", "middle", 0)
	foot := "Dots: animal means | Box: Q1-Q3 | Line: median | Whiskers: 1.5 IQR"
	switch r.MeanMarker {
	case "diamond":
		foot += " | Diamond: group mean"
	case "cross":
		foot += " | Cross: group mean"
	case "square":
		foot += " | Square: group mean"
	}
	modelFoot := "CalR: ANOVA / mass-adjusted model | P: group effect | Raw observed boxes"
	if r.PAdjust == "none" {
		modelFoot += " | No across-panel correction"
	} else {
		modelFoot += " | Display: " + r.PAdjust + " adjusted P"
	}
	if r.UseRawData {
		modelFoot += " | RAW DATA"
	} else if r.FilterSnapshotID != "" {
		modelFoot += " | Time plots snapshot"
	}
	p.Text(right, h-21, modelFoot, math.Min(9, (right-left)/(float64(len(modelFoot))*.53)), "#64748B", "end", 0)
	p.Text(right, h-8, foot, math.Min(9, (right-left)/(float64(len(foot))*.53)), "#64748B", "end", 0)
}
func boxSVG(g BoxGraph, r BoxRequest) string {
	r.Config = boxCanvas(g, r.Config)
	p := &svgPainter{clipID: "boxClip_" + g.Key}
	fmt.Fprintf(p, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"%g\" height=\"%g\" viewBox=\"0 0 %g %g\" font-family=\"%s\">", r.Config.Width, r.Config.Height, r.Config.Width, r.Config.Height, svgFontFamily(r.Config.FontFamily))
	meta, _ := json.Marshal(struct {
		BoxRequest
		Window        *BoxDayWindow
		Version       string
		DisplayPeriod string `json:",omitempty"`
	}{r, g.Window, Version, g.DisplayPeriod})
	fmt.Fprintf(p, "<metadata>%s</metadata>", html.EscapeString(string(meta)))
	drawBox(p, g, r)
	p.WriteString("</svg>")
	return p.String()
}
func boxPDF(g BoxGraph, r BoxRequest) ([]byte, error) {
	r.Config = boxCanvas(g, r.Config)
	title := g.Label + " box plots"
	if g.Window != nil {
		title += fmt.Sprintf(" Day %d", g.Window.Day)
	}
	return boxVectorPDF(r.Config, title, func(p painter) { drawBox(p, g, r) })
}

func boxVectorPDF(c Config, title string, draw func(painter)) ([]byte, error) {
	p := fpdf.NewCustom(&fpdf.InitType{UnitStr: "pt", Size: fpdf.SizeType{Wd: c.Width * .75, Ht: c.Height * .75}})
	p.SetMargins(0, 0, 0)
	p.SetAutoPageBreak(false, 0)
	pen := newPDFPainter(p, c.FontFamily)
	p.SetTitle(title, true)
	p.AddPage()
	draw(pen)
	var b bytes.Buffer
	e := p.Output(&b)
	return b.Bytes(), e
}
func boxBundle(d *Dataset, r *BoxReport) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	put := func(n string, v []byte) error {
		w, e := z.Create(n)
		if e != nil {
			return e
		}
		_, e = w.Write(v)
		return e
	}
	files, e := boxDataFiles(r, r.Request.GraphKey)
	if e != nil {
		return nil, e
	}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if name == "settings.json" {
			continue
		}
		if err := put(name, files[name]); err != nil {
			return nil, err
		}
	}
	excludedWritten := map[string]bool{}
	if e = put("model_selection.svg", modelSelectionSVG); e != nil {
		return nil, e
	}
	graphs, e := selectedBoxGraphs(r, r.Request.GraphKey)
	if e != nil {
		return nil, e
	}
	for _, g := range graphs {
		if e := put("boxplots/"+g.Key+".svg", []byte(g.SVG)); e != nil {
			return nil, e
		}
		pdf, e := boxPDF(g, r.Request)
		if e != nil {
			return nil, e
		}
		if e = put("boxplots/"+g.Key+".pdf", pdf); e != nil {
			return nil, e
		}
		for _, phase := range g.Phases {
			if g.RegressionSVG[phase.Period] == "" {
				continue
			}
			base := "regression/" + regressionName(g, phase)
			if e = put(base+".svg", []byte(g.RegressionSVG[phase.Period])); e != nil {
				return nil, e
			}
			data, e := regressionPDF(g, phase, r.Request)
			if e != nil {
				return nil, e
			}
			if e = put(base+".pdf", data); e != nil {
				return nil, e
			}
		}
		if !excludedWritten[g.Metric] {
			excludedWritten[g.Metric] = true
			excluded := [][]string{{"subject", "run", "original_datetime", "metric", "value", "reason", "lower_threshold", "upper_threshold"}}
			for _, x := range g.Excluded {
				excluded = append(excluded, []string{x.Subject, x.Run, x.Time, x.Metric, fmt.Sprint(x.Value), x.Reason, fmtPtr(x.Lower), fmtPtr(x.Upper)})
			}
			if e = put("exclusions/"+g.Metric+".csv", csvBytes(excluded)); e != nil {
				return nil, e
			}
		}
	}
	windows := [][]string{{"day", "start_h", "end_h", "start_datetime", "end_datetime", "duration_h", "complete_24h", "has_records"}}
	for i := range r.Windows {
		windows = append(windows, boxWindowFields(&r.Windows[i]))
	}
	if e := put("day_windows.csv", csvBytes(windows)); e != nil {
		return nil, e
	}
	metadata, _ := json.MarshalIndent(struct {
		Version   string
		Request   BoxRequest
		Reference string
		Windows   []BoxDayWindow
		Runs      []Run
		Plan      *RunToolsConfig
		Warnings  []string
	}{Version, r.Request, r.Reference, r.Windows, d.Runs, d.Plan, r.Warnings}, "", "  ")
	if e := put("settings.json", metadata); e != nil {
		return nil, e
	}
	for n, v := range d.Inputs {
		if e := put("input/"+n, v); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
