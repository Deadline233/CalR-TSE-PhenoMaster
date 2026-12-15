package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"unicode/utf8"
)

type TimeCSVInfo struct {
	CSVExportCounts
	PlotSettingsHash     string
	ID, SnapshotID, Name string
	GroupNames           [2]string
	Bytes                int
}
type temporaryTimeCSV struct {
	Info       TimeCSVInfo
	Path       string
	PlotConfig Config
}
type timeCSVRequest struct {
	FilterSnapshotID string
	GroupNames       *[2]string
}

func (a *app) clearFilterSnapshotLocked() {
	a.filterSnapshot = nil
	if a.timeCSV != nil {
		_ = os.Remove(a.timeCSV.Path)
		a.timeCSV = nil
	}
}
func (a *app) cleanupTimeCSV() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.clearFilterSnapshotLocked()
	if a.csvTempDir != "" {
		_ = os.RemoveAll(a.csvTempDir)
		a.csvTempDir = ""
	}
}

func (a *app) stageTimeCSV(s *FilterSnapshot, names [2]string, plots ...Config) (*TimeCSVInfo, error) {
	rawNames := names
	names = exportGroupNames(names)
	for _, name := range names {
		if utf8.RuneCountInString(name) > 100 {
			return nil, fmt.Errorf("分组名称最多100个字符")
		}
	}
	a.mu.Lock()
	if a.filterSnapshot != s || a.data != s.Source {
		a.mu.Unlock()
		return nil, fmt.Errorf("Time plots数据已更新，请重新分析")
	}
	plot := timePlotConfig(s)
	if old := a.timeCSV; old != nil && old.Info.SnapshotID == s.Info.SnapshotID {
		plot = old.PlotConfig
	}
	if len(plots) > 0 {
		plot = plots[0]
	}
	plot.GroupNames = rawNames
	plotKey := timePlotSettingsKey(plot)
	if old := a.timeCSV; old != nil && old.Info.SnapshotID == s.Info.SnapshotID && old.Info.GroupNames == names && old.Info.PlotSettingsHash == plotKey {
		if _, e := os.Stat(old.Path); e == nil {
			info := old.Info
			a.mu.Unlock()
			return &info, nil
		}
	}
	if a.csvTempDir == "" {
		var e error
		a.csvTempDir, e = os.MkdirTemp("", "TSE_TimePlot_session_")
		if e != nil {
			a.mu.Unlock()
			return nil, fmt.Errorf("无法建立Time plots临时目录：%w", e)
		}
	}
	dir := a.csvTempDir
	a.mu.Unlock()
	copy := *s
	copy.Config.GroupNames = names
	copy.PlotConfig = &plot
	b, counts, e := buildTimeCSV(&copy)
	if e != nil {
		return nil, e
	}
	f, e := os.CreateTemp(dir, "Time_plots_*.csv")
	if e != nil {
		return nil, e
	}
	path := f.Name()
	defer func() { _ = os.Remove(path) }()
	if _, e = f.Write(b); e != nil {
		_ = f.Close()
		return nil, e
	}
	if e = f.Close(); e != nil {
		return nil, e
	}
	info := TimeCSVInfo{CSVExportCounts: counts, PlotSettingsHash: plotKey, ID: fmt.Sprintf("%x", sha256.Sum256(b)), SnapshotID: s.Info.SnapshotID, Name: "Time_plots_cleaned.csv", GroupNames: names, Bytes: len(b)}
	a.mu.Lock()
	if a.filterSnapshot != s || a.data != s.Source || a.csvTempDir != dir {
		a.mu.Unlock()
		return nil, fmt.Errorf("临时CSV生成期间数据已变化，请重新分析")
	}
	old := a.timeCSV
	a.timeCSV = &temporaryTimeCSV{Info: info, Path: path, PlotConfig: plot}
	a.mu.Unlock()
	if old != nil {
		_ = os.Remove(old.Path)
	}
	path = "" // Ownership transfers to the app until reset, replacement or exit.
	return &info, nil
}

func (a *app) prepareTimeCSV(req timeCSVRequest) (*TimeCSVInfo, []byte, error) {
	s, e := a.getFilterSnapshot(req.FilterSnapshotID)
	if e != nil {
		return nil, nil, e
	}
	names := s.Config.GroupNames
	a.mu.RLock()
	if a.timeCSV != nil && a.timeCSV.Info.SnapshotID == s.Info.SnapshotID {
		names = a.timeCSV.PlotConfig.GroupNames
	}
	a.mu.RUnlock()
	if req.GroupNames != nil {
		names = *req.GroupNames
	}
	info, e := a.stageTimeCSV(s, names)
	if e != nil {
		return nil, nil, e
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.filterSnapshot != s || a.timeCSV == nil || a.timeCSV.Info.ID != info.ID {
		return nil, nil, fmt.Errorf("临时CSV已更新，请重试")
	}
	b, e := os.ReadFile(a.timeCSV.Path)
	return info, b, e
}

func writeCSVAtomically(path string, b []byte) error {
	return writeFileAtomically(path, ".timeplots-save-*.csv", b)
}

func writeFileAtomically(path, pattern string, b []byte) error {
	return writeExportAtomically(path, pattern, bytes.NewReader(b))
}

func writeExportAtomically(path, pattern string, data io.Reader) error {
	f, e := os.CreateTemp(filepath.Dir(path), pattern)
	if e != nil {
		return e
	}
	temp := f.Name()
	defer os.Remove(temp)
	if _, e = io.Copy(f, data); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp, path)
}

func (a *app) handleTimeCSV(w http.ResponseWriter, r *http.Request, route string) {
	var req timeCSVRequest
	if e := decodeBody(r, &req); e != nil {
		fail(w, e)
		return
	}
	info, b, e := a.prepareTimeCSV(req)
	if e != nil {
		fail(w, e)
		return
	}
	if route == "api/time-csv-stage" {
		jsonReply(w, info)
		return
	}
	if route == "api/clean-csv" {
		attachment(w, info.Name, "text/csv; charset=utf-8")
		w.Header().Set("X-Time-CSV-ID", info.ID)
		_, _ = w.Write(b)
		return
	}
	if !a.saveDialogMu.TryLock() {
		fail(w, fmt.Errorf("另存为窗口已打开，请先完成或取消"))
		return
	}
	defer a.saveDialogMu.Unlock()
	picker := a.csvPickPath
	if picker == nil {
		picker = func() (string, error) { return nativeCSVSavePath(englishUI(r)) }
	}
	path, e := picker()
	if e != nil {
		fail(w, e)
		return
	}
	if path == "" {
		jsonReply(w, map[string]bool{"Cancelled": true})
		return
	}
	// The picker runs without holding the dataset lock. Verify again before
	// touching the user-selected target; another page may have replaced data.
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.filterSnapshot == nil || a.filterSnapshot.Info.SnapshotID != info.SnapshotID || a.filterSnapshot.Source != a.data || a.timeCSV == nil || a.timeCSV.Info.ID != info.ID {
		fail(w, fmt.Errorf("另存为期间Time plots数据或组名已更新，请重试；目标文件未写入"))
		return
	}
	if e = writeCSVAtomically(path, b); e != nil {
		fail(w, e)
		return
	}
	jsonReply(w, map[string]any{"Saved": true, "Name": filepath.Base(path), "CSV": info})
}
