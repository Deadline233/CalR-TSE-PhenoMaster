package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBundledInterfaceLanguages(t *testing.T) {
	a := &app{host: "127.0.0.1:8080", token: "locale-test"}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "http://"+a.host+"/"+a.token+"/"+path, nil)
		a.handler(w, r)
		return w
	}
	for _, route := range []string{"api/interface-text", "api/interface-text-catalog", "interface_text.js"} {
		if w := get(route); w.Code == http.StatusOK {
			t.Fatalf("obsolete editor resource remains reachable: %s", route)
		}
	}
	var catalog map[string]struct {
		Strings  map[string]string `json:"strings"`
		Patterns map[string]string `json:"patterns"`
	}
	w := get("locales.json")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &catalog) != nil {
		t.Fatal("language catalog is not available")
	}
	if catalog["en"].Strings["进阶曲线分析"] != "Advanced curve analysis" ||
		catalog["en"].Strings["请输入#RRGGBB"] == "" ||
		catalog["en"].Patterns["服务返回错误 {1}"] == "" ||
		catalog["zh"].Strings["Time plots · 时间曲线"] != "时间曲线" {
		t.Fatal("missing heading, dialog or dynamic status translations")
	}
	for route, sample := range map[string]string{
		"":                            "languageToggle",
		"i18n.js":                     "MutationObserver",
		"model_selection.svg":         "单因素 ANOVA",
		"model_selection.svg?lang=en": "One-way ANOVA",
	} {
		if w := get(route); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), sample) {
			t.Fatalf("missing embedded resource %q", route)
		}
	}
}
