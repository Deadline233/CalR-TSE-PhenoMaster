package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
)

type QCImportResult struct {
	Kind           string
	DefaultDensity *float64
	Diet           []QCDietValue
	Mass           []QCMassValue
	Metadata       QCImportMeta
}

func qcResolveID(d *Dataset, ref string) (string, error) {
	for _, s := range d.Subjects {
		if s.ID == ref {
			return s.ID, nil
		}
	}
	var ids []string
	for _, s := range d.Subjects {
		if s.Animal == ref {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) == 0 {
		for _, s := range d.Subjects {
			if s.Cage == ref {
				ids = append(ids, s.ID)
			}
		}
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	if len(ids) > 1 {
		return "", fmt.Errorf("动物标识%s在多个Run重复，请使用模板中的完整Run:动物ID", ref)
	}
	return "", fmt.Errorf("动物标识%s不在当前数据集中", ref)
}
func parseQCMetadata(d *Dataset, kind, name string, data []byte) (QCImportResult, error) {
	out := QCImportResult{Kind: kind}
	if d == nil {
		return out, fmt.Errorf("请先导入测量数据，再导入QC参数文件")
	}
	if kind != "diet" && kind != "mass" {
		return out, fmt.Errorf("请选择饲料热量或体重变化CSV")
	}
	if len(data) > 1<<20 {
		return out, fmt.Errorf("QC参数CSV不得超过1MB")
	}
	text, _, e := decodeCSV(data)
	if e != nil {
		return out, e
	}
	if kind == "diet" {
		x := number(strings.TrimSpace(text))
		if finite(x) && x > 0 {
			out.DefaultDensity = ptr(x)
			sum := sha256.Sum256(data)
			out.Metadata = QCImportMeta{kind, name, hex.EncodeToString(sum[:])}
			return out, nil
		}
	}
	var rows [][]string
	valCol, idCol := -1, -1
	best := -1
	for _, sep := range []rune{',', ';', '\t'} {
		reader := csv.NewReader(strings.NewReader(text))
		reader.Comma = sep
		reader.FieldsPerRecord = -1
		candidate, err := reader.ReadAll()
		if err != nil || len(candidate) == 0 {
			continue
		}
		col := -1
		if kind == "diet" {
			col = idx(candidate[0], "kcal_per_g", "kcal/g", "diet_kcal_per_g", "饲料热量", "热量")
		} else {
			col = idx(candidate[0], "delta_mass_g", "mass_change", "delta_mass", "体重变化")
		}
		if col >= 0 && len(candidate[0]) > best {
			best = len(candidate[0])
			rows = candidate
			valCol = col
			idCol = idx(candidate[0], "subject", "subject.id", "ID", "动物ID", "animal", "cage")
		}
	}
	if len(rows) == 0 {
		return out, fmt.Errorf("未找到必需列；饲料CSV需kcal_per_g，体重CSV需subject.id和delta_mass_g")
	}
	seen := map[string]bool{}
	for i, row := range rows[1:] {
		raw := value(row, valCol)
		if raw == "" {
			continue
		}
		v := number(raw)
		if !finite(v) || (kind == "diet" && v <= 0) {
			return out, fmt.Errorf("QC参数CSV第%d行不是有效数值；热量必须>0，体重变化可为负数或0", i+2)
		}
		if idCol < 0 {
			if kind != "diet" || len(rows) != 2 {
				return out, fmt.Errorf("分动物参数需要subject.id列；通用热量应为单行kcal_per_g")
			}
			out.DefaultDensity = ptr(v)
			continue
		}
		id, e := qcResolveID(d, value(row, idCol))
		if e != nil {
			return out, e
		}
		if seen[id] {
			return out, fmt.Errorf("QC参数CSV重复动物：%s", id)
		}
		seen[id] = true
		if kind == "diet" {
			out.Diet = append(out.Diet, QCDietValue{id, v})
		} else {
			out.Mass = append(out.Mass, QCMassValue{id, v})
		}
	}
	if out.DefaultDensity == nil && len(out.Diet) == 0 && len(out.Mass) == 0 {
		return out, fmt.Errorf("QC参数CSV没有填写任何数值")
	}
	sum := sha256.Sum256(data)
	out.Metadata = QCImportMeta{kind, name, hex.EncodeToString(sum[:])}
	return out, nil
}
func qcTemplate(d *Dataset, kind string) ([]byte, error) {
	if d == nil {
		return nil, fmt.Errorf("请先导入测量数据")
	}
	if kind != "diet" && kind != "mass" {
		return nil, fmt.Errorf("无效的QC模板类型")
	}
	header := "kcal_per_g"
	if kind == "mass" {
		header = "delta_mass_g"
	}
	rows := [][]string{{"subject.id", header}}
	for _, s := range d.Subjects {
		rows = append(rows, []string{s.ID, ""})
	}
	return csvBytes(rows), nil
}
func qcSummaryCSV(report *QCReport) []byte {
	rows := [][]string{{"subject", "run", "group", "kcal_per_g", "mass_source", "endpoint_mode", "endpoint_n_requested", "endpoint_n_used", "span_start_datetime", "span_end_datetime", "span_start_h", "span_end_h", "span_hours", "start_mass_g", "end_mass_g", "delta_mass_g", "mass_records", "mass_value_update_segments", "unique_mass_values", "start_mean_from", "start_mean_to", "end_mean_from", "end_mean_to", "last_mass_value_change_datetime", "last_mass_value_held_h", "matched_food_g", "observed_energy_intake_kcal", "observed_energy_expenditure_kcal", "observed_energy_balance_kcal", "all_valid_food_g", "matched_hours", "matched_coverage_percent", "intervals", "matched_intervals", "included_in_QC_scatter", "diagnostic_note", "other_notes"}}
	for _, s := range report.Subjects {
		rows = append(rows, []string{s.ID, s.Run, report.Request.Config.GroupNames[s.Group], fmt.Sprint(s.KcalPerG), s.MassSource, report.Request.EndpointMode, fmt.Sprint(report.Request.EndpointN), fmt.Sprint(s.EndpointNUsed), s.StartTime, s.EndTime, fmt.Sprint(s.StartHour), fmt.Sprint(s.EndHour), fmt.Sprint(s.SpanHours), qcNumber(s.MassStart), qcNumber(s.MassEnd), qcNumber(s.DeltaMass), fmt.Sprint(s.MassRecords), fmt.Sprint(s.MassUpdates), fmt.Sprint(s.UniqueMass), s.StartMeanFrom, s.StartMeanTo, s.EndMeanFrom, s.EndMeanTo, s.LastMassChangeTime, fmt.Sprint(s.LastMassHeldHours), qcNumber(s.MatchedFoodG), qcNumber(s.EnergyIntake), qcNumber(s.EnergyExpenditure), qcNumber(s.EnergyBalance), fmt.Sprint(s.ValidFoodG), fmt.Sprint(s.CoveredHours), fmt.Sprint(s.CoveragePercent), fmt.Sprint(s.Intervals), fmt.Sprint(s.ValidIntervals), fmt.Sprint(s.Plottable), s.Diagnosis, strings.Join(s.Notes, "；")})
	}
	rows[0] = append(rows[0], dataSourceColumns...)
	for i := 1; i < len(rows); i++ {
		rows[i] = append(rows[i], dataSourceFields(report.DataSource)...)
	}
	return csvBytes(rows)
}
func qcIntervalsCSV(report *QCReport) []byte {
	rows := [][]string{{"subject", "run", "interval_start", "interval_end", "start_h", "end_h", "duration_h", "food_g", "ee_start_kcal_per_h", "ee_end_kcal_per_h", "energy_intake_kcal", "energy_expenditure_kcal", "energy_balance_kcal", "included", "reason", "observed_cumulative_EI", "observed_cumulative_EE", "observed_cumulative_EB"}}
	for _, v := range report.Intervals {
		rows = append(rows, []string{v.ID, v.Run, v.StartTime, v.EndTime, fmt.Sprint(v.StartHour), fmt.Sprint(v.EndHour), fmt.Sprint(v.Hours), qcNumber(v.FoodG), qcNumber(v.EEStart), qcNumber(v.EEEnd), qcNumber(v.IntakeKcal), qcNumber(v.ExpenditureKcal), qcNumber(v.BalanceKcal), fmt.Sprint(v.Included), v.Reason, fmt.Sprint(v.CumulativeIntake), fmt.Sprint(v.CumulativeExpenditure), fmt.Sprint(v.CumulativeBalance)})
	}
	rows[0] = append(rows[0], dataSourceColumns...)
	for i := 1; i < len(rows); i++ {
		rows[i] = append(rows[i], dataSourceFields(report.DataSource)...)
	}
	return csvBytes(rows)
}
func qcNotes() string {
	return "TSE TimePlot " + Version + " - Quality Control\nDiet energy must be user-specified metabolizable kcal/g, with optional subject overrides. No default diet value is assumed.\nMass change = end mean - start mean. Default: 5 valid mass records at each end. Repeated stored weights are not proof of independent weighing events. Optional updates mode collapses consecutive equal values; the true weighing-event timestamps cannot be reconstructed from held values. Endpoint sets never overlap. Manual delta-mass inputs require a time window matching the actual weighings.\nQC interval bounds include an end observation to define integration boundaries. The mass comparison spans the first to last usable mass record in the selected window; manual mode spans first to last selected record. Each animal's actual span is reported.\nFeed counter differences are formed before time cropping/QC. In interval mode, each feed increment belongs to the interval ending at its timestamp. EE is integrated by trapezoids over actual adjacent timestamps: ((EE_previous+EE_current)/2)*dt_hours. Food increments, both EE endpoints and time gaps must be jointly usable. No integration across source runs, no bridging invalid or long intervals; default max gap=3 times source median sampling interval. No extrapolation over gaps.\nEnergy balance is observed EI minus observed EE over the SAME retained intervals. Coverage is retained hours divided by the full mass-comparison span. Partial observed totals are not full-experiment totals. The minimum coverage setting only determines QC-scatter display, never changes other analyses.\nDefault shared mode uses the exact Time plots whole-row exclusions for every metric, including mass. No new outlier thresholds are fitted in QC. The inclusive endpoint uses fixed Time plots thresholds; invalid rows remain internal integration barriers. Manual raw mode explicitly bypasses RER/3SD filters. Time-plot rolling/binning and the 8-animal selection do not determine QC totals.\nScatter x=delta body mass (g), y=observed matched-interval EI-EE (kcal). Both axes autoscale to ALL eligible animals in both groups, including zero and outward rounded margins. Label text includes subject ID and group name; leader labels wrap without truncation and the vector canvas grows vertically when needed. Time-plot Y limits and the 8-animal display selection never restrict this scatter. Animals without finite coordinates or sufficient coverage remain documented in the QC table. Fitted OLS and 4/9 kcal/g origin references are descriptive only, not universal wet-body-mass conversion factors, not tests of group differences and not automatic deletion criteria. Hydration, gut contents, absorption/excretion and noisy held weights can affect interpretation. QC flags do not remove animals from the dataset. Exclude an animal elsewhere only after confirming the cause in experiment/equipment records.\nReferences: supplied Quality Control Plots tutorial pp.2-7; supplied How to use CalR2 pp.12,16; current https://calrapp.org/assets/Calr-HD_FAQ.pdf pp.13-14,21; https://calrapp.org/updates.html; Rubio et al. 2023 DOI 10.1007/978-1-0716-3167-6_9; Mina et al. 2018 DOI 10.1016/j.cmet.2018.06.019; Banks et al. 2025 DOI 10.1038/s42255-025-01360-4. Time-integration and coverage rules are explicit implementation choices for this independent application.\n"
}
func qcBundle(d *Dataset, report *QCReport) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	put := func(name string, data []byte) error {
		w, e := z.Create(name)
		if e != nil {
			return e
		}
		_, e = w.Write(data)
		return e
	}
	for _, g := range report.Graphs {
		if e := put("plots/"+g.Key+".svg", []byte(g.SVG)); e != nil {
			return nil, e
		}
		pdf, e := qcGraphPDF(report, g)
		if e != nil {
			return nil, e
		}
		if e = put("plots/"+g.Key+".pdf", pdf); e != nil {
			return nil, e
		}
	}
	if e := put("qc_subject_summary.csv", qcSummaryCSV(report)); e != nil {
		return nil, e
	}
	if e := put("qc_intervals.csv", qcIntervalsCSV(report)); e != nil {
		return nil, e
	}
	settings := struct {
		Version, Reference string
		Request            QCRequest
		Subjects           []QCSubject
		Fit                QCFit
		Runs               []Run
		Warnings           []string
	}{Version, report.Reference, report.Request, report.Subjects, report.Fit, d.Runs, report.Warnings}
	data, _ := json.MarshalIndent(settings, "", "  ")
	fonts, _ := json.MarshalIndent(fontMetadata(report.Request.Config.FontFamily), "", "  ")
	if e := put("font_selection.json", fonts); e != nil {
		return nil, e
	}
	if e := put("settings.json", data); e != nil {
		return nil, e
	}
	if report.DataSource != nil {
		meta, _ := json.MarshalIndent(report.DataSource, "", "  ")
		if e := put("data_source.json", meta); e != nil {
			return nil, e
		}
	}
	if e := put("processing_notes.txt", []byte(qcNotes()+"\n"+dataSourceNote(report.DataSource))); e != nil {
		return nil, e
	}
	for name, data := range d.Inputs {
		if e := put("input/"+filepath.Base(name), data); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	return buf.Bytes(), nil
}
func (a *app) handleQualityControl(w http.ResponseWriter, r *http.Request, path string) {
	if path == "api/qc-import" {
		r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
		if e := r.ParseMultipartForm(1 << 20); e != nil {
			fail(w, fmt.Errorf("QC参数文件读取失败：%w", e))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		f, header, e := r.FormFile("file")
		if e != nil {
			fail(w, fmt.Errorf("请选择饲料或体重变化CSV"))
			return
		}
		defer f.Close()
		b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		if e != nil {
			fail(w, e)
			return
		}
		out, e := parseQCMetadata(a.dataset(), r.FormValue("kind"), header.Filename, b)
		if e != nil {
			fail(w, e)
			return
		}
		jsonReply(w, out)
		return
	}
	if path == "api/qc-template" {
		var req struct{ Kind string }
		if e := decodeBody(r, &req); e != nil {
			fail(w, e)
			return
		}
		b, e := qcTemplate(a.dataset(), req.Kind)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "QC_"+req.Kind+"_template.csv", "text/csv; charset=utf-8")
		_, _ = w.Write(b)
		return
	}
	req := defaultQCRequest()
	if e := decodeBody(r, &req); e != nil {
		fail(w, e)
		return
	}
	data, config, e := a.selectAnalysisData(req.Config, req.UseRawData, req.FilterSnapshotID)
	if e != nil {
		fail(w, e)
		return
	}
	req.Config = config
	if req.UseRawData {
		req.FilterSnapshotID = ""
	}
	report, e := makeQCReport(data, req)
	if e != nil {
		fail(w, e)
		return
	}
	switch path {
	case "api/qc":
		jsonReply(w, report)
	case "api/qc-csv":
		attachment(w, "qc_subject_summary.csv", "text/csv; charset=utf-8")
		_, _ = w.Write(qcSummaryCSV(report))
	case "api/qc-bundle":
		b, e := qcBundle(data, report)
		if e != nil {
			fail(w, e)
			return
		}
		attachment(w, "Quality_Control_analysis.zip", "application/zip")
		_, _ = w.Write(b)
	case "api/qc-svg", "api/qc-pdf":
		key := req.GraphKey
		if key == "" {
			key = "energy_vs_mass"
		}
		for _, g := range report.Graphs {
			if g.Key == key {
				if path == "api/qc-svg" {
					attachment(w, "QC_"+key+".svg", "image/svg+xml")
					_, _ = io.WriteString(w, g.SVG)
				} else {
					b, e := qcGraphPDF(report, g)
					if e != nil {
						fail(w, e)
						return
					}
					attachment(w, "QC_"+key+".pdf", "application/pdf")
					_, _ = w.Write(b)
				}
				return
			}
		}
		fail(w, fmt.Errorf("当前数据未生成所选QC图：%s", key))
	default:
		http.NotFound(w, r)
	}
}
func qcFloat(v float64) string { return strconv.FormatFloat(v, 'g', 12, 64) }
