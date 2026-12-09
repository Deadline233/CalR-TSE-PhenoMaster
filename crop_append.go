package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Build a private source copy. A bad file anywhere in a batch cannot partially
// append records, change assignments or invalidate an existing analysis.
func (a *app) cropImportBase(r *http.Request) (*Dataset, *Dataset, error) {
	mode := r.FormValue("importMode")
	if mode == "" {
		mode = "append"
	}
	if mode != "append" && mode != "replace" {
		return nil, nil, fmt.Errorf("导入方式请选择追加或替换")
	}
	base := a.sourceDataset()
	if mode == "replace" || base == nil {
		return &Dataset{}, base, nil
	}
	if hash := r.FormValue("sourceHash"); hash != "" && hash != sourceFingerprint(base) {
		return nil, nil, fmt.Errorf("已读取Run发生变化，请刷新后重新追加")
	}
	d := &Dataset{Records: append([]Record(nil), base.Records...), Subjects: append([]Subject(nil), base.Subjects...), Runs: append([]Run(nil), base.Runs...), Metrics: append([]Metric(nil), base.Metrics...), Warnings: append([]string(nil), base.Warnings...), Inputs: map[string][]byte{}}
	for key, b := range base.Inputs {
		d.Inputs[key] = b
	}
	var assignments []Assignment
	if text := r.FormValue("assignments"); text != "" {
		if len(text) > 4<<20 {
			return nil, nil, fmt.Errorf("分组设置过大")
		}
		if err := json.Unmarshal([]byte(text), &assignments); err != nil {
			return nil, nil, fmt.Errorf("追加时分组设置无效")
		}
	}
	byID := map[string]Assignment{}
	for _, s := range assignments {
		if s.Group < -1 || s.Group > 1 || !finite(s.Mass) || s.Mass < 0 {
			return nil, nil, fmt.Errorf("追加时分组或体重无效")
		}
		byID[s.ID] = s
	}
	for i, s := range d.Subjects {
		if v, ok := byID[s.ID]; ok {
			d.Subjects[i].Group, d.Subjects[i].Mass = v.Group, v.Mass
		}
	}
	return d, base, nil
}
