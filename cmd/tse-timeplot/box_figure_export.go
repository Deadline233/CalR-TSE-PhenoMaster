package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

type boxFigureFile struct {
	Name  string `json:",omitempty"`
	Data  []byte `json:",omitempty"`
	Count int    `json:",omitempty"`
	Error string `json:",omitempty"`
}

func boxFigureHash(graphs []BoxGraph) string {
	hash := sha256.New()
	for _, graph := range graphs {
		_, _ = io.WriteString(hash, graph.SVG)
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func writeBoxFigures(ctx context.Context, graphs []BoxGraph, request BoxRequest, format string, write func(name string, data []byte) error) (int, error) {
	count := 0
	for _, graph := range graphs {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		name := graph.Key + "_boxplot"
		if format != "pdf" {
			if err := write(name+".svg", []byte(graph.SVG)); err != nil {
				return count, err
			}
			count++
		}
		if format != "svg" {
			pdf, err := boxPDF(graph, request)
			if err != nil {
				return count, err
			}
			if err = write(name+".pdf", pdf); err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

func (a *app) handleBoxFigures(w http.ResponseWriter, r *http.Request, report *BoxReport, native bool) {
	query := r.URL.Query()
	format, metric := query.Get("format"), query.Get("metric")
	if expected := query.Get("figureHash"); expected != "" && expected != boxFigureHash(report.Graphs) {
		fail(w, fmt.Errorf("图形已更新，请重新生成后导出"))
		return
	}
	if format != "svg" && format != "pdf" && format != "both" {
		fail(w, fmt.Errorf("请选择 SVG、PDF 或两种格式"))
		return
	}
	graphs := make([]BoxGraph, 0, len(report.Graphs))
	for _, graph := range report.Graphs {
		if metric == "" || graph.Metric == metric {
			graphs = append(graphs, graph)
		}
	}
	if len(graphs) == 0 {
		fail(w, fmt.Errorf("没有可导出的箱线图"))
		return
	}
	if !native {
		w.Header().Set("Content-Type", "application/x-ndjson")
		encoder := json.NewEncoder(w)
		count, err := writeBoxFigures(r.Context(), graphs, report.Request, format, func(name string, data []byte) error {
			return encoder.Encode(boxFigureFile{Name: name, Data: data})
		})
		if err != nil {
			_ = encoder.Encode(boxFigureFile{Error: err.Error()})
		} else {
			_ = encoder.Encode(boxFigureFile{Count: count})
		}
		return
	}
	if !a.saveDialogMu.TryLock() {
		fail(w, fmt.Errorf("另存为窗口已打开，请先完成或取消"))
		return
	}
	defer a.saveDialogMu.Unlock()
	picker := a.exportPickDirectory
	if picker == nil {
		picker = func() (string, error) { return nativeExportDirectory(englishUI(r)) }
	}
	parent, err := picker()
	if err != nil {
		fail(w, err)
		return
	}
	if parent == "" {
		jsonReply(w, map[string]bool{"Cancelled": true})
		return
	}
	dir, err := os.MkdirTemp(parent, "BoxPlots-")
	if err != nil {
		fail(w, err)
		return
	}
	count, err := writeBoxFigures(r.Context(), graphs, report.Request, format, func(name string, data []byte) error {
		return os.WriteFile(filepath.Join(dir, name), data, 0600)
	})
	if err != nil {
		_ = os.RemoveAll(dir) // Only this request's newly created folder.
		fail(w, err)
		return
	}
	jsonReply(w, map[string]any{"Name": filepath.Base(dir), "Count": count})
}
