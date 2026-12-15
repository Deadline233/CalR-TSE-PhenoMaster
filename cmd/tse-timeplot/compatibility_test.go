package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDateOrderWholeFile(t *testing.T) {
	cases := []struct{ name, requested, rows, want, errorText string }{
		{"US export", "AUTO", "10/16/2026\n10/23/2026", "MDY", ""},
		{"European export", "AUTO", "16/10/2026\n23/10/2026", "DMY", ""},
		{"ISO export", "AUTO", "2026-10-16\n2026-10-23", "YMD", ""},
		{"ambiguous export", "AUTO", "04/05/2026\n06/05/2026", "", "歧义"},
		{"explicit ambiguous", "DMY", "04/05/2026", "DMY", ""},
		{"wrong DMY", "DMY", "10/11/2026\n10/16/2026", "", "冲突"},
		{"wrong MDY", "MDY", "11/10/2026\n16/10/2026", "", "冲突"},
		{"mixed dates", "AUTO", "10/16/2026\n16/10/2026", "", "同时出现"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var rows [][]string
			for _, d := range strings.Split(tc.rows, "\n") {
				rows = append(rows, []string{d})
			}
			got, e := resolveDateOrder(rows, 0, -1, tc.requested)
			if tc.errorText != "" {
				if e == nil || !strings.Contains(e.Error(), tc.errorText) {
					t.Fatal(got, e)
				}
			} else if e != nil || got != tc.want {
				t.Fatal(got, e)
			}
		})
	}
}

func TestTSE8NumberedIntakeAndSuggestedMode(t *testing.T) {
	var csv strings.Builder
	csv.WriteString("TSE PhenoMaster V8.0.1\nBox,Animal No.,Weight [g]\n1,135,21\n\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),XT+YT,Drink1,Feed1\n,,,,[ml/h],[ml/h],,[kcal/h],[Cnt],[ml],[g]\n")
	for i := 0; i < 30; i++ {
		tm := time.Date(2026, 10, 16, 15, 34, 18, 0, time.UTC).Add(time.Duration(i) * 2 * time.Minute)
		fmt.Fprintf(&csv, "%s,%s,135,1,80,64,.8,.386,100,%.2f,%.2f\n", tm.Format("01/02/2006"), tm.Format("15:04:05"), float64(i)*.02, float64(i)*.01)
	}
	d := &Dataset{}
	if e := addFile(d, "TSE8.csv", []byte(csv.String()), "AUTO"); e != nil {
		t.Fatal(e)
	}
	if d.Runs[0].DateOrder != "MDY" || d.Runs[0].IntakeSuggestion != "cumulative" {
		t.Fatal(d.Runs[0])
	}
	near(t, d.Subjects[0].Mass, 21, 1e-12)
	near(t, d.Records[29].Values["feed"], .29, 1e-12)
	app := &app{}
	w := httptest.NewRecorder()
	app.view(w, d)
	var v struct{ Config Config }
	if e := json.Unmarshal(w.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	if v.Config.IntakeMode != "cumulative" {
		t.Fatal(v.Config.IntakeMode)
	}
	r, _, _ := alignData(d, v.Config)
	if _, ok := r[0].Values["feed"]; ok {
		t.Fatal("first cumulative reading acquired a false increment")
	}
	near(t, r[1].Values["feed"], .01, 1e-12)
	near(t, r[1].Values["drink"], .02, 1e-12)
	if _, _, _, _, e := parseFile("wrong.csv", []byte(csv.String()), "R01", "DMY"); e == nil {
		t.Fatal("conflicting explicit date order accepted")
	}
}

func TestZeroAndNegativeReadingsRemainVisible(t *testing.T) {
	s := "Date,Time,Animal No.,VO2(3),VCO2(3),RER,H(3),XT+YT\n10/16/2026,09:00,1,-,-,-,-,3\n10/16/2026,09:02,1,0,2,-1,0.1,2\n10/16/2026,09:04,1,-10,2,-.2,-.02,1\n"
	r, _, _, w, e := parseFile("QC.csv", []byte(s), "R01", "AUTO")
	if e != nil || len(r) != 3 {
		t.Fatal(len(r), e)
	}
	if _, ok := r[0].Values["rer"]; ok {
		t.Fatal("dash converted to a numeric RER")
	}
	near(t, r[1].Values["vo2"], 0, 1e-12)
	near(t, r[2].Values["rer"], -.2, 1e-12)
	if !strings.Contains(strings.Join(w, " "), "原值未自动删除") {
		t.Fatal(w)
	}
}
