package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
)

func resultCSVRows(t *testing.T, b []byte) ([]map[string]string, []map[string]string) {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	animals, main := -1, -1
	for i, row := range rows {
		if len(row) > 1 && row[0] == "Box" && row[1] == "Animal No." {
			animals = i
		}
		if len(row) > 1 && row[0] == "Date" && row[1] == "Time" {
			main = i
		}
	}
	if animals < 0 || main < 0 {
		t.Fatal("missing header/body")
	}
	convert := func(header []string, values [][]string) []map[string]string {
		var out []map[string]string
		for _, row := range values {
			if len(row) == 0 {
				continue
			}
			v := map[string]string{}
			for i, k := range header {
				v[k] = value(row, i)
			}
			out = append(out, v)
		}
		return out
	}
	return convert(rows[animals], rows[animals+1:main-1]), convert(rows[main], rows[main+2:])
}

func TestTimeResultRetainsNonWithoutChangingABFilter(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.GroupNames = [2]string{"对照", "处理"}
	c.Assignments = []Assignment{{ID: d.Subjects[0].ID, Group: -1, Mass: 31}}
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	w := filterHTTP(t, a, "time-edits-complete", c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var report Analysis
	if e := json.Unmarshal(w.Body.Bytes(), &report); e != nil {
		t.Fatal(e)
	}
	if report.CSVOnly || report.TemporaryCSV == nil {
		t.Fatal("normal A/B analysis was not returned")
	}
	info := report.TemporaryCSV
	if info.NonAnimals != 1 || info.NonRows != 48 || info.ExportRows != 192 || info.ExportAnimals != 4 {
		t.Fatal(info)
	}
	if report.DataSource.InputRows != 144 || report.DataSource.KeptRows != 144 {
		t.Fatal("Non affected A/B source", report.DataSource)
	}
	w = filterHTTP(t, a, "clean-csv", timeCSVRequest{FilterSnapshotID: report.DataSource.SnapshotID})
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	header, body := resultCSVRows(t, w.Body.Bytes())
	found, rawBad := false, false
	for _, row := range header {
		if row["Animal No."] == d.Subjects[0].ID {
			found = row["Group"] == "Non" && row["Group.Code"] == "2" && row["Weight [g]"] == "31"
		}
	}
	for _, row := range body {
		if row["Animal No."] == d.Subjects[0].ID {
			if row["Group"] != "Non" || row["Group.Code"] != "2" {
				t.Fatal(row)
			}
			if row["RER"] == "1.5" {
				rawBad = true
			}
		}
	}
	if !found || !rawBad {
		t.Fatal("Non header or unfiltered retained readings missing")
	}
	if !bytes.Contains(w.Body.Bytes(), []byte("retained_unfiltered")) {
		t.Fatal("Non processing not documented")
	}
	reloaded := &Dataset{}
	if e := addFile(reloaded, "result.csv", w.Body.Bytes(), "DMY"); e != nil {
		t.Fatal(e)
	}
	seen := 0
	for _, s := range reloaded.Subjects {
		if s.Group < 0 {
			seen++
		}
	}
	if seen != 1 {
		t.Fatal("Non code 2 reimported into A/B", reloaded.Subjects)
	}
}

func TestTimeResultAllNonCanConfirmAndRoundTrip(t *testing.T) {
	d, c := sharedFilterFixture(t)
	for _, s := range d.Subjects {
		c.Assignments = append(c.Assignments, Assignment{ID: s.ID, Group: -1, Mass: s.Mass})
	}
	c.PlotMode = "individual"
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	w := filterHTTP(t, a, "time-edits-complete", c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var report Analysis
	_ = json.Unmarshal(w.Body.Bytes(), &report)
	if !report.CSVOnly || report.SVG != "" || report.TemporaryCSV.NonAnimals != 4 || report.TemporaryCSV.NonRows != 192 {
		t.Fatal("all-Non export did not complete without fake analysis")
	}
	w = filterHTTP(t, a, "clean-csv", timeCSVRequest{FilterSnapshotID: report.DataSource.SnapshotID})
	_, body := resultCSVRows(t, w.Body.Bytes())
	if len(body) != 192 {
		t.Fatal(len(body))
	}
	for _, row := range body {
		if row["Group"] != "Non" || row["Group.Code"] != "2" {
			t.Fatal(row)
		}
	}
	ds := &Dataset{}
	if e := addFile(ds, "non.csv", w.Body.Bytes(), "DMY"); e != nil {
		t.Fatal(e)
	}
	for _, s := range ds.Subjects {
		if s.Group != -1 {
			t.Fatal("Non lost on reimport", s)
		}
	}
}

func TestNonExportUsesFullSourceIntakeAndCommonWindow(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.Start, c.End = 4, 6
	c.Assignments = []Assignment{{ID: d.Subjects[0].ID, Group: -1, Mass: 25}}
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	id := stageTimeForTest(t, a, c)
	w := filterHTTP(t, a, "clean-csv", timeCSVRequest{FilterSnapshotID: id})
	_, body := resultCSVRows(t, w.Body.Bytes())
	n := 0
	first := true
	for _, row := range body {
		if row["Group.Code"] != "2" {
			continue
		}
		n++
		if first {
			if row["Feed"] == "" || row["Feed"] == "0" {
				t.Fatal("Non interval at cropped start was lost")
			}
			first = false
		}
		if !strings.HasPrefix(row["Date"], "01/11/2026") {
			t.Fatal(row)
		}
	}
	if n != 4 {
		t.Fatal("Non records escaped or shrank common [4,6) window", n)
	}
}
