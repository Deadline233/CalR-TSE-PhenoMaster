package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func scatterReport(n int) *QCReport {
	q := &QCReport{Request: defaultQCRequest(), Summary: map[string]int{"Plotted": n}}
	q.Request.Config.GroupNames = [2]string{"Ctrl", "Ex-D7A"}
	for i := 0; i < n; i++ {
		q.Subjects = append(q.Subjects, QCSubject{ID: fmt.Sprintf("R01:%03d", i+1), Group: i % 2, DeltaMass: ptr(float64(i%3) - 1), EnergyBalance: ptr(float64(i%5) - 2), CoveragePercent: 100, Plottable: true})
	}
	return q
}

func checkScatterLayout(t *testing.T, q *QCReport) qcScatterLayout {
	t.Helper()
	l := makeQCScatterLayout(q)
	count := 0
	for _, s := range q.Subjects {
		if !qcScatterEligible(s) {
			continue
		}
		count++
		pt := l.mapPoint(xy{*s.DeltaMass, *s.EnergyBalance})
		if pt.X <= l.Left+4.5 || pt.X >= l.Right-4.5 || pt.Y <= l.Top+4.5 || pt.Y >= l.Bottom-4.5 {
			t.Fatalf("sample %s clipped: point=%+v layout=%+v", s.ID, pt, l)
		}
	}
	if !q.Request.ShowLabels {
		if len(l.Labels) != 0 {
			t.Fatal("labels shown when disabled")
		}
		return l
	}
	if len(l.Labels) != count {
		t.Fatalf("labels %d != finite eligible observations %d", len(l.Labels), count)
	}
	for i, label := range l.Labels {
		if label.Top < l.Top || label.Top+label.Height > l.Bottom+1e-8 {
			t.Fatal("label vertically clipped", label)
		}
		if i > 0 && label.Top < l.Labels[i-1].Top+l.Labels[i-1].Height+3.99 {
			t.Fatal("labels overlap", l.Labels[i-1], label)
		}
		if strings.Join(label.Lines, "") != label.Text || !strings.Contains(label.Text, "["+qcGroupName(q, label.Group)+"]") {
			t.Fatal("ID or group truncated", label)
		}
		for _, text := range label.Lines {
			if l.LabelX+textWidthUnits(text)*l.LabelSize > l.Width-15.99 {
				t.Fatal("label horizontally clipped", label)
			}
		}
	}
	return l
}

func TestQCScatterAxesIncludeBothGroupsAndExtremes(t *testing.T) {
	q := scatterReport(16)
	q.Subjects[0].DeltaMass, q.Subjects[0].EnergyBalance = ptr(-20.), ptr(-1200.)
	q.Subjects[15].DeltaMass, q.Subjects[15].EnergyBalance = ptr(73.), ptr(4090.)
	q.Request.Config.YMin, q.Request.Config.YMax = ptr(-.01), ptr(.01)
	before, _ := json.Marshal(q)
	l := checkScatterLayout(t, q)
	if l.XMin >= -20 || l.XMax <= 73 || l.YMin >= -1200 || l.YMax <= 4090 {
		t.Fatal("range omits an extreme")
	}
	after, _ := json.Marshal(q)
	if !bytes.Equal(before, after) {
		t.Fatal("drawing changed data, assignments, coverage or QC eligibility")
	}
	svg := qcScatterSVG(q)
	if !strings.Contains(svg, "R01:001 [Ctrl]</text>") || !strings.Contains(svg, "R01:016 [Ex-D7A]</text>") {
		t.Fatal("scatter lacks complete ID/group annotations")
	}
}

func TestQCScatterCoincidentLongLabelsExpandWithoutCropping(t *testing.T) {
	q := scatterReport(40)
	q.Request.Config.Width, q.Request.Config.Height = 500, 280
	q.Request.Config.GroupNames = [2]string{"对照组-实验批次甲", "实验组-实验批次乙"}
	for i := range q.Subjects {
		q.Subjects[i].ID += "-完整样本编号-ABCDEFGHIJK"
		q.Subjects[i].DeltaMass, q.Subjects[i].EnergyBalance = ptr(0.), ptr(0.)
	}
	l := checkScatterLayout(t, q)
	if l.Height <= 400 || l.Right <= l.Left+100 {
		t.Fatal("dense labels did not expand canvas while retaining plot width")
	}
	svg := qcScatterSVG(q)
	if !strings.Contains(svg, fmt.Sprintf("viewBox=\"0 0 %g %g\"", l.Width, l.Height)) {
		t.Fatal("SVG frame does not match expanded canvas")
	}
	pdf, err := qcGraphPDF(q, QCGraph{Key: "energy_vs_mass"})
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || bytes.Contains(pdf, []byte("/Subtype /Image")) {
		t.Fatal("PDF not vector or unable to render expanded frame", err)
	}
	if !bytes.Contains(pdf, []byte(fmt.Sprintf("/MediaBox [0 0 %.2f %.2f]", l.Width*.75, l.Height*.75))) {
		t.Fatal("PDF does not use expanded canvas dimensions")
	}
}

func TestQCScatterEmptySingleAndInvalidPoints(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		q := scatterReport(n)
		l := checkScatterLayout(t, q)
		if !(finite(l.XMin) && finite(l.XMax) && l.XMin < l.XMax && l.YMin < l.YMax) {
			t.Fatal("degenerate axes", l)
		}
	}
	q := scatterReport(4)
	q.Subjects[0].Plottable = false
	q.Subjects[1].DeltaMass = nil
	q.Subjects[2].EnergyBalance = ptr(math.NaN())
	q.Subjects[3].Group = -1
	if len(checkScatterLayout(t, q).Labels) != 0 {
		t.Fatal("invalid or excluded observation plotted")
	}
	q = scatterReport(16)
	q.Request.ShowLabels = false
	checkScatterLayout(t, q)
	if strings.Contains(qcScatterSVG(q), "R01:001 [Ctrl]</text>") {
		t.Fatal("labels cannot be switched off")
	}
	if qcAxisLabel(2e-8, 1e-8) == "0" || len(qcAxisLabel(9e14, 1e14)) > 10 {
		t.Fatal("very small/large tick labels lose scale")
	}
}
