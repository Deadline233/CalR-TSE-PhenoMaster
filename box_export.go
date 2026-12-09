package main

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type BoxReading struct {
	Subject, Run, SourceTime, AlignedTime string
	Group                                 int
	X, Value                              float64
	Included, Light                       bool
}

func readingInBox(v BoxReading, w *BoxDayWindow, period string) bool {
	if w != nil && (v.X < w.Start || v.X >= w.End) {
		return false
	}
	return period == "Overall" || (period == "Light" && v.Light) || (period == "Dark" && !v.Light)
}
func selectedBoxGraphs(r *BoxReport, key string) ([]BoxGraph, error) {
	if key == "" {
		return r.Graphs, nil
	}
	for _, g := range r.Graphs {
		if g.Key == key {
			return []BoxGraph{g}, nil
		}
	}
	return nil, fmt.Errorf("所选箱线图已不在本次分析结果中，请重新生成")
}

func selectedBoxDataGraphs(r *BoxReport, key string) ([]BoxGraph, error) {
	if key == "" && r.dataGraphs != nil {
		return r.dataGraphs, nil
	}
	return selectedBoxGraphs(r, key)
}
func boxCorrectionNote(r BoxRequest) string {
	if r.PAdjust == "none" {
		return "按CalR两组模型报告组别P；本次无跨天、时段或指标的额外校正。导出的p_adjusted等于原始P并标记none，不应报告为BH或Tukey校正。当前只有两组，每个模型只有一次组间比较，无需多组Tukey事后检验。"
	}
	scope := "每个指标分别包含本次所有已选天和时段（整个时窗模式为所选时段）"
	if r.FamilyScope == "all_selected" {
		scope = "本次所有已选指标、天和时段合为一个检验家族"
	}
	return "用户另行启用的定制扩展，并非CalR默认流程：校正方法 " + r.PAdjust + "；" + scope + "。家族大小包含请求但无法计算P的比较，缺失P仍导出空值；其余按缺失P=1的保守规则校正。只校正组间P，不校正正态性/方差诊断P、体重交互P或95%CI。单图导出保留完整校正家族。BH控制FDR，BY适用于更一般的依赖结构，Holm控制家族错误率。"
}
func boxAnalysisNotes(r *BoxReport) string {
	return "TSE TimePlot " + Version + " Box plots\n" +
		"Each plotted point is one animal's arithmetic mean of retained metric readings within the requested window and photoperiod, not an individual instrument reading. Missing values are not zero. No rolling or plot interpolation enters means, diagnostics, tests or corrections.\n" +
		"Daily windows are anchored at Reference + DayOrigin + 24*(day-1), not midnight; [start,end). Split light intervals in one day are pooled within each animal. QC uses the complete selected analysis range before daily subsetting.\n" +
		"CalR-aligned model assignment. RER, body temperature, wheel running and physical activity use one-way ANOVA (value ~ group). VO2, VCO2, EE/Heat, food and water intake use total body mass in grams from the animal table. Each comparison starts with value ~ group * centered_mass. An unadjusted interaction P < 0.05 retains the interaction in the Gaussian identity-link GLM. P >= 0.05 selects ANCOVA with a common slope. This threshold uses the unrounded P value. All effect tests use partial F with numerator df=1.\n" +
		"总质量回归图使用各组实测体重范围。斜率检验来自初始分组斜率模型。选择 ANCOVA 时，图中并列显示初始拟合与最终共同斜率拟合。保留交互时，同一组分组回归线用于斜率检验与最终模型。横轴为总质量（g），纵轴为动物在该指标和时段内的观测均值。回归图的三个 P 均为原始模型 P 值。\n" +
		"Reconstruct either regression from its exported values: predicted response = fit_at_reference + slope_per_g * (body_mass_g - reference_mass_g). The initial and final fits use the same animals. Feed and drink are arithmetic means of per-interval amounts in the units shown; the intake mode is recorded in settings.json.\n" +
		"Mass is centered at the pooled arithmetic mean of included animals for EACH metric/window/period. The group effect, adjusted means and B-A confidence interval are evaluated at this reference mass. Under interaction, the mass effect is the slope effect in reference group A; the group effect is conditional on the reference mass, not a constant effect over all masses. Interaction P/F/df are retained from the initial full model even when the interaction is removed. Group and mass P/F use the final selected model.\n" +
		"Boxplots, animal_mean, mean_A/B and group_mean display raw observed unsmoothed animal means. model_adjusted_mean_A/B and B_minus_A are model contrasts; these must not be confused with the raw arithmetic mean difference for mass-dependent endpoints. The numerator df is 1; degrees_freedom is the final model residual df. No division by body mass is performed.\n" +
		"Shapiro-Wilk (pooled and by group) and Brown-Forsythe diagnostics use fitted model residuals. They are descriptive checks, do not prove assumptions, do not use individual instrument readings, and do not switch the model to Student/Welch/Mann-Whitney. Missing/invalid mass, insufficient animals, rank-deficient full model or zero residual variance leaves P blank; there is no unadjusted fallback. No built-in model adjusts for batch or fits a longitudinal group-by-day model.\n" +
		"Only two groups A/B are supported. Each model has one group comparison, so no multi-group Tukey post hoc test is needed. CalR's documented Tukey comparisons apply to models with more than two groups; they are not BH. Cross-day/period/metric BH/BY/Holm are optional custom extensions, off by default. Switching summary/daily modes does not activate BH.\n" +
		boxCorrectionNote(r.Request) + "\n" +
		"BH: sort the valid raw P values ascending. With m planned comparisons, q_(i)=min(1,min_{j>=i}(m*p_(j)/j)); restore original order. Planned but unestimable comparisons remain blank and count toward m (as unobserved P=1). BY multiplies by H_m=sum(1/k) before the same reverse cumulative minimum. Holm uses the forward cumulative maximum of (m-i+1)*p_(i). none copies raw P.\n" +
		"BH controls the expected proportion of false discoveries among rejected hypotheses under its dependence conditions; it does not give the probability that this individual finding is false or correct repeated-measures dependence. BY and Holm are more conservative alternatives. Define the family before looking at results; selecting a smaller family after viewing P values is not a valid correction strategy.\n" +
		"Standalone animal CSV repeats comparison-level means/P/diagnostics for convenient use. Repeated P values within rows are one comparison, not separate tests. Raw-reading CSV stores each metric/animal/time once per selected graph, with matching_periods and included_after_QC; a reading in Overall and Light/Dark is still a single reading. Values have undergone the chosen input/unit/intake conversion; original input bytes remain in the full analysis bundle.\n" +
		"CSV files are UTF-8 with BOM and may be opened in Excel. Empty cells mean missing/not estimable, not P=0 or measurement=0. The correction_rank and scaled_p_before_monotonic columns audit the adjustment. Data from a single graph retain the full-family correction metadata, even though other comparisons are not in that export.\n" +
		"References:\nMina et al. (2018), CalR: https://doi.org/10.1016/j.cmet.2018.06.019\nBanks et al. (2025), indirect calorimetry consensus: https://doi.org/10.1038/s42255-025-01360-4\nCalR official FAQ: https://calrapp.org/assets/Calr-HD_FAQ.pdf\nCalR Vignettes: https://calrapp.org/assets/calr_vignettes.pdf\nR p.adjust documentation (optional multiplicity methods): https://stat.ethz.ch/R-manual/R-devel/library/stats/html/p.adjust.html\n"
}

var boxComparisonColumns = []string{"method", "diagnostic_scope", "n_A", "n_B", "mean_A", "mean_B", "B_minus_A", "CI95_low_unadjusted", "CI95_high_unadjusted", "effect_description", "test_statistic", "degrees_freedom", "Shapiro_W_A", "Shapiro_P_A", "Shapiro_W_B", "Shapiro_P_B", "Brown_Forsythe_F", "Brown_Forsythe_P", "p_raw", "p_adjustment", "correction_family", "planned_comparisons", "valid_comparisons", "correction_rank", "scaled_p_before_monotonic", "p_adjusted", "interaction_p_unadjusted", "selection_reason", "diagnostic_notes", "note", "model_formula", "mass_covariate", "reference_mass_g", "model_adjusted_mean_A", "model_adjusted_mean_B", "statistic_name", "group_F", "group_numerator_df", "mass_F", "mass_p_unadjusted", "mass_effect_interpretation", "interaction_F_initial", "interaction_residual_df_initial", "interaction_retained", "residual_Shapiro_W_all", "residual_Shapiro_P_all", "initial_slope_A_per_g", "initial_slope_B_per_g", "initial_fit_A_at_reference", "initial_fit_B_at_reference", "final_slope_A_per_g", "final_slope_B_per_g", "reference_outside_mass_overlap", "fit_issue"}

func boxComparisonFields(p BoxPhase) []string {
	s, d, c := p.Stats, p.Diagnostics, p.Correction
	massEffect := ""
	if d.MassP != nil {
		massEffect = "common slope in ANCOVA"
		if d.InteractionRetained {
			massEffect = "slope in reference group A (interaction retained)"
		}
	}
	numeratorDF := ""
	if d.GroupF != nil {
		numeratorDF = "1"
	}
	retained := ""
	if s.InteractionP != nil {
		retained = fmt.Sprint(d.InteractionRetained)
	}
	scaled := ""
	if s.P != nil && c.Rank > 0 {
		value := *s.P
		switch c.Method {
		case "BH", "BY":
			value *= float64(c.Planned) / float64(c.Rank)
			if c.Method == "BY" {
				h := 0.
				for i := 1; i <= c.Planned; i++ {
					h += 1 / float64(i)
				}
				value *= h
			}
		case "holm":
			value *= float64(c.Planned - c.Rank + 1)
		}
		scaled = fmt.Sprint(value)
	}
	fields := []string{s.Method, d.Scope, fmt.Sprint(s.N[0]), fmt.Sprint(s.N[1]), fmtPtr(s.Mean[0]), fmtPtr(s.Mean[1]), fmtPtr(s.Difference), fmtPtr(s.Low), fmtPtr(s.High), d.Effect, fmtPtr(d.Statistic), fmtPtr(d.DegreesFreedom), fmtPtr(d.Normality[0].Statistic), fmtPtr(d.Normality[0].P), fmtPtr(d.Normality[1].Statistic), fmtPtr(d.Normality[1].P), fmtPtr(d.Variance.Statistic), fmtPtr(d.Variance.P), fmtPtr(s.P), c.Method, c.Family, fmt.Sprint(c.Planned), fmt.Sprint(c.Valid), fmt.Sprint(c.Rank), scaled, fmtPtr(p.AdjustedP), fmtPtr(s.InteractionP), d.SelectionReason, strings.Join([]string{d.Normality[0].Note, d.Normality[1].Note, d.Variance.Note, d.ResidualNormality.Note}, "; "), s.Note, d.Formula, d.Covariate, fmtPtr(d.ReferenceMass), fmtPtr(d.AdjustedMeans[0]), fmtPtr(d.AdjustedMeans[1]), d.StatisticName, fmtPtr(d.GroupF), numeratorDF, fmtPtr(d.MassF), fmtPtr(d.MassP), massEffect, fmtPtr(d.InteractionF), fmtPtr(d.InteractionDF), retained, fmtPtr(d.ResidualNormality.Statistic), fmtPtr(d.ResidualNormality.P)}
	initial := []string{"", "", "", ""}
	if l := d.InitialLines; l != nil {
		initial = []string{fmt.Sprint(l[0].Slope), fmt.Sprint(l[1].Slope), fmt.Sprint(l[0].AtReference), fmt.Sprint(l[1].AtReference)}
	}
	fields = append(fields, initial...)
	final := []string{"", "", ""}
	if l := d.FinalLines; l != nil {
		final = []string{fmt.Sprint(l[0].Slope), fmt.Sprint(l[1].Slope), fmt.Sprint(d.Extrapolated)}
	}
	return append(append(fields, final...), d.FitIssue)
}

var boxExportPrefixColumns = []string{"metric", "day", "day_start_h", "day_end_h", "day_start_datetime", "day_end_datetime", "day_duration_h", "complete_24h", "has_records", "graph_key", "unit", "window_start_h", "window_end_h", "window_start_datetime", "window_end_datetime", "data_source", "filter_snapshot_id", "source_verified", "source_rows_removed", "source_cells_masked"}

func boxExportPrefix(r *BoxReport, g BoxGraph) []string {
	start, end := r.Request.Config.Start, r.Request.Config.End
	if g.Window != nil {
		start, end = g.Window.Start, g.Window.End
	}
	ref, _ := time.Parse("2006-01-02 15:04:05", r.Reference)
	out := append([]string{g.Metric}, boxWindowFields(g.Window)...)
	return append(append(out, g.Key, g.Unit, fmt.Sprint(start), fmt.Sprint(end), stamp(ref.Add(time.Duration(start*float64(time.Hour)))), stamp(ref.Add(time.Duration(end*float64(time.Hour))))), dataSourceFields(r.DataSource)...)
}
func joinedFields(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}
func boxDataCSV(r *BoxReport, key, kind string) ([]byte, error) {
	graphs, e := selectedBoxDataGraphs(r, key)
	if e != nil {
		return nil, e
	}
	var header []string
	switch kind {
	case "animals":
		header = joinedFields(boxExportPrefixColumns, []string{"period", "subject", "run", "group", "mass_g", "valid_readings", "animal_mean", "group_n", "group_mean", "group_SD", "group_SEM"}, boxComparisonColumns)
	case "statistics":
		header = joinedFields(boxExportPrefixColumns, []string{"period"}, boxComparisonColumns)
	case "summaries":
		header = joinedFields(boxExportPrefixColumns, []string{"period", "group", "n", "Q1", "median", "Q3", "whisker_low", "whisker_high", "mean", "SD", "SEM"})
	default:
		return nil, fmt.Errorf("无效的箱线数据表类型")
	}
	rows := [][]string{header}
	for _, g := range graphs {
		prefix := boxExportPrefix(r, g)
		for _, p := range g.Phases {
			switch kind {
			case "animals":
				for _, s := range p.Subjects {
					gs := p.Groups[s.Group]
					rows = append(rows, joinedFields(prefix, []string{p.Period, s.ID, s.Run, r.Request.Config.GroupNames[s.Group], fmt.Sprint(s.Mass), fmt.Sprint(s.N), fmt.Sprint(s.Value), fmt.Sprint(gs.N), fmtPtr(gs.Mean), fmtPtr(gs.SD), fmtPtr(gs.SEM)}, boxComparisonFields(p)))
				}
			case "statistics":
				rows = append(rows, joinedFields(prefix, []string{p.Period}, boxComparisonFields(p)))
			case "summaries":
				for _, s := range p.Groups {
					rows = append(rows, joinedFields(prefix, []string{p.Period, r.Request.Config.GroupNames[s.Group], fmt.Sprint(s.N), fmtPtr(s.Q1), fmtPtr(s.Median), fmtPtr(s.Q3), fmtPtr(s.Low), fmtPtr(s.High), fmtPtr(s.Mean), fmtPtr(s.SD), fmtPtr(s.SEM)}))
				}
			}
		}
	}
	return csvBytes(rows), nil
}
func boxReadingsCSV(r *BoxReport, key string) ([]byte, error) {
	graphs, e := selectedBoxDataGraphs(r, key)
	if e != nil {
		return nil, e
	}
	byKey := map[string]BoxGraph{}
	metrics := map[string]bool{}
	for _, g := range graphs {
		byKey[strings.TrimSuffix(g.Key, "_"+strings.ToLower(g.DisplayPeriod))] = g
		metrics[g.Metric] = true
	}
	var names []string
	for name := range metrics {
		names = append(names, name)
	}
	sort.Strings(names)
	var out bytes.Buffer
	out.Write([]byte{0xef, 0xbb, 0xbf})
	w := csv.NewWriter(&out)
	w.UseCRLF = true
	if e = w.Write(joinedFields(boxExportPrefixColumns, []string{"subject", "run", "group", "source_datetime", "aligned_datetime", "elapsed_h", "source_photoperiod", "matching_periods", "metric_value_after_input_conversion", "included_after_QC"})); e != nil {
		return nil, e
	}
	for _, metric := range names {
		for _, v := range r.Readings[metric] {
			graphKey := metric
			if r.Request.Daily {
				day := int((v.X-r.Request.DayOrigin)/24) + 1
				graphKey = fmt.Sprintf("%s_day%02d", metric, day)
			}
			g, ok := byKey[graphKey]
			if !ok {
				continue
			}
			var periods []string
			for _, p := range g.Phases {
				if readingInBox(v, g.Window, p.Period) {
					periods = append(periods, p.Period)
				}
			}
			if len(periods) == 0 {
				continue
			}
			phase := "Dark"
			if v.Light {
				phase = "Light"
			}
			row := joinedFields(boxExportPrefix(r, g), []string{v.Subject, v.Run, r.Request.Config.GroupNames[v.Group], v.SourceTime, v.AlignedTime, fmt.Sprint(v.X), phase, strings.Join(periods, ";"), fmt.Sprint(v.Value), fmt.Sprint(v.Included)})
			if e = w.Write(row); e != nil {
				return nil, e
			}
		}
	}
	w.Flush()
	if e = w.Error(); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
func boxDataFiles(r *BoxReport, key string) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, v := range []struct{ name, kind string }{{"box_subject_means.csv", "animals"}, {"box_statistics.csv", "statistics"}, {"box_summaries.csv", "summaries"}} {
		data, e := boxDataCSV(r, key, v.kind)
		if e != nil {
			return nil, e
		}
		files[v.name] = data
	}
	raw, e := boxReadingsCSV(r, key)
	if e != nil {
		return nil, e
	}
	files["box_readings.csv"] = raw
	files["analysis_notes.txt"] = []byte(boxAnalysisNotes(r) + "\n" + dataSourceNote(r.DataSource))
	files["font_selection.json"], _ = json.MarshalIndent(fontMetadata(r.Request.Config.FontFamily), "", "  ")
	if r.DataSource != nil {
		files["data_source.json"], _ = json.MarshalIndent(r.DataSource, "", "  ")
	}
	settings, e := json.MarshalIndent(struct {
		Version   string
		Request   BoxRequest
		Reference string
		Warnings  []string
	}{Version, r.Request, r.Reference, r.Warnings}, "", "  ")
	if e != nil {
		return nil, e
	}
	files["settings.json"] = settings
	return files, nil
}
func boxDataBundle(r *BoxReport, key string) ([]byte, error) {
	files, e := boxDataFiles(r, key)
	if e != nil {
		return nil, e
	}
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, e := z.Create(n)
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(files[n]); e != nil {
			return nil, e
		}
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
