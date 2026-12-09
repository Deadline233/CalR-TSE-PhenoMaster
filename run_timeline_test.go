package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func previewFixture(spans ...[2]string) *Dataset {
	d := &Dataset{}
	for i, s := range spans {
		id := fmt.Sprintf("R%02d", i+1)
		d.Runs = append(d.Runs, Run{ID: id, File: id + ".csv", Start: s[0], End: s[1]})
		d.Subjects = append(d.Subjects, Subject{ID: id + ":1", Run: id, Start: s[0], End: s[1]})
	}
	return d
}
func checkRangeBounds(t *testing.T, l rangeLayout) {
	t.Helper()
	for _, b := range l.Bars {
		for _, at := range []time.Time{b.Start, b.End} {
			x := l.position(at)
			if !finite(x) || x < l.Left || x > l.Right {
				t.Fatal("range outside chart", x, b)
			}
		}
	}
	if !l.Compressed && l.AxisEnd.Before(l.Last) {
		t.Fatal("axis excludes the final reading")
	}
}
func TestAdaptivePreviewUnitsAndBounds(t *testing.T) {
	first := mustTime("2024-01-31 15:12:43")
	for _, tc := range []struct {
		name, unit string
		end        time.Time
	}{{"minutes", "分钟", first.Add(17*time.Minute + 59*time.Second)}, {"hours", "小时", first.Add(73*time.Hour + 9*time.Minute)}, {"weeks", "周", first.Add(33 * 24 * time.Hour)}, {"months", "个月", calendarMonths(first, 13).Add(time.Minute)}, {"years", "年", calendarMonths(first, 12*75).Add(time.Hour)}} {
		t.Run(tc.name, func(t *testing.T) {
			d := previewFixture([2]string{stamp(first), stamp(tc.end)})
			l := buildRangeLayout(d, "run", "auto")
			if l.Unit != tc.unit || l.Compressed {
				t.Fatal(l.Unit, l.Compressed)
			}
			checkRangeBounds(t, l)
			svg := runTimelineSVG(d, "run")
			if strings.Contains(svg, "15:12:43") || !strings.Contains(svg, "距最早记录（"+tc.unit+"）") {
				t.Fatal("incorrect visible unit or second precision")
			}
			dec := xml.NewDecoder(strings.NewReader(svg))
			for {
				_, e := dec.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					t.Fatal(e)
				}
			}
			if dir := os.Getenv("TSE_PREVIEW_QA_DIR"); dir != "" {
				if e := os.MkdirAll(dir, 0755); e != nil {
					t.Fatal(e)
				}
				if e := os.WriteFile(filepath.Join(dir, "range_"+tc.name+".svg"), []byte(svg), 0644); e != nil {
					t.Fatal(e)
				}
			}
		})
	}
	// A point at the final boundary is a marker entirely inside the axis.
	d := previewFixture([2]string{stamp(first), stamp(first.Add(48 * time.Hour))}, [2]string{stamp(first.Add(48 * time.Hour)), stamp(first.Add(48 * time.Hour))})
	checkRangeBounds(t, buildRangeLayout(d, "run", "continuous"))
	svg := runTimelineSVGWithMode(d, "run", "continuous")
	if !strings.Contains(svg, "width=\"2.000\"") || strings.Contains(svg, "NaN") {
		t.Fatal("single-point range not handled")
	}
}
func TestCalendarDurationsOmitSecondsAndClampDates(t *testing.T) {
	cases := [][3]string{{"2024-01-31 12:00:45", "2024-02-29 12:00:59", "1个月"}, {"2024-02-29 08:00:30", "2025-02-28 08:00:31", "1年"}, {"2020-01-03 15:04:35", "2026-02-04 16:05:59", "6年1个月1天1h1min"}, {"2026-01-01 00:00:00", "2026-01-16 03:07:59", "2周1天3h7min"}, {"2026-01-01 00:00:00", "2026-01-01 00:00:59", "不足1分钟"}}
	for _, tc := range cases {
		if got := rangeDuration(mustTime(tc[0]), mustTime(tc[1])); got != tc[2] {
			t.Fatal(tc, got)
		}
	}
	if calendarMonths(mustTime("2024-01-31 12:00:45"), 1).Day() != 29 || calendarMonths(mustTime("2024-02-29 12:00:45"), 12).Day() != 28 {
		t.Fatal("calendar anniversary drift")
	}
}
func TestWideGapPreviewChronologyAndOverlap(t *testing.T) {
	d := previewFixture([2]string{"2026-02-04 16:05:59", "2026-02-06 16:05:59"}, [2]string{"2020-01-01 15:04:35", "2020-01-03 15:04:35"})
	before, _ := json.Marshal(d)
	for _, by := range []string{"run", "subject"} {
		l := buildRangeLayout(d, by, "auto")
		if !l.Compressed || len(l.Clusters) != 2 || !l.Bars[0].Start.Before(l.Bars[1].Start) {
			t.Fatal(l)
		}
		checkRangeBounds(t, l)
		svg := runTimelineSVG(d, by)
		if strings.Contains(svg, "距最早记录（") || !strings.Contains(svg, "6年1个月1天1h1min") || !strings.Contains(svg, "横向距离不按统一时间比例") {
			t.Fatal("wide-gap preview uses axis or incorrect elapsed gap")
		}
	}
	if buildRangeLayout(d, "run", "continuous").Compressed {
		t.Fatal("override ignored")
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(before, after) {
		t.Fatal("preview changed data")
	}
	overlap := previewFixture([2]string{"2026-01-01 00:00:00", "2026-01-04 00:00:00"}, [2]string{"2026-01-02 00:00:00", "2026-01-03 00:00:00"})
	l := buildRangeLayout(overlap, "run", "durations")
	if len(l.Clusters) != 1 || !strings.Contains(runTimelineSVGWithMode(overlap, "run", "durations"), "无正间隔") {
		t.Fatal("invented negative gap")
	}
	if dir := os.Getenv("TSE_PREVIEW_QA_DIR"); dir != "" {
		for _, mode := range []string{"auto", "continuous"} {
			if e := os.WriteFile(filepath.Join(dir, "range_wide_"+mode+".svg"), []byte(runTimelineSVGWithMode(d, "run", mode)), 0644); e != nil {
				t.Fatal(e)
			}
		}
	}
}
func TestPreviewManyRangesAndInvalidMetadata(t *testing.T) {
	d := previewFixture()
	for i := 0; i < 125; i++ {
		d.Runs = append(d.Runs, Run{ID: fmt.Sprint(i), Start: "2026-01-01 00:00:00", End: "2026-01-03 00:00:00"})
	}
	d.Runs = append(d.Runs, Run{ID: "bad", Start: "not-a-date", End: "not-a-date"})
	l := buildRangeLayout(d, "run", "auto")
	if len(l.Bars) != 120 || l.Omitted != 5 || l.Invalid != 1 {
		t.Fatal(l.Omitted, l.Invalid)
	}
	svg := runTimelineSVG(d, "run")
	if !strings.Contains(svg, "另有5行未展开；1条无效范围未显示") {
		t.Fatal("silently dropped rows")
	}
}
func TestContinuedAnimalPreviewDoesNotSpanUnmeasuredYears(t *testing.T) {
	d := previewFixture([2]string{"2020-01-01 08:00:00", "2020-01-03 08:00:00"}, [2]string{"2026-01-01 08:00:00", "2026-01-03 08:00:00"})
	d.Subjects = []Subject{{ID: "same_mouse", Start: d.Runs[0].Start, End: d.Runs[1].End}}
	for _, r := range d.Runs {
		for _, s := range []string{r.Start, r.End} {
			d.Records = append(d.Records, Record{Subject: "same_mouse", Run: r.ID, Time: mustTime(s)})
		}
	}
	l := buildRangeLayout(d, "subject", "auto")
	if !l.Compressed || len(l.Bars) != 2 || len(l.Clusters) != 2 {
		t.Fatal("same animal manufactured continuous coverage", l)
	}
	checkRangeBounds(t, l)
}
func TestRangePreviewHTTPAndPreparationPreserveData(t *testing.T) {
	d := combineWindowFixture(t, true)
	a := &app{data: d, source: d}
	c := defaultRunTools()
	c.PreviewAxis = "auto"
	original, _ := json.Marshal(d)
	body, _ := json.Marshal(c)
	w := httptest.NewRecorder()
	a.handleRunTools(w, httptest.NewRequest("POST", "/api/run-preview", bytes.NewReader(body)), "api/run-preview")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var p RunPreview
	if e := json.Unmarshal(w.Body.Bytes(), &p); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(p.BeforeSVG, "无横坐标") || !strings.Contains(p.AfterSVG, "距最早记录（小时）") {
		t.Fatal("before/after not independently adapted")
	}
	after, _ := json.Marshal(d)
	if !bytes.Equal(original, after) {
		t.Fatal("HTTP preview mutated active/source data")
	}
	c.PreviewAxis = "durations"
	out, p, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	c.PreviewAxis = "continuous"
	out2, _, e := prepareRuns(d, c)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(out.Records, out2.Records) || !strings.Contains(p.AfterSVG, "无横坐标") {
		t.Fatal("display setting changes prepared values")
	}
	c.PreviewAxis = "invalid"
	if _, _, e := prepareRuns(d, c); e == nil {
		t.Fatal("invalid mode accepted")
	}
}
