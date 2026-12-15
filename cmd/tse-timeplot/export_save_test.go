package main

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeExportSaveUsesOnlyDialogTarget(t *testing.T) {
	dir := t.TempDir()
	a := &app{host: "127.0.0.1:8080", token: "test"}
	save := func(name, data string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "http://"+a.host+"/"+a.token+"/api/export-save", strings.NewReader(data))
		req.Header.Set("X-TSE-Export-Name", url.PathEscape(name))
		response := httptest.NewRecorder()
		a.handler(response, req)
		return response
	}
	for _, ext := range []string{".csv", ".svg", ".pdf", ".zip", ".txt", ".json"} {
		t.Run(ext, func(t *testing.T) {
			suggested, chosen := "推荐文件名"+ext, "用户选择的名称"+ext
			a.exportPickPath = func(name string) (string, error) {
				if name != suggested {
					t.Fatalf("bad suggested name %q", name)
				}
				return filepath.Join(dir, chosen), nil
			}
			const payload = "exact export bytes\x00\xff"
			w := save(suggested, payload)
			var resp struct {
				Saved bool
				Name  string
			}
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resp) != nil || !resp.Saved || resp.Name != chosen {
				t.Fatalf("save result %d: %s", w.Code, w.Body)
			}
			data, err := os.ReadFile(filepath.Join(dir, chosen))
			if err != nil || string(data) != payload {
				t.Fatal("save altered bytes or target", err)
			}
		})
	}
	a.exportPickPath = func(string) (string, error) { return "", nil }
	if w := save("chart.pdf", "data"); w.Code != 200 || !strings.Contains(w.Body.String(), "\"Cancelled\":true") {
		t.Fatal("cancel did not return cancellation", w.Code, w.Body.String())
	}
	a.exportPickPath = func(string) (string, error) {
		t.Fatal("invalid suggestion opened a dialog")
		return "", nil
	}
	for _, name := range []string{"../chart.pdf", `C:\chart.pdf`, "plot.exe", ""} {
		if w := save(name, "data"); w.Code != 400 {
			t.Fatal("accepted invalid basename", name)
		}
	}
}

func TestInterruptedNativeExportLeavesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.csv")
	if err := os.WriteFile(path, []byte("previous contents"), 0600); err != nil {
		t.Fatal(err)
	}
	e := writeExportAtomically(path, ".test-export-*", io.MultiReader(strings.NewReader("partial"), errorExportReader{}))
	if e != io.ErrUnexpectedEOF {
		t.Fatal("interrupted write was accepted", e)
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "previous contents" {
		t.Fatal("interrupted write altered existing file", err)
	}
}

type errorExportReader struct{}

func (errorExportReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
