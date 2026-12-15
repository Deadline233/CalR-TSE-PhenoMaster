package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func decodeBody(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	d.DisallowUnknownFields()
	return d.Decode(v)
}
func (a *app) handleBoxes(w http.ResponseWriter, r *http.Request, path string) {
	request := defaultBoxRequest()
	if e := decodeBody(r, &request); e != nil {
		fail(w, e)
		return
	}
	data, config, e := a.selectAnalysisData(request.Config, request.UseRawData, request.FilterSnapshotID)
	if e != nil {
		fail(w, e)
		return
	}
	request.Config = config
	if request.UseRawData {
		request.FilterSnapshotID = ""
	}
	if path == "api/box-days" {
		info, e := getBoxDays(data, request)
		if e != nil {
			fail(w, e)
			return
		}
		jsonReply(w, info)
		return
	}
	report, e := makeBoxReport(data, request)
	if e != nil {
		fail(w, e)
		return
	}
	switch path {
	case "api/boxplots":
		report.FigureHash = boxFigureHash(report.Graphs)
		jsonReply(w, report)
	case "api/box-figures", "api/box-figures-save":
		a.handleBoxFigures(w, r, report, path == "api/box-figures-save")
	case "api/box-regression-svg", "api/box-regression-pdf":
		serveRegression(w, report, request.GraphKey, r.URL.Query().Get("period"), path == "api/box-regression-pdf")
	case "api/box-svg", "api/box-pdf":
		graphs := report.Graphs
		if request.GraphKey != "" {
			graphs = nil
			for _, g := range report.Graphs {
				if g.Key == request.GraphKey {
					graphs = append(graphs, g)
				}
			}
		}
		if len(graphs) != 1 {
			fail(w, fmt.Errorf("单图导出请选择一个指标及对应图形；逐日模式需要指定测试天"))
			return
		}
		g := graphs[0]
		if path == "api/box-svg" {
			attachment(w, g.Key+"_boxplot.svg", "image/svg+xml")
			_, _ = io.WriteString(w, g.SVG)
		} else {
			b, e := boxPDF(g, report.Request)
			if e != nil {
				fail(w, e)
				return
			}
			attachment(w, g.Key+"_boxplot.pdf", "application/pdf")
			_, _ = w.Write(b)
		}
	case "api/box-data-csv", "api/box-statistics-csv", "api/box-readings-csv", "api/box-data-bundle":
		var data []byte
		var err error
		name := "box_subject_means.csv"
		mime := "text/csv; charset=utf-8"
		switch path {
		case "api/box-statistics-csv":
			name = "box_statistics.csv"
			data, err = boxDataCSV(report, request.GraphKey, "statistics")
		case "api/box-readings-csv":
			name = "box_readings.csv"
			data, err = boxReadingsCSV(report, request.GraphKey)
		case "api/box-data-bundle":
			name = "box_data.zip"
			mime = "application/zip"
			data, err = boxDataBundle(report, request.GraphKey)
		default:
			data, err = boxDataCSV(report, request.GraphKey, "animals")
		}
		if err != nil {
			fail(w, err)
			return
		}
		attachment(w, name, mime)
		_, _ = w.Write(data)
	case "api/box-bundle":
		b, e := boxBundle(data, report)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "boxplots_analysis.zip", "application/zip")
		_, _ = w.Write(b)
	default:
		http.NotFound(w, r)
	}
}
func (a *app) handleRunTools(w http.ResponseWriter, r *http.Request, path string) {
	source := a.sourceDataset()
	if source == nil {
		fail(w, fmt.Errorf("请先导入数据"))
		return
	}
	if path == "api/run-reset" {
		a.mu.Lock()
		a.data = source
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, source)
		return
	}
	c := defaultRunTools()
	if e := decodeBody(r, &c); e != nil {
		fail(w, e)
		return
	}
	if path == "api/run-window" {
		if c.Mode != "combine" {
			fail(w, fmt.Errorf("合并时间范围仅适用于Combine"))
			return
		}
		_, p, e := prepareRunsInternal(source, c, true)
		if e != nil {
			fail(w, e)
			return
		}
		jsonReply(w, p)
		return
	}
	if path == "api/run-bundle" {
		b, e := runBundle(source, c)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "prepared_runs.zip", "application/zip")
		_, _ = w.Write(b)
		return
	}
	data, preview, e := prepareRuns(source, c)
	if e != nil {
		fail(w, e)
		return
	}
	switch path {
	case "api/run-csv", "api/run-report":
		if c.Mode != "combine" {
			fail(w, fmt.Errorf("单独CSV和TXT导出适用于Combine；其他模式请导出整理包"))
			return
		}
		c = *data.Plan
		if path == "api/run-csv" {
			attachment(w, "combined.csv", "text/csv; charset=utf-8")
			payload, e := preparedCSVExport(data, c.IntakeMode, processingExportFormat(c))
			if e != nil {
				fail(w, e)
				return
			}
			_, _ = w.Write(payload)
		} else {
			attachment(w, "processing_report.txt", "text/plain; charset=utf-8")
			_, _ = w.Write(runProcessingReport(source, data, c, preview))
		}
	case "api/run-preview":
		jsonReply(w, preview)
	case "api/run-apply":
		a.mu.Lock()
		if a.source == nil {
			a.source = source
		}
		if a.source != source {
			a.mu.Unlock()
			fail(w, fmt.Errorf("原始数据已变化，请重新预览"))
			return
		}
		a.data = data
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		a.view(w, data)
	default:
		http.NotFound(w, r)
	}
}
