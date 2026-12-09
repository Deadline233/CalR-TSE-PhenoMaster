package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestBoxFigureNativeBatchSavesSelectedMetricInNewDirectory(t *testing.T) {
	data, config := sharedFilterFixture(t)
	parent := t.TempDir()
	a := &app{data: data, source: data, host: "127.0.0.1:8080", token: "test",
		exportPickDirectory: func() (string, error) { return parent, nil }}
	request := defaultBoxRequest()
	request.Config = config
	request.UseRawData = true
	request.Metrics = []string{"rer", "vo2"}
	request.SplitPeriods = true
	response := filterHTTP(t, a, "box-figures-save?format=svg&metric=rer", request)
	var result struct {
		Name  string
		Count int
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Count != 3 {
		t.Fatalf("save response: %d %s", response.Code, response.Body)
	}
	dir := filepath.Join(parent, result.Name)
	for _, period := range []string{"overall", "light", "dark"} {
		body, err := os.ReadFile(filepath.Join(dir, "rer_"+period+"_boxplot.svg"))
		if err != nil || !bytes.HasPrefix(body, []byte("<svg")) {
			t.Fatalf("missing %s SVG: %v", period, err)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		t.Fatalf("contents: %v, %v", files, err)
	}
	a.exportPickDirectory = func() (string, error) { return "", nil }
	response = filterHTTP(t, a, "box-figures-save?format=pdf", request)
	entries, err := os.ReadDir(parent)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"Cancelled":true`) || err != nil || len(entries) != 1 {
		t.Fatalf("cancel: %d %s, directory: %v %v", response.Code, response.Body, entries, err)
	}
}

func readBoxTable(t *testing.T, data []byte) []map[string]string {
	t.Helper()
	rows, e := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) == 0 {
		t.Fatal("missing header")
	}
	seen := map[string]bool{}
	for _, c := range rows[0] {
		if seen[c] {
			t.Fatal("duplicate header", c)
		}
		seen[c] = true
	}
	var out []map[string]string
	for _, row := range rows[1:] {
		m := map[string]string{}
		for i, c := range rows[0] {
			m[c] = row[i]
		}
		out = append(out, m)
	}
	return out
}
func TestBoxStandaloneAnimalAndReadingExportsReconstructMeans(t *testing.T) {
	for _, daily := range []bool{false, true} {
		d := dailyFixture(t, 168)
		r := dailyRequest()
		r.Daily = daily
		r.Metrics = []string{"rer", "vo2"}
		r.FamilyScope = "all_selected"
		if !daily {
			r.Period = "All"
		}
		report, e := makeBoxReport(d, r)
		if e != nil {
			t.Fatal(e)
		}
		data, e := boxDataCSV(report, "", "animals")
		if e != nil {
			t.Fatal(e)
		}
		animals := readBoxTable(t, data)
		raw, e := boxReadingsCSV(report, "")
		if e != nil {
			t.Fatal(e)
		}
		readings := readBoxTable(t, raw)
		statsData, e := boxDataCSV(report, "", "statistics")
		if e != nil {
			t.Fatal(e)
		}
		stats := readBoxTable(t, statsData)
		wantTests := 6
		if daily {
			wantTests = 28
		}
		if len(stats) != wantTests || len(animals) != wantTests*8 || len(readings) != 2*168*8 {
			t.Fatal(daily, len(stats), len(animals), len(readings))
		}
		// Reconstruct every animal mean only from exported retained readings.
		type sum struct {
			value float64
			n     int
		}
		sums := map[string]sum{}
		for _, v := range readings {
			if v["included_after_QC"] != "true" {
				continue
			}
			y, e := strconv.ParseFloat(v["metric_value_after_input_conversion"], 64)
			if e != nil {
				t.Fatal(e)
			}
			for _, period := range strings.Split(v["matching_periods"], ";") {
				key := v["graph_key"] + "/" + period + "/" + v["subject"]
				a := sums[key]
				a.value += y
				a.n++
				sums[key] = a
			}
		}
		groupSum := map[string]sum{}
		for _, v := range animals {
			key := v["graph_key"] + "/" + v["period"] + "/" + v["subject"]
			a := sums[key]
			n, _ := strconv.Atoi(v["valid_readings"])
			y, e := strconv.ParseFloat(v["animal_mean"], 64)
			if e != nil || a.n != n || n == 0 {
				t.Fatal(v, a)
			}
			near(t, y, a.value/float64(a.n), 1e-10)
			if v["planned_comparisons"] != strconv.Itoa(wantTests) || v["correction_family"] != "all_selected_metrics" || v["p_raw"] == "" || v["p_adjusted"] == "" {
				t.Fatal("missing comparison metadata", v)
			}
			group := v["graph_key"] + "/" + v["period"] + "/" + v["group"]
			g := groupSum[group]
			g.value += y
			g.n++
			groupSum[group] = g
		}
		for _, v := range animals {
			g := groupSum[v["graph_key"]+"/"+v["period"]+"/"+v["group"]]
			m, _ := strconv.ParseFloat(v["group_mean"], 64)
			near(t, m, g.value/float64(g.n), 1e-10)
		}
		if dir := os.Getenv("TSE_BOX_QA_DIR"); dir != "" {
			name := "summary"
			if daily {
				name = "daily"
			}
			dest := filepath.Join(dir, name)
			if e = os.MkdirAll(dest, 0755); e != nil {
				t.Fatal(e)
			}
			files, e := boxDataFiles(report, "")
			if e != nil {
				t.Fatal(e)
			}
			for name, data := range files {
				if e = os.WriteFile(filepath.Join(dest, name), data, 0644); e != nil {
					t.Fatal(e)
				}
			}
			if e = os.WriteFile(filepath.Join(dest, "example_box.svg"), []byte(report.Graphs[0].SVG), 0644); e != nil {
				t.Fatal(e)
			}
		}
	}
}
func TestSingleGraphDataRetainsGlobalCorrectionFamily(t *testing.T) {
	d := dailyFixture(t, 168)
	r := dailyRequest()
	r.Metrics = []string{"rer", "vo2"}
	r.FamilyScope = "all_selected"
	report, e := makeBoxReport(d, r)
	if e != nil {
		t.Fatal(e)
	}
	all, e := boxDataCSV(report, "", "animals")
	if e != nil {
		t.Fatal(e)
	}
	one, e := boxDataCSV(report, "rer_day02", "animals")
	if e != nil {
		t.Fatal(e)
	}
	var wanted []map[string]string
	for _, v := range readBoxTable(t, all) {
		if v["graph_key"] == "rer_day02" {
			wanted = append(wanted, v)
		}
	}
	rows := readBoxTable(t, one)
	if len(rows) != 16 || !reflect.DeepEqual(rows, wanted) {
		t.Fatal("single graph recomputed or narrowed its family")
	}
	zdata, e := boxDataBundle(report, "rer_day02")
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(zdata), int64(len(zdata)))
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, ".svg") || strings.HasSuffix(f.Name, ".pdf") {
			t.Fatal("pure data bundle contains plots")
		}
		if f.Name == "box_subject_means.csv" {
			rc, _ := f.Open()
			v, _ := io.ReadAll(rc)
			rc.Close()
			if !bytes.Equal(v, one) {
				t.Fatal("ZIP changed single CSV")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no animal CSV")
	}
	if _, e := boxDataCSV(report, "missing_day", "animals"); e == nil {
		t.Fatal("unknown graph silently exported empty data")
	}
}
func TestBoxQCFlagsAndMissingPStayAuditable(t *testing.T) {
	d := dailyFixture(t, 168)
	ref := d.Records[0].Time
	c := dailyRequest()
	c.Metrics = []string{"rer"}
	c.Config.FilterRERRange = true
	for i := range d.Records {
		r := &d.Records[i]
		h := int(r.Time.Sub(ref).Hours())
		if h >= 48 && h < 72 && r.Subject != "R01:1" && r.Subject != "R01:2" && r.Subject != "R01:3" && r.Subject != "R01:4" {
			delete(r.Values, "rer")
		}
		if h == 3 && r.Subject == "R01:1" {
			r.Values["rer"] = 1.5
		}
	}
	report, e := makeBoxReport(d, c)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := boxReadingsCSV(report, "rer_day01")
	if e != nil {
		t.Fatal(e)
	}
	flag := false
	for _, row := range readBoxTable(t, raw) {
		if row["metric_value_after_input_conversion"] == "1.5" {
			if row["included_after_QC"] != "false" {
				t.Fatal(row)
			}
			flag = true
		}
	}
	if !flag {
		t.Fatal("excluded observation disappeared from audit")
	}
	stats, e := boxDataCSV(report, "", "statistics")
	if e != nil {
		t.Fatal(e)
	}
	missing := 0
	for _, row := range readBoxTable(t, stats) {
		if row["planned_comparisons"] != "14" || row["valid_comparisons"] != "12" {
			t.Fatal(row)
		}
		if row["day"] == "3" {
			if row["p_raw"] != "" || row["p_adjusted"] != "" {
				t.Fatal("unestimable P became zero or one", row)
			}
			missing++
		}
	}
	if missing != 2 {
		t.Fatal(missing)
	}
}
func TestBoxStandaloneExportHTTPRoutesAndSnapshotFields(t *testing.T) {
	d := dailyFixture(t, 48)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	r := defaultBoxRequest()
	r.Config.End = 48
	r.Metrics = []string{"rer", "vo2"}
	r.FamilyScope = "all_selected"
	r.TestMethod = "calr"
	r.FilterSnapshotID = stageTimeForTest(t, a, r.Config)
	for _, path := range []string{"box-data-csv", "box-statistics-csv", "box-readings-csv", "box-data-bundle"} {
		payload, _ := json.Marshal(r)
		w := httptest.NewRecorder()
		a.handler(w, httptest.NewRequest("POST", "http://127.0.0.1:8080/test/api/"+path, bytes.NewReader(payload)))
		if w.Code != 200 {
			t.Fatal(path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") {
			t.Fatal(w.Header())
		}
		if strings.HasSuffix(path, "bundle") {
			if _, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); e != nil {
				t.Fatal(e)
			}
		} else {
			rows := readBoxTable(t, w.Body.Bytes())
			if len(rows) == 0 {
				t.Fatal(path)
			}
		}
	}
	for _, bad := range []struct{ method, adjust, family string }{{"paired", "BH", "per_metric"}, {"calr", "bad", "per_metric"}, {"calr", "BH", "bad"}} {
		r.TestMethod = bad.method
		r.PAdjust = bad.adjust
		r.FamilyScope = bad.family
		if _, e := makeBoxReport(d, r); e == nil {
			t.Fatal("invalid statistics settings accepted", bad)
		}
	}
}
