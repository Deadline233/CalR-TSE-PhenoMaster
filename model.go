package main

import (
	"fmt"
	"math"
	"sort"
	"time"
)

const rerRangeLower, rerRangeUpper = 0.5, 1.3

type Metric struct {
	Key, Label, Unit string
	MassDependent    bool
}

var Metrics = []Metric{
	{"rer", "RER", "", false},
	{"vo2", "VO2", "mL/h", true},
	{"vco2", "VCO2", "mL/h", true},
	{"ee", "Energy expenditure", "kcal/h", true},
	{"activity", "Locomotor activity", "counts/interval", false},
	{"ambulation", "Ambulatory activity", "counts/interval", false},
	{"bodytemp", "Body temperature", "°C", false},
	{"wheel", "Wheel running distance", "m/interval", false},
	{"wheelturns", "Wheel rotations", "turns/interval", false},
	{"feed", "Food intake", "g/interval", true},
	{"drink", "Water intake", "mL/interval", true},
	{"temp", "Cage temperature", "°C", false},
	{"mass", "Body mass", "g", false},
}

func metricFor(k string) Metric {
	for _, m := range Metrics {
		if m.Key == k {
			return m
		}
	}
	return Metrics[0]
}

type Record struct {
	SourceRun                       string              `json:",omitempty"`
	ContinuousInterrupt             bool                `json:",omitempty"`
	ContinuousInterpolated          bool                `json:",omitempty"`
	ContinuousLeft, ContinuousRight string              `json:",omitempty"`
	PlotInputTime                   time.Time           `json:"-"`
	PlotSourceRun                   string              `json:"-"`
	PlotSourceRow, PlotOrder        int                 `json:"-"`
	IntakeIntervals                 map[string]*float64 `json:",omitempty"`
	Subject, Run, File              string
	Time                            time.Time
	OriginalTime                    time.Time
	SourceSubject                   string
	FilterGapBefore                 bool `json:",omitempty"`
	Values                          map[string]float64
	Row                             int
}
type Subject struct {
	ID, Animal, Cage, Run, File string
	Group                       int
	Mass                        float64
	Count                       int
	Start, End                  string
}
type Run struct {
	Photoperiod                                            *[2]float64    `json:",omitempty"`
	TimeImport                                             *TimePlotState `json:"-"`
	GroupNames                                             [2]string      `json:",omitempty"`
	ID, File, SHA256, Encoding, Delimiter                  string
	DateOrder, IntakeSuggestion                            string
	Format, InputIntakeMode, FeedInputMode, DrinkInputMode string
	Start, End                                             string
	Count                                                  int
	Interval                                               float64
}
type Dataset struct {
	TimeState  *TimePlotState `json:"-"`
	TimeExport *TimePlotState `json:"-"`
	FilterData *SharedFilter  `json:"-"`
	DataSource *DataSourceInfo
	Subjects   []Subject
	Runs       []Run
	Metrics    []Metric
	Warnings   []string
	Records    []Record
	Inputs     map[string][]byte
	Plan       *RunToolsConfig
}
type Assignment struct {
	ID    string
	Group int
	Mass  float64
}
type AnimalCurve struct {
	ID, Color string
}
type Config struct {
	ShowStartArrow                              bool
	StartArrowText                              string
	PlotYMin, PlotYMax                          *float64
	FontFamily                                  string
	PlotMetrics                                 []string
	SampleAnalysis                              bool
	PlotTitle, PlotXLabel, PlotYLabel           string
	AllMetricsQC                                bool `json:"-"`
	MissingMode                                 string
	MaxGapBins                                  int
	PlotMode                                    string
	AnimalCurves                                []AnimalCurve
	Metric, Title, YLabel, XLabel               string
	GroupNames                                  [2]string
	Colors                                      [2]string
	Align, RollMode, IntakeMode                 string
	BinMinutes                                  float64
	Rolling                                     int
	Start, End                                  float64
	Light, Dark                                 float64
	RemoveOutliers                              bool
	FilterRERRange                              bool
	PhaseTicks                                  bool
	ShowSEM, ShowIndividual, ShowDark, ShowGrid bool
	Width, Height, FontSize, LineWidth          float64
	YMin, YMax                                  *float64
	Assignments                                 []Assignment
	Offsets                                     map[string]float64
}

func defaultConfig() Config {
	return Config{FontFamily: "Arial", MissingMode: "linear", MaxGapBins: 3, PlotMode: "group", Metric: "rer", Title: "Respiratory exchange ratio", XLabel: "Time (h)", GroupNames: [2]string{"Group A", "Group B"}, Colors: [2]string{"#2563EB", "#E38B2C"}, Align: "clock", RollMode: "center", IntakeMode: "interval", BinMinutes: 10, Rolling: 1, End: 72, Light: 7, Dark: 19, ShowSEM: true, ShowDark: true, PhaseTicks: true, Width: 1000, Height: 520, FontSize: 17, LineWidth: 2.2, Offsets: map[string]float64{}}
}

func sourceTime(r Record) time.Time {
	if !r.OriginalTime.IsZero() {
		return r.OriginalTime
	}
	return r.Time
}
func (c *Config) validate() error {
	if !validFontFamily(c.FontFamily) {
		return fmt.Errorf("请选择列表中的绘图字体")
	}
	if c.PlotYMin != nil && !finite(*c.PlotYMin) || c.PlotYMax != nil && !finite(*c.PlotYMax) {
		return fmt.Errorf("绘图Y轴范围必须为有限数值")
	}
	if c.PlotYMin != nil && c.PlotYMax != nil && (*c.PlotYMax <= *c.PlotYMin || *c.PlotYMax-*c.PlotYMin <= math.Max(math.Abs(*c.PlotYMax), math.Abs(*c.PlotYMin))*1e-12) {
		return fmt.Errorf("绘图Y轴上限必须大于下限，且范围不能过小")
	}
	if c.MissingMode != "" && c.MissingMode != "linear" && c.MissingMode != "preserve" {
		return fmt.Errorf("请选择短缺失插值或保留断点")
	}
	if c.MaxGapBins < 0 || c.MaxGapBins > 120 {
		return fmt.Errorf("最大连续补点数必须在0–120个分箱之间")
	}
	if c.PlotMode != "" && c.PlotMode != "group" && c.PlotMode != "individual" {
		return fmt.Errorf("请选择组均值或个体曲线绘图模式")
	}
	if c.usesAnimalCurves() {
		if len(c.AnimalCurves) > 8 {
			return fmt.Errorf("同图最多绘制8只动物，请减少所选动物")
		}
		seen := map[string]bool{}
		for _, a := range c.AnimalCurves {
			if a.ID == "" || seen[a.ID] {
				return fmt.Errorf("个体曲线的动物ID不能为空或重复")
			}
			seen[a.ID] = true
			if !validCurveColor(a.Color) {
				return fmt.Errorf("动物%s的颜色必须为 #RRGGBB", a.ID)
			}
		}
	}
	if c.Rolling < 1 || c.Rolling > 12 {
		return fmt.Errorf("滚动平均点数必须在 1–12 之间")
	}
	if c.BinMinutes < 0.1 || c.BinMinutes > 1440 {
		return fmt.Errorf("时间分箱必须在 0.1–1440 分钟之间")
	}
	if !finite(c.Start) || !finite(c.End) || c.End <= c.Start {
		return fmt.Errorf("结束时间必须大于开始时间，且均为有限数值")
	}
	if (c.End-c.Start)*60/c.BinMinutes > 100000 {
		return fmt.Errorf("时间点过多，请增大分箱或缩短分析时间")
	}
	if c.Align != "clock" && c.Align != "elapsed" && c.Align != "absolute" {
		return fmt.Errorf("无效的时间对齐方式")
	}
	if c.RollMode != "center" && c.RollMode != "trailing" {
		return fmt.Errorf("无效的滚动窗口位置")
	}
	if c.IntakeMode != "interval" && c.IntakeMode != "cumulative" && c.IntakeMode != "per-run" {
		return fmt.Errorf("无效的摄食/饮水数据类型")
	}
	if c.Light < 0 || c.Light >= 24 || c.Dark < 0 || c.Dark >= 24 || c.Light == c.Dark {
		return fmt.Errorf("请设置不同的开灯、关灯时刻（0–24）")
	}
	if c.Width < 500 || c.Width > 4000 || c.Height < 280 || c.Height > 2500 {
		return fmt.Errorf("图宽应在 500–4000，高在 280–2500")
	}
	if c.FontSize < 8 || c.FontSize > 40 || c.LineWidth < 0.3 || c.LineWidth > 10 {
		return fmt.Errorf("字体或线宽超出允许范围")
	}
	if c.YMin != nil && !finite(*c.YMin) || c.YMax != nil && !finite(*c.YMax) {
		return fmt.Errorf("Y轴范围必须为有限数值")
	}
	if c.YMin != nil && c.YMax != nil && *c.YMax <= *c.YMin {
		return fmt.Errorf("Y轴上限必须大于下限")
	}
	for _, s := range c.Colors {
		if len(s) != 7 || s[0] != '#' {
			return fmt.Errorf("颜色必须为 #RRGGBB")
		}
		for _, r := range s[1:] {
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
				return fmt.Errorf("颜色必须为 #RRGGBB")
			}
		}
	}
	for _, a := range c.Assignments {
		if a.Group < -1 || a.Group > 1 || !finite(a.Mass) || a.Mass < 0 {
			return fmt.Errorf("无效的动物分组或体重")
		}
	}
	for _, v := range c.Offsets {
		if !finite(v) || math.Abs(v) > 87600 {
			return fmt.Errorf("无效的批次时间偏移")
		}
	}
	return nil
}

type Point struct {
	ImputedBins int `json:",omitempty"`
	X           float64
	Mean, SEM   *float64
	N           int
}
type Series struct {
	Group       int
	Name, Color string
	N           int
	Points, Raw []Point
}
type Individual struct {
	ID, Color   string
	Group       int
	Points, Raw []Point
}
type Exclusion struct {
	Subject, Run, Time, Metric, Reason string
	Value                              float64
	Lower, Upper                       *float64
}
type ExcludedTimepoint struct {
	Subject, Run, Time string
	RER                float64
	Rule               string
	TriggerMetrics     []string
}
type SubjectMean struct {
	ID, Run              string
	Group                int
	Mass                 float64
	N                    int
	Overall, Light, Dark *float64
}
type StatResult struct {
	ModelDetails                           *BoxDiagnostics `json:",omitempty"`
	Period, Method, Note                   string
	N                                      [2]int
	Mean                                   [2]*float64
	Difference, Low, High, P, InteractionP *float64
	DF                                     int
}
type Analysis struct {
	TimePlotAxis       bool         `json:"-"`
	CSVOnly            bool         `json:",omitempty"`
	TemporaryCSV       *TimeCSVInfo `json:",omitempty"`
	FontInfo           map[string]interface{}
	TimePlots          []TimePlotGraph    `json:",omitempty"`
	TimeRequest        *Config            `json:",omitempty"`
	SampleDiagnostics  []SampleDiagnostic `json:",omitempty"`
	SampleEvents       []DiagnosticEvent  `json:"-"`
	DataSource         *DataSourceInfo
	FilterCuts         map[phaseKey]bounds `json:"-"`
	Imputations        []PlotImputation    `json:"-"`
	FooterNote         string              `json:"-"`
	Readings           []alignedRecord     `json:"-"`
	Config             Config
	Series             []Series
	Individuals        []Individual
	Excluded           []Exclusion
	ExcludedTimepoints []ExcludedTimepoint
	Means              []SubjectMean
	Stats              []StatResult
	Warnings           []string
	Reference          string
	Summary            map[string]int
	MinY, MaxY         float64
	SVG                string
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
func ptr(x float64) *float64 {
	if !finite(x) {
		return nil
	}
	v := x
	return &v
}
func mean(x []float64) float64 {
	if len(x) == 0 {
		return math.NaN()
	}
	s := 0.
	for _, v := range x {
		s += v
	}
	return s / float64(len(x))
}
func sd(x []float64) float64 {
	if len(x) < 2 {
		return math.NaN()
	}
	m := mean(x)
	s := 0.
	for _, v := range x {
		s += (v - m) * (v - m)
	}
	return math.Sqrt(s / float64(len(x)-1))
}
func median(x []float64) float64 {
	if len(x) == 0 {
		return math.NaN()
	}
	v := append([]float64(nil), x...)
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return (v[n/2-1] + v[n/2]) / 2
}
func lightAt(t time.Time, c Config) bool {
	h := float64(t.Hour()) + float64(t.Minute())/60 + float64(t.Second())/3600
	return math.Mod(h-c.Light+24, 24) < math.Mod(c.Dark-c.Light+24, 24)
}
func day(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func stamp(t time.Time) string  { return t.Format("2006-01-02 15:04:05") }
