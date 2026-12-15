package main

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
)

// The client can suggest a basename, but only a local dialog can select a path.
func (a *app) handleExportSave(w http.ResponseWriter, r *http.Request) {
	name, err := url.PathUnescape(r.Header.Get("X-TSE-Export-Name"))
	if err != nil || name == "" || len(name) > 255 || strings.ContainsAny(name, `<>:"/\|?*`) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		fail(w, fmt.Errorf("导出文件名无效"))
		return
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv", ".svg", ".pdf", ".zip", ".txt", ".json":
	default:
		fail(w, fmt.Errorf("不支持的导出文件格式"))
		return
	}
	if !a.saveDialogMu.TryLock() {
		fail(w, fmt.Errorf("另存为窗口已打开，请先完成或取消"))
		return
	}
	defer a.saveDialogMu.Unlock()
	pick := a.exportPickPath
	if pick == nil {
		pick = func(name string) (string, error) { return nativeExportSavePath(name, englishUI(r)) }
	}
	path, err := pick(name)
	if err != nil {
		fail(w, err)
		return
	}
	if path == "" {
		jsonReply(w, map[string]bool{"Cancelled": true})
		return
	}
	if r.Context().Err() != nil {
		return
	}
	if err := writeExportAtomically(path, ".timeplot-export-*", r.Body); err != nil {
		fail(w, err)
		return
	}
	jsonReply(w, map[string]any{"Saved": true, "Name": filepath.Base(path)})
}
