package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

func syntheticTestDataset() (*Dataset, error) {
	ds := &Dataset{}
	for run := 1; run <= 2; run++ {
		var b strings.Builder
		fmt.Fprintf(&b, "TSE TimePlot synthetic test fixture\n,TSE PhenoMaster compatible Format 1\nBox,Animal No.,Weight [g],Text1\n")
		for i := 1; i <= 6; i++ {
			fmt.Fprintf(&b, "%d,%d,%.2f,\n", i, i, 23.5+float64(i)*.7+float64(run)*.2)
		}
		b.WriteString("\nDate,Time,Animal No.,Box,VO2(3),VCO2(3),RER,H(3),XT+YT,Feed,Drink,Weight,TempC\n,,,,[ml/h],[ml/h],,[kcal/h],[Cnts],[g],[ml],[g],[°C]\n")
		start := time.Date(2026, 10, 1+(run-1)*4, 9, 0, 0, 0, time.UTC)
		for i := 1; i <= 6; i++ {
			for step := 0; step < 432; step++ {
				t := start.Add(time.Duration(step) * 10 * time.Minute)
				h := float64(t.Hour()) + float64(t.Minute())/60
				dark := h >= 19 || h < 7
				rr := .80 + .012*float64(i%3) + .015*math.Sin(float64(step)*.73+float64(i))
				vo := 80 + float64(i)*2 + 5*math.Sin(float64(step)*.11+float64(i))
				if dark {
					rr += .10
					vo += 18
				}
				if i > 3 {
					rr -= .045
					vo += 9
				}
				co := vo * rr
				ee := (3.941*vo + 1.106*co) / 1000
				fmt.Fprintf(&b, "%s,%s,%d,%d,%.6f,%.6f,%.6f,%.6f,%d,%.6f,%.6f,%.3f,22.0\n", t.Format("02/01/2006"), t.Format("15:04:05"), i, i, vo, co, rr, ee, 30+(step*i)%170, .012+float64(step%9)*.001, .02+float64(step%7)*.002, 23.5+float64(i)*.7+float64(run)*.2)
			}
		}
		if e := addFile(ds, fmt.Sprintf("synthetic_run_%d.csv", run), []byte(b.String()), "DMY"); e != nil {
			return nil, e
		}
	}
	for i := range ds.Subjects {
		animal, _ := strconv.Atoi(ds.Subjects[i].Animal)
		if animal > 3 {
			ds.Subjects[i].Group = 1
		}
	}
	ds.Warnings = append(ds.Warnings, "当前为合成演示数据，用于检查功能，不是生物学实验结果")
	return ds, nil
}
