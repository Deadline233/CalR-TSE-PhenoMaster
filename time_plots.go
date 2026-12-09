package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

var timeMetricKeys = []string{"vo2", "vco2", "rer", "ee", "feed", "drink"}

type TimePlotGraph struct {
	Metric, Label, SVG, Error string
	Config                    Config
	Stats                     []StatResult
	Summary                   map[string]int
	Analysis                  *Analysis `json:"-"`
}

func makeBundle(d *Dataset, a *Analysis) ([]byte, error) {
	base, e := makeSingleBundle(d, a)
	if e != nil || len(a.TimePlots) < 2 {
		return base, e
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	copyFiles := func(payload []byte, prefix string, shared bool) error {
		r, e := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
		if e != nil {
			return e
		}
		for _, f := range r.File {
			if !shared && (strings.HasPrefix(f.Name, "input/") || f.Name == "cleaned_data.csv" || f.Name == "data_source.json") {
				continue
			}
			rd, e := f.Open()
			if e != nil {
				return e
			}
			w, e := z.Create(prefix + f.Name)
			if e != nil {
				rd.Close()
				return e
			}
			_, e = io.Copy(w, rd)
			rd.Close()
			if e != nil {
				return e
			}
		}
		return nil
	}
	if e = copyFiles(base, "", true); e != nil {
		return nil, e
	}
	index := []map[string]string{}
	for _, g := range a.TimePlots {
		index = append(index, map[string]string{"metric": g.Metric, "label": g.Label, "error": g.Error, "folder": "timeplots/" + g.Metric + "/"})
		if g.Analysis == nil {
			continue
		}
		child := *g.Analysis
		child.TimePlots = nil
		child.TimeRequest = nil
		child.DataSource = a.DataSource
		child.SampleDiagnostics = nil
		child.SampleEvents = nil
		for _, r := range a.SampleDiagnostics {
			if r.Metric == g.Metric {
				child.SampleDiagnostics = append(child.SampleDiagnostics, r)
			}
		}
		for _, r := range a.SampleEvents {
			if r.Metric == g.Metric {
				child.SampleEvents = append(child.SampleEvents, r)
			}
		}
		payload, e := makeSingleBundle(d, &child)
		if e != nil {
			return nil, e
		}
		if e = copyFiles(payload, "timeplots/"+g.Metric+"/", false); e != nil {
			return nil, e
		}
	}
	w, e := z.Create("timeplots_index.json")
	if e != nil {
		return nil, e
	}
	data, _ := json.MarshalIndent(index, "", "  ")
	if _, e = w.Write(data); e != nil {
		return nil, e
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

func selectedTimeMetrics(d *Dataset, c Config) ([]string, error) {
	keys := c.PlotMetrics
	if len(keys) == 0 {
		keys = []string{c.Metric}
	}
	if len(keys) > 6 {
		return nil, fmt.Errorf("一次最多选择六项Time plots指标")
	}
	known := map[string]bool{}
	for _, m := range d.Metrics {
		known[m.Key] = true
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if !known[k] || seen[k] {
			return nil, fmt.Errorf("Time plots指标不存在或重复：%s", k)
		}
		seen[k] = true
	}
	ordered := append([]string(nil), keys...)
	if seen[c.Metric] {
		ordered = []string{c.Metric}
		for _, k := range keys {
			if k != c.Metric {
				ordered = append(ordered, k)
			}
		}
	}
	return ordered, nil
}

func analyseTimePlots(d *Dataset, c Config) (*Analysis, error) {
	c.AllMetricsQC = true
	if d == nil {
		return nil, fmt.Errorf("请先导入数据")
	}
	if c.SampleAnalysis && !c.usesAnimalCurves() {
		return nil, fmt.Errorf("样本数据分析仅可在个体曲线模式或叠加个体曲线时启用")
	}
	keys, e := selectedTimeMetrics(d, c)
	if e != nil {
		return nil, e
	}
	var root *Analysis
	var graphs []TimePlotGraph
	var warnings []string
	for _, k := range keys {
		cc := c
		cc.Metric = k
		// Auto titles follow each metric. An explicitly edited title becomes a
		// common prefix in multi-plot mode, with the metric kept identifiable.
		if len(keys) > 1 {
			auto := strings.TrimSpace(c.Title) == "" || c.Title == "Respiratory exchange ratio"
			for _, m := range Metrics {
				auto = auto || c.Title == m.Label
			}
			cc.Title = metricFor(k).Label
			if !auto {
				cc.Title = c.Title + " · " + cc.Title
			}
		}
		out, err := analyse(d, cc)
		graph := TimePlotGraph{Metric: k, Label: metricFor(k).Label, Config: cc}
		if err != nil {
			graph.Error = err.Error()
			warnings = append(warnings, graph.Label+"："+err.Error())
		} else {
			if root == nil {
				root = out
			}
			graph.Config, graph.SVG, graph.Stats, graph.Summary, graph.Analysis = out.Config, out.SVG, out.Stats, out.Summary, out
			warnings = append(warnings, out.Warnings...)
		}
		graphs = append(graphs, graph)
	}
	if root == nil {
		return nil, fmt.Errorf("所选Time plots指标均未生成有效图形：%s", strings.Join(warnings, "；"))
	}
	request := c
	request.Metric = root.Config.Metric
	root.TimeRequest = &request
	root.TimePlots = graphs
	root.Warnings = uniqueStrings(warnings)
	if c.SampleAnalysis {
		for _, g := range graphs {
			if g.Analysis == nil {
				continue
			}
			rows, events := diagnoseSamples(g.Analysis)
			root.SampleDiagnostics = append(root.SampleDiagnostics, rows...)
			root.SampleEvents = append(root.SampleEvents, events...)
		}
	}
	return root, nil
}
