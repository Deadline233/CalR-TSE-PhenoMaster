package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedTimeCSVHeaderBodyAndReimport(t *testing.T) {
	for _, names := range [][2]string{{"对照组, Ctrl", "处理\"组"}, {"same", "same"}, {"1", "0"}} {
		t.Run(names[0], func(t *testing.T) {
			d, c := sharedFilterFixture(t)
			c.GroupNames = names
			c.Assignments = []Assignment{{ID: d.Subjects[0].ID, Group: 1, Mass: 31}}
			a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
			t.Cleanup(a.cleanupTimeCSV)
			id := stageTimeForTest(t, a, c)
			w := filterHTTP(t, a, "clean-csv", timeCSVRequest{FilterSnapshotID: id})
			if w.Code != 200 {
				t.Fatal(w.Body.String())
			}
			reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(w.Body.Bytes(), []byte("\xef\xbb\xbf"))))
			reader.FieldsPerRecord = -1
			rows, e := reader.ReadAll()
			if e != nil {
				t.Fatal(e)
			}
			animal, main := -1, -1
			for i, row := range rows {
				if len(row) >= 4 && row[0] == "Box" && row[1] == "Animal No." {
					animal = i
				}
				if len(row) >= 4 && row[0] == "Date" && row[1] == "Time" {
					main = i
				}
			}
			if animal < 0 || main < 0 || idx(rows[animal], "Group.Code") < 0 || idx(rows[main], "Group.Code") < 0 {
				t.Fatal("missing named Group and numeric Group.Code contract")
			}
			for _, row := range rows[animal+1 : main-1] {
				if len(row) < 5 {
					continue
				}
				if row[1] == d.Subjects[0].ID && (row[3] != names[1] || row[4] != "1" || row[2] != "31") {
					t.Fatal("UI assignment/name not exported in animal header", row)
				}
			}
			for _, row := range rows[main+2:] {
				group, code := value(row, idx(rows[main], "Group")), value(row, idx(rows[main], "Group.Code"))
				want := names[0]
				if code == "1" {
					want = names[1]
				}
				if group != want {
					t.Fatal("body name/code mismatch", group, code, want)
				}
			}
			reimport := &Dataset{}
			if e = addFile(reimport, "named.csv", w.Body.Bytes(), "DMY"); e != nil {
				t.Fatal(e)
			}
			if reimport.Runs[0].GroupNames != names {
				t.Fatal(reimport.Runs[0].GroupNames)
			}
			var exported Subject
			for _, s := range reimport.Subjects {
				if s.Animal == d.Subjects[0].ID {
					exported = s
				}
			}
			if exported.Group != 1 || exported.Mass != 31 {
				t.Fatal("reimport lost assigned group/mass", exported)
			}
			_, restored := datasetViewForTest(t, reimport)
			if restored.GroupNames != names {
				t.Fatal("view did not restore names", restored.GroupNames)
			}
		})
	}
}

func TestTimeCSVTemporaryCacheNamesAndLifecycle(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	id := stageTimeForTest(t, a, c)
	if a.timeCSV == nil {
		t.Fatal("Time plots did not automatically save a temporary CSV")
	}
	oldPath, oldID := a.timeCSV.Path, a.timeCSV.Info.ID
	before, e := os.ReadFile(oldPath)
	if e != nil {
		t.Fatal(e)
	}
	info, same, e := a.prepareTimeCSV(timeCSVRequest{FilterSnapshotID: id})
	if e != nil || info.ID != oldID || !bytes.Equal(before, same) || a.timeCSV.Path != oldPath {
		t.Fatal("same version was not reused", e)
	}
	names := [2]string{"已设置A组", "已设置B组"}
	info, renamed, e := a.prepareTimeCSV(timeCSVRequest{FilterSnapshotID: id, GroupNames: &names})
	if e != nil || info.SnapshotID != id || info.ID == oldID || !bytes.Contains(renamed, []byte(names[1])) {
		t.Fatal("rename did not refresh CSV", e)
	}
	if _, e = os.Stat(oldPath); !os.IsNotExist(e) {
		t.Fatal("obsolete temporary file retained", e)
	}
	if a.filterSnapshot.Info.SnapshotID != id || a.filterSnapshot.Config.GroupNames == names {
		t.Fatal("CSV labels modified filtering snapshot")
	}
	if w := filterHTTP(t, a, "time-csv-stage", timeCSVRequest{FilterSnapshotID: "stale"}); w.Code != 400 {
		t.Fatal("stale CSV source accepted")
	}
	path := a.timeCSV.Path
	a.mu.Lock()
	a.clearFilterSnapshotLocked()
	a.mu.Unlock()
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("reset did not delete temporary file", e)
	}
	if a.timeCSV != nil || a.filterSnapshot != nil {
		t.Fatal("reset kept current state")
	}
}

func TestTimeCSVNativeSaveSelectionCancelAndStaleGuard(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	id := stageTimeForTest(t, a, c)
	target := filepath.Join(t.TempDir(), "用户选择的文件.csv")
	if e := os.WriteFile(target, []byte("previous"), 0600); e != nil {
		t.Fatal(e)
	}
	a.csvPickPath = func() (string, error) { return target, nil }
	w := filterHTTP(t, a, "time-csv-save", timeCSVRequest{FilterSnapshotID: id})
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"Saved":true`)) {
		t.Fatal(w.Code, w.Body.String())
	}
	saved, _ := os.ReadFile(target)
	_, want, e := a.prepareTimeCSV(timeCSVRequest{FilterSnapshotID: id})
	if e != nil || !bytes.Equal(saved, want) {
		t.Fatal("selected target differs from temporary CSV", e)
	}
	a.csvPickPath = func() (string, error) { return "", nil }
	w = filterHTTP(t, a, "time-csv-save", timeCSVRequest{FilterSnapshotID: id})
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"Cancelled":true`)) {
		t.Fatal(w.Body.String())
	}
	a.csvPickPath = func() (string, error) {
		a.mu.Lock()
		a.clearFilterSnapshotLocked()
		a.mu.Unlock()
		return target, nil
	}
	w = filterHTTP(t, a, "time-csv-save", timeCSVRequest{FilterSnapshotID: id})
	after, _ := os.ReadFile(target)
	if w.Code != 400 || !bytes.Equal(saved, after) {
		t.Fatal("stale save changed selected target", w.Code)
	}
}

func TestTimeCSVNamesRemainSeparateFromPlotStyles(t *testing.T) {
	d, c := sharedFilterFixture(t)
	a := &app{data: d, source: d, host: "127.0.0.1:8080", token: "test"}
	t.Cleanup(a.cleanupTimeCSV)
	c.GroupNames = [2]string{"Control", "Treatment"}
	out, e := analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(d, out); e != nil {
		t.Fatal(e)
	}
	if out.TemporaryCSV == nil || out.TemporaryCSV.GroupNames != c.GroupNames {
		t.Fatal("no CSV metadata on Time plots response")
	}
	id := out.DataSource.SnapshotID
	c.Rolling = 12
	c.Colors = [2]string{"#123456", "#987654"}
	out, e = analyseTimePlots(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.publishFilterSnapshot(d, out); e != nil {
		t.Fatal(e)
	}
	if out.DataSource.SnapshotID != id {
		t.Fatal("styles changed data source")
	}
	b := defaultBoxRequest()
	if b.Config.Colors != [2]string{"#96ACD3", "#DACEB8"} {
		t.Fatal("wrong Box defaults", b.Config.Colors)
	}
	for _, color := range animalPalette {
		if strings.EqualFold(color, defaultConfig().Colors[0]) || strings.EqualFold(color, defaultConfig().Colors[1]) {
			t.Fatal("individual overlaps mean default", color)
		}
	}
	encoded, _ := json.Marshal(out.TemporaryCSV)
	if bytes.Contains(encoded, []byte(a.csvTempDir)) {
		t.Fatal("temporary filesystem path exposed")
	}
}

func TestNearConstantGroupAxisMakesProgress(t *testing.T) {
	d, c := sharedFilterFixture(t)
	c.Assignments = []Assignment{{ID: d.Subjects[0].ID, Group: 1, Mass: 31}}
	c.Metric = "rer"
	a, e := analyse(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if a.MaxY-a.MinY < .05 || len(a.SVG) > 200000 {
		t.Fatal("nearly constant values did not get a sensible finite axis")
	}
	for _, values := range [][]float64{{.8, math.Nextafter(.8, 1), 1e-18}, {0, 1, .2}, {1, 2, 0}} {
		ticks := axisTicks(values[0], values[1], values[2])
		if len(ticks) > 256 {
			t.Fatal("unbounded ticks")
		}
		for i, v := range ticks {
			if !finite(v) || i > 0 && v <= ticks[i-1] {
				t.Fatal("axis did not progress", ticks)
			}
		}
	}
}
