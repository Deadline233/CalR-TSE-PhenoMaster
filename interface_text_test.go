package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterfaceTextConfigurationSurvivesRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app", "interface-text.json")
	newApp := func() *app {
		a := &app{token: "copy-test", host: "127.0.0.1:8080"}
		a.interfaceText.path = file
		return a
	}
	request := func(a *app, method, route, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://"+a.host+"/copy-test/"+route, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.handler(w, r)
		return w
	}
	valid := `{"schema":1,"rules":[{"scope":"time","source":"载入 CSV 模板","replacement":"<img src=x> 示例"},{"scope":"all","source":"读取 {1} 后得到 {2} 行","replacement":"{2} 行 · {1}","template":true},{"scope":"shared","source":"隐藏指定文字","replacement":""},{"scope":"time","source":"相同文字","replacement":"位置一","position":"#first/0:text"},{"scope":"time","source":"相同文字","replacement":"位置二","position":"#second/0:text"}]}`
	a := newApp()
	if w := request(a, "GET", "api/interface-text", ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"rules":[]`)) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := request(a, "POST", "api/interface-text", valid); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	old, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	a = newApp()
	w := request(a, "GET", "api/interface-text", "")
	var saved interfaceTextConfig
	if err := json.Unmarshal(w.Body.Bytes(), &saved); w.Code != 200 || err != nil || len(saved.Rules) != 5 ||
		saved.Rules[0].Replacement != "<img src=x> 示例" || saved.Rules[3].Position != "#first/0:text" ||
		saved.Rules[4].Position != "#second/0:text" {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	exported := request(a, "POST", "api/interface-text-export", valid)
	if exported.Code != 200 || !bytes.Contains(exported.Body.Bytes(), []byte(`"#second/0:text"`)) {
		t.Fatal("export lost positional rules", exported.Code)
	}
	for _, bad := range []string{
		`{"schema":2,"rules":[]}`, `{"schema":1,"rules":null}`, `{"schema":1,"rules":[]} {}`,
		strings.Replace(valid, `"scope":"time"`, `"scope":"unknown"`, 1),
		strings.Replace(valid, `"replacement":"{2} 行 · {1}"`, `"replacement":"{3}"`, 1),
		strings.Replace(valid, `读取 {1} 后得到 {2} 行`, `读取 {1}{2} 行`, 1),
		strings.Replace(valid, "#second/0:text", "#first/0:text", 1),
		strings.Replace(valid, `"scope":"time","source":"相同文字"`, `"scope":"all","source":"相同文字"`, 1),
		strings.Replace(valid, "#second/0:text", strings.Repeat("x", 513), 1),
	} {
		if w := request(a, "POST", "api/interface-text", bad); w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, old) {
		t.Fatal("an invalid upload overwrote the saved configuration", err)
	}
	if w := request(a, "POST", "api/interface-text", `{"schema":1,"rules":[]}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if config, err := a.interfaceText.load(); err != nil || len(config.Rules) != 0 {
		t.Fatal(config, err)
	}
	for _, tc := range []struct{ route, contains string }{
		{"", `id="toggleInterfaceText"`}, {"interface_text.js", "MutationObserver"}, {"api/interface-text-catalog", "动态占位符"},
	} {
		if w := request(a, "GET", tc.route, ""); w.Code != 200 || !strings.Contains(w.Body.String(), tc.contains) {
			t.Fatalf("missing bundled interface text resource %s", tc.route)
		}
	}
}
