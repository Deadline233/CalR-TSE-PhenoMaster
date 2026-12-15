package main

import (
	"fmt"
	"math"
	"strings"
)

// AtReference is the predicted response at the comparison's pooled mean
// mass. Slope is in response units per gram, irrespective of internal scaling.
type MassLine struct{ AtReference, Slope float64 }

func massLines(fit olsResult, scale float64) *[2]MassLine {
	a := MassLine{fit.Beta[0], fit.Beta[2] / scale}
	b := MassLine{a.AtReference + fit.Beta[1], a.Slope}
	if len(fit.Beta) == 4 {
		b.Slope += fit.Beta[3] / scale
	}
	return &[2]MassLine{a, b}
}

// CalR's Gaussian/identity GLM is a linear model. With two groups, each
// type-III term has one numerator df, so its partial F is the squared t.
// Centering mass defines the group contrast at an observed reference mass;
// scaling the centered covariate only improves conditioning, not inference.
func compareCalRBoxMeans(rows []SubjectMean, period string, massDependent bool) (StatResult, BoxDiagnostics) {
	r := StatResult{Period: period, Method: "ANOVA: value ~ group", Note: "Independent animal means; Gaussian identity-link model; type-III partial F tests (df1=1); no batch adjustment"}
	d := BoxDiagnostics{Scope: "fitted model residuals", Effect: "arithmetic mean B minus A", StatisticName: "partial F (group; numerator df=1)", Formula: "value ~ group", SelectionReason: "CalR model determined by endpoint physiology, not normality pretests"}
	if massDependent {
		r.Method = "ANCOVA / GLM (not estimable)"
		d.Scope = "ANCOVA / GLM residuals"
		d.Covariate = "total body mass (g), as entered in the animal table"
		d.Formula = "value ~ group * centered_mass"
		d.Effect = "mass-adjusted B minus A at the pooled animal mean mass"
	}
	var y, mass []float64
	var groups []int
	var by [2][]float64
	var missingMass []string
	for _, row := range rows {
		v := boxValue(row, period)
		if v == nil || !finite(*v) || row.Group < 0 || row.Group > 1 {
			continue
		}
		by[row.Group] = append(by[row.Group], *v)
		y, mass, groups = append(y, *v), append(mass, row.Mass), append(groups, row.Group)
		if massDependent && (!finite(row.Mass) || row.Mass <= 0) {
			missingMass = append(missingMass, row.ID)
		}
	}
	for g := range by {
		r.N[g] = len(by[g])
		r.Mean[g] = ptr(mean(by[g]))
	}
	noModel := func(note string) (StatResult, BoxDiagnostics) {
		d.FitIssue = note
		r.Note += "; not estimated: " + note + "; no fallback to an unadjusted t or rank test"
		d.SelectionReason += "; " + note
		return r, d
	}
	if len(missingMass) > 0 {
		return noModel(fmt.Sprintf("请在动物表补全 %d 只动物的有效总质量（g） %s", len(missingMass), strings.Join(missingMass, "、")))
	}
	if r.N[0] < 2 || r.N[1] < 2 {
		return noModel("两组各需至少 2 只具有有效指标均值的独立动物")
	}
	center, scale := 0., 1.
	if massDependent {
		center, scale = mean(mass), sd(mass)
		d.ReferenceMass = ptr(center)
		if scale <= 0 || !finite(scale) {
			return noModel("总质量无变异，无法估计交互作用和体重效应")
		}
	}
	design := func(interaction bool) [][]float64 {
		x := make([][]float64, len(y))
		for i := range x {
			g := float64(groups[i])
			x[i] = []float64{1, g}
			if massDependent {
				m := (mass[i] - center) / scale
				x[i] = append(x[i], m)
				if interaction {
					x[i] = append(x[i], g*m)
				}
			}
		}
		return x
	}
	// Response centering avoids large intercept cancellation in normal equations.
	responseCenter := mean(y)
	centeredY := make([]float64, len(y))
	responseSS := 0.
	for i, v := range y {
		centeredY[i] = v - responseCenter
		responseSS += centeredY[i] * centeredY[i]
	}
	fitModel := func(x [][]float64) (olsResult, error) {
		fit, e := ols(x, centeredY)
		if e != nil {
			return fit, e
		}
		sse := 0.
		for i, v := range centeredY {
			for j, b := range fit.Beta {
				v -= x[i][j] * b
			}
			sse += v * v
		}
		if !finite(sse) || responseSS == 0 || sse <= responseSS*1e-24 {
			return fit, fmt.Errorf("残差方差为零或数值上接近零，无法计算可靠的 F 检验")
		}
		fit.Beta[0] += responseCenter
		return fit, nil
	}
	interaction := false
	var fit olsResult
	var x [][]float64
	if massDependent {
		x = design(true)
		full, e := fitModel(x)
		if e != nil {
			return noModel("组别 × 总质量完整模型无法拟合。" + e.Error())
		}
		if full.SE[3] <= 0 || !finite(full.SE[3]) {
			return noModel("组别与总质量的交互作用无法估计")
		}
		t := full.Beta[3] / full.SE[3]
		d.InitialLines = massLines(full, scale)
		r.InteractionP = ptr(tP(t, float64(full.DF)))
		d.InteractionF, d.InteractionDF = ptr(t*t), ptr(float64(full.DF))
		interaction = *r.InteractionP < .05
		d.InteractionRetained = interaction
		r.Method, d.Formula = "ANCOVA: value ~ group + mass", "value ~ group + centered_mass"
		d.SelectionReason += "; full-model group x mass P>=0.05: interaction removed"
		if interaction {
			fit = full
			r.Method, d.Formula = "GLM: value ~ group * centered mass", "value ~ group * centered_mass"
			d.SelectionReason = "Full-model group x mass P<0.05: interaction retained (Gaussian identity GLM)"
		}
		r.Note += fmt.Sprintf("; group B-A and adjusted means evaluated at pooled mass %.6g g", center)
		if interaction {
			r.Note += "; group difference depends on mass, not a constant across all body masses"
		}
		mins, maxs := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
		for i, m := range mass {
			g := groups[i]
			mins[g], maxs[g] = math.Min(mins[g], m), math.Max(maxs[g], m)
		}
		if center < math.Max(mins[0], mins[1]) || center > math.Min(maxs[0], maxs[1]) {
			d.Extrapolated = true
			r.Note += "; reference mass is outside the common observed mass range: contrast involves extrapolation"
		}
	}
	if !interaction {
		x = design(false)
		var e error
		fit, e = fitModel(x)
		if e != nil {
			return noModel(e.Error())
		}
	}
	r.DF, d.DegreesFreedom = fit.DF, ptr(float64(fit.DF))
	d.AdjustedMeans = [2]*float64{ptr(fit.Beta[0]), ptr(fit.Beta[0] + fit.Beta[1])}
	diff, se := fit.Beta[1], fit.SE[1]
	r.Difference = ptr(diff)
	if se <= 0 || !finite(se) {
		return noModel("group standard error cannot be estimated")
	}
	t := diff / se
	d.Statistic, d.GroupF = ptr(t*t), ptr(t*t)
	r.P = ptr(tP(t, float64(fit.DF)))
	critical := tCritical(float64(fit.DF))
	r.Low, r.High = ptr(diff-critical*se), ptr(diff+critical*se)
	if massDependent && fit.SE[2] > 0 {
		d.FinalLines = massLines(fit, scale)
		mt := fit.Beta[2] / fit.SE[2]
		d.MassF, d.MassP = ptr(mt*mt), ptr(tP(mt, float64(fit.DF)))
	}
	var residuals [2][]float64
	var allResiduals []float64
	for i, value := range y {
		for j, b := range fit.Beta {
			value -= b * x[i][j]
		}
		residuals[groups[i]] = append(residuals[groups[i]], value)
		allResiduals = append(allResiduals, value)
	}
	d.Normality = [2]DistributionCheck{shapiroWilk(residuals[0]), shapiroWilk(residuals[1])}
	d.ResidualNormality = shapiroWilk(allResiduals)
	d.Variance = brownForsythe(residuals[0], residuals[1])
	r.Note += "; residual checks are descriptive diagnostics, not a rule for changing model; 95% CI is not multiplicity adjusted"
	if d.ResidualNormality.P != nil && *d.ResidualNormality.P < .05 || d.Variance.P != nil && *d.Variance.P < .05 {
		r.Note += "; residual diagnostic P<0.05: inspect model assumptions before interpretation"
	}
	return r, d
}
