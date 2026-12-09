package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func boxNumberingFixture(t *testing.T) *Dataset {
	t.Helper()
	d := &Dataset{}
	// Intentionally import the middle experiment before the earliest one.
	for _, spec := range []struct {
		name, date string
		boxes      []string
		firstID    int
	}{{"middle.csv", "2026-11-02", []string{"10", "2", "1"}, 201}, {"earliest.csv", "2026-10-16", []string{"2", "10"}, 101}, {"latest.csv", "2026-11-20", []string{"9", "1"}, 301}} {
		var b strings.Builder
		b.WriteString("Box,Animal No.,Weight [g]\n")
		for i, box := range spec.boxes {
			fmt.Fprintf(&b, "%s,%d,%g\n", box, spec.firstID+i, 20+float64(i))
		}
		b.WriteString("\nDate,Time,Animal No.,BOX,RER,Weight,Feed,Drink,Group\n")
		for i, box := range spec.boxes {
			for hour := 8; hour <= 10; hour++ {
				fmt.Fprintf(&b, "%s,%02d:00:00,%d,%s,%g,%g,%g,%g,%d\n", spec.date, hour, spec.firstID+i, box, .7+float64(i)*.01, 20+float64(i), .01*float64(hour), .02*float64(hour), i%2)
			}
		}
		if e := addFile(d, spec.name, []byte(b.String()), "YMD"); e != nil {
			t.Fatal(e)
		}
	}
	return d
}

func TestCombineBOXChronologyNumericOrderAndSourceImmutability(t *testing.T) {
	d := boxNumberingFixture(t)
	before, _ := json.Marshal(d)
	out, p, e := prepareRuns(d, defaultRunTools())
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]string{"R02:101": "2", "R02:102": "10", "R01:201": "13", "R01:202": "12", "R01:203": "11", "R03:301": "15", "R03:302": "14"}
	if len(out.Subjects) != len(want) || len(out.Records) != len(d.Records) || len(p.BoxRenumbering) != len(want) {
		t.Fatal(p)
	}
	original := map[string]Subject{}
	for _, s := range d.Subjects {
		original[s.ID] = s
	}
	for _, s := range out.Subjects {
		if s.Cage != want[s.ID] {
			t.Fatal("wrong combined BOX", s, want[s.ID])
		}
		o := original[s.ID]
		if s.Animal != o.Animal || s.Group != o.Group || s.Mass != o.Mass || s.Run != o.Run {
			t.Fatal("BOX reassigned animal data", s, o)
		}
	}
	if p.BoxRenumbering[0].Run != "R02" || p.BoxRenumbering[2].Run != "R01" {
		t.Fatal("import order used instead of experiment time", p.BoxRenumbering)
	}
	byRecord := map[string]Record{}
	for _, r := range d.Records {
		byRecord[r.Subject+"@"+stamp(r.Time)] = r
	}
	for _, r := range out.Records {
		o := byRecord[r.Subject+"@"+stamp(sourceTime(r))]
		a, _ := json.Marshal(o.Values)
		b, _ := json.Marshal(r.Values)
		if !bytes.Equal(a, b) {
			t.Fatal("measurement values changed", r)
		}
	}
	again, ap, e := prepareRuns(d, defaultRunTools())
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(preparedCSV(out, "interval"), preparedCSV(again, "interval")) {
		t.Fatal("repeated preview/apply/export renumbered twice")
	}
	first, _ := json.Marshal(p.BoxRenumbering)
	second, _ := json.Marshal(ap.BoxRenumbering)
	if !bytes.Equal(first, second) {
		t.Fatal("mapping is not deterministic")
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(before, after) {
		t.Fatal("original input data mutated")
	}
}

func TestCombineBOXHeaderBodyCSVReimportAndBundleAgreement(t *testing.T) {
	d := boxNumberingFixture(t)
	c := defaultRunTools()
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	data, exportErr := preparedCSVExport(out, "interval", processingExportFormat(*out.Plan))
	if exportErr != nil {
		t.Fatal(exportErr)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	headerMap, bodyMap := map[string]string{}, map[string]string{}
	meta, body := -1, -1
	for i, row := range rows {
		if idx(row, "Box") >= 0 && idx(row, "Animal No.") >= 0 && idx(row, "Weight") >= 0 && idx(row, "Date") < 0 {
			meta = i
		}
		if idx(row, "Date") >= 0 && idx(row, "Animal No.") >= 0 {
			body = i
			break
		}
	}
	if meta < 0 || body < 0 {
		t.Fatal("missing header animal table or data table")
	}
	previousBox := int64(-1)
	for _, row := range rows[meta+1 : body] {
		if id := value(row, 1); id != "" {
			headerMap[id] = value(row, 0)
			n, ok := numericBox(headerMap[id])
			if !ok || n < previousBox {
				t.Fatal("header BOX order", row)
			}
			previousBox = n
		}
	}
	bh := rows[body]
	previousBox = -1
	for _, row := range rows[body+2:] {
		id, box := value(row, idx(bh, "Animal No.")), value(row, idx(bh, "BOX"))
		if headerMap[id] != box {
			t.Fatal("BOX header and measurement disagree", id, headerMap[id], box)
		}
		n, ok := numericBox(box)
		if !ok || n < previousBox {
			t.Fatal("data BOX order", row)
		}
		previousBox = n
		bodyMap[id] = box
	}
	if len(headerMap) != 7 || len(bodyMap) != 7 {
		t.Fatal(headerMap, bodyMap)
	}
	seen := map[string]bool{}
	for _, box := range headerMap {
		if seen[box] {
			t.Fatal("BOX collision", box)
		}
		seen[box] = true
	}
	parsed, subjects, _, _, e := parseFile("combined.csv", data, "R01", "DMY")
	if e != nil {
		t.Fatal(e)
	}
	if len(parsed) != len(out.Records) || len(subjects) != len(out.Subjects) {
		t.Fatal("reimport merged/lost independent animals")
	}
	for _, s := range subjects {
		if s.Cage != headerMap[s.Animal] {
			t.Fatal("reimport BOX mismatch", s)
		}
	}
	report := runProcessingReport(d, out, *out.Plan, p)
	for _, text := range []string{"BOX编号对应表", "BOX 10 -> 13", "BOX 1 -> 11", "顶部动物/体重表及主数据表"} {
		if !bytes.Contains(report, []byte(text)) {
			t.Fatal("audit mapping missing", text)
		}
	}
	packed, e := runBundle(d, c)
	if e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(bytes.NewReader(packed), int64(len(packed)))
	if e != nil {
		t.Fatal(e)
	}
	for _, f := range z.File {
		if f.Name != "combined.csv" && f.Name != "combined_plan.json" && f.Name != "processing_report.txt" {
			continue
		}
		rc, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(rc)
		rc.Close()
		if e != nil {
			t.Fatal(e)
		}
		switch f.Name {
		case "combined.csv":
			if !bytes.Equal(b, data) {
				t.Fatal("bundle CSV differs from direct export")
			}
		case "processing_report.txt":
			if !bytes.Contains(b, []byte("BOX 1 -> 11")) {
				t.Fatal("bundle TXT lost mapping")
			}
		case "combined_plan.json":
			var v struct{ Report RunPreview }
			if json.Unmarshal(b, &v) != nil || len(v.Report.BoxRenumbering) != 7 {
				t.Fatal("bundle JSON lost mapping")
			}
		}
	}
	if dir := os.Getenv("TSE_BOX_RENUMBER_QA_DIR"); dir != "" {
		if e = os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		for name, b := range map[string][]byte{"combined.csv": data, "processing_report.txt": report, "prepared_runs.zip": packed} {
			if e = os.WriteFile(filepath.Join(dir, name), b, 0644); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestCombineBOXEightPlusEightAndCropStableAllocation(t *testing.T) {
	d := &Dataset{}
	for run := 0; run < 2; run++ {
		var b strings.Builder
		b.WriteString("Date,Time,Animal No.,Box,RER,Weight\n")
		for animal := 8; animal >= 1; animal-- {
			for hour := 8; hour <= 10; hour++ {
				fmt.Fprintf(&b, "2026-11-%02d,%02d:00:00,%d,%d,.8,25\n", 1+run, hour, 100*run+animal, animal)
			}
		}
		if e := addFile(d, fmt.Sprintf("run%d.csv", run), []byte(b.String()), "YMD"); e != nil {
			t.Fatal(e)
		}
	}
	out, p, e := prepareRuns(d, defaultRunTools())
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range out.Subjects {
		animal, _ := strconv.Atoi(s.Animal)
		want := animal
		if s.Run == "R02" {
			want = animal - 100 + 8
		}
		if s.Cage != strconv.Itoa(want) {
			t.Fatal(s, want)
		}
	}
	// Exclude the animal occupying the highest original BOX from the final
	// window, while reserving its number and all source-animal allocations.
	for i := range d.Records {
		if d.Records[i].Subject == "R01:8" {
			d.Records[i].Time = d.Records[i].Time.Add(-time.Hour)
		}
	}
	c := defaultRunTools()
	c.CombineRange = "custom"
	c.CustomStart = "2026-11-01T10:00:00"
	c.CustomEnd = "2026-11-01T10:30:00"
	cropped, cp, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if len(cropped.Subjects) != 15 {
		t.Fatal(len(cropped.Subjects))
	}
	for i, m := range cp.BoxRenumbering {
		if m.CombinedBox != p.BoxRenumbering[i].CombinedBox {
			t.Fatal("crop changed the animal-to-BOX mapping")
		}
	}
}

func TestCombineBOXOnlyAffectsIndependentBatchCombine(t *testing.T) {
	d := requireDemo(t)
	for _, mode := range []string{"continuous", "split"} {
		c := demoRunPlan(d)
		c.Mode = mode
		if mode == "split" {
			c.SplitRun = d.Runs[0].ID
			c.Segments = []SplitSegment{{Name: "first", Start: 0, End: 12}}
		}
		out, p, e := prepareRuns(d, c)
		if e != nil {
			t.Fatal(e)
		}
		if len(p.BoxRenumbering) != 0 {
			t.Fatal("same-animal mode renumbered")
		}
		original := map[string]Subject{}
		for _, s := range d.Subjects {
			original[s.ID] = s
		}
		for _, s := range out.Subjects {
			if s.Cage != original[s.ID].Cage {
				t.Fatal("same-animal BOX changed", s)
			}
		}
	}
}
