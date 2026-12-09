package main

import (
	"bytes"
	"embed"
	"encoding/csv"
	"fmt"
	"net/http"
	"path"
	"strings"
)

//go:embed assets/templates/*.csv
var exampleTemplates embed.FS

const timeExampleTemplate = "TimePlots_48h_Template.csv"

var exampleTemplateNames = map[string]string{
	"time":         timeExampleTemplate,
	"combine-1":    "CombineRuns_Run1.csv",
	"combine-2":    "CombineRuns_Run2.csv",
	"crop":         "CropRuns_48h_Template.csv",
	"continuous-1": "ContinuousRuns_Part1.csv",
	"continuous-2": "ContinuousRuns_Part2.csv",
}

func readExampleTemplate(name string) ([]byte, error) {
	return exampleTemplates.ReadFile(path.Join("assets/templates", name))
}

func timeTemplateDataset() (*Dataset, error) {
	data, err := readExampleTemplate(timeExampleTemplate)
	if err != nil {
		return nil, err
	}
	ds := &Dataset{}
	if err := addFile(ds, timeExampleTemplate, data, "YMD"); err != nil {
		return nil, err
	}
	return ds, nil
}

func handleExampleTemplate(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Kind  string
		Blank bool
	}
	if err := decodeBody(r, &request); err != nil {
		fail(w, err)
		return
	}
	name, ok := exampleTemplateNames[request.Kind]
	if !ok {
		fail(w, fmt.Errorf("请选择有效的示例模板"))
		return
	}
	data, err := readExampleTemplate(name)
	if err != nil {
		fail(w, err)
		return
	}
	if request.Blank {
		data, err = blankExampleTemplate(data)
		if err != nil {
			fail(w, err)
			return
		}
		name = strings.TrimSuffix(name, ".csv") + "_Blank.csv"
	}
	attachment(w, name, "text/csv; charset=utf-8")
	_, _ = w.Write(data)
}

// Keep the file format declarations, the two column headers and measurement units.
func blankExampleTemplate(data []byte) ([]byte, error) {
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	reader.FieldsPerRecord = -1
	var rows [][]string
	for {
		row, err := reader.Read()
		if err != nil {
			return nil, fmt.Errorf("无法读取空白模板表头：%w", err)
		}
		switch row[0] {
		case "Export_Date_Order", "Export_Intake_Modes", "Box":
			rows = append(rows, row)
		case "Date":
			units, err := reader.Read()
			if err != nil {
				return nil, fmt.Errorf("无法读取空白模板单位行：%w", err)
			}
			return csvBytes(append(rows, nil, row, units)), nil
		}
	}
}
