package main

import (
	"fmt"
	"math"
	"sort"
)

// Diagnostics use independent animal means or fitted residuals, never
// repeated instrument readings. Box reports expose only the CalR model path.
type DistributionCheck struct {
	N            int
	Statistic, P *float64
	Note         string
}
type BoxDiagnostics struct {
	InitialLines, FinalLines                                         *[2]MassLine `json:",omitempty"`
	FitIssue                                                         string       `json:",omitempty"`
	Extrapolated                                                     bool         `json:",omitempty"`
	Formula, Covariate, StatisticName                                string
	ReferenceMass, GroupF, MassF, MassP, InteractionF, InteractionDF *float64
	AdjustedMeans                                                    [2]*float64
	InteractionRetained                                              bool
	ResidualNormality                                                DistributionCheck
	Normality                                                        [2]DistributionCheck
	Variance                                                         DistributionCheck
	Scope, SelectionReason, Effect                                   string
	Statistic, DegreesFreedom                                        *float64
}
type BoxCorrection struct {
	Method, Family       string
	Planned, Valid, Rank int
}

func polynomial(c []float64, x float64) float64 {
	y := 0.
	for i := len(c) - 1; i >= 0; i-- {
		y = y*x + c[i]
	}
	return y
}

// Royston's complete-sample Shapiro-Wilk approximation, n=3..5000.
// Independently implemented from the published coefficient formulae; checked
// against scipy.stats.shapiro. n=3 uses the exact null probability.
func shapiroWilk(values []float64) DistributionCheck {
	n := len(values)
	r := DistributionCheck{N: n}
	if n < 3 || n > 5000 {
		r.Note = "Shapiro-Wilk requires 3–5000 animal values"
		return r
	}
	x := append([]float64(nil), values...)
	sort.Float64s(x)
	span := x[n-1] - x[0]
	if span <= 0 || !finite(span) {
		r.Note = "constant or non-finite sample; normality not assessable"
		return r
	}
	first := x[0]
	for i := range x {
		x[i] = (x[i] - first) / span
	}
	a := make([]float64, n/2)
	if n == 3 {
		a[0] = math.Sqrt(.5)
	} else {
		sum := 0.
		for i := range a {
			a[i] = math.Sqrt2 * math.Erfinv(2*(float64(i+1)-.375)/(float64(n)+.25)-1)
			sum += 2 * a[i] * a[i]
		}
		norm := math.Sqrt(sum)
		rsn := 1 / math.Sqrt(float64(n))
		outer := polynomial([]float64{0, .221157, -.147981, -2.071190, 4.434685, -2.706056}, rsn) - a[0]/norm
		old0 := a[0]
		start := 1
		factor := 0.
		if n > 5 {
			next := polynomial([]float64{0, .042981, -.293762, -1.752461, 5.682633, -3.582633}, rsn) - a[1]/norm
			factor = math.Sqrt((sum - 2*old0*old0 - 2*a[1]*a[1]) / (1 - 2*outer*outer - 2*next*next))
			a[1] = next
			start = 2
		} else {
			factor = math.Sqrt((sum - 2*old0*old0) / (1 - 2*outer*outer))
		}
		a[0] = outer
		for i := start; i < len(a); i++ {
			a[i] = -a[i] / factor
		}
	}
	avg := mean(x)
	ss, num := 0., 0.
	for _, v := range x {
		ss += (v - avg) * (v - avg)
	}
	for i, v := range a {
		num += v * (x[n-1-i] - x[i])
	}
	w := math.Max(0, math.Min(1, num*num/ss))
	p := 1.
	if n == 3 {
		p = 6 / math.Pi * (math.Asin(math.Sqrt(w)) - math.Pi/3)
	} else if w < 1 {
		y := math.Log1p(-w)
		m, s := 0., 0.
		if n <= 11 {
			gamma := -2.273 + .459*float64(n)
			if y >= gamma {
				r.Statistic = ptr(w)
				r.P = ptr(1e-19)
				r.Note = "Royston small-sample approximation"
				return r
			}
			y = -math.Log(gamma - y)
			m = polynomial([]float64{.5440, -.39978, .025054, -.0006714}, float64(n))
			s = math.Exp(polynomial([]float64{1.3822, -.77857, .062767, -.0020322}, float64(n)))
		} else {
			ln := math.Log(float64(n))
			m = polynomial([]float64{-1.5861, -.31082, -.083751, .0038915}, ln)
			s = math.Exp(polynomial([]float64{-.4803, -.082676, .0030302}, ln))
		}
		p = .5 * math.Erfc((y-m)/(s*math.Sqrt2))
	}
	r.Statistic = ptr(w)
	r.P = ptr(math.Max(0, math.Min(1, p)))
	r.Note = "P>0.05 does not prove normality; small samples have low power"
	return r
}

func brownForsythe(a, b []float64) DistributionCheck {
	r := DistributionCheck{N: len(a) + len(b), Note: "Levene test centered on group medians (Brown-Forsythe); df=1,nA+nB-2"}
	if len(a) < 2 || len(b) < 2 {
		r.Note = "each group needs at least two animals"
		return r
	}
	groups := [2][]float64{a, b}
	var z [2][]float64
	for g, x := range groups {
		med := quantile(x, .5)
		for _, v := range x {
			z[g] = append(z[g], math.Abs(v-med))
		}
	}
	ma, mb := mean(z[0]), mean(z[1])
	grand := (ma*float64(len(a)) + mb*float64(len(b))) / float64(r.N)
	between := float64(len(a))*(ma-grand)*(ma-grand) + float64(len(b))*(mb-grand)*(mb-grand)
	within := 0.
	for g, x := range z {
		m := []float64{ma, mb}[g]
		for _, v := range x {
			within += (v - m) * (v - m)
		}
	}
	if within == 0 {
		if between == 0 {
			r.Statistic = ptr(0)
			r.P = ptr(1)
		} else {
			r.P = ptr(0)
			r.Note += "; zero within-group deviation variance, limiting P=0"
		}
		return r
	}
	f := between / (within / float64(r.N-2))
	r.Statistic = ptr(f)
	r.P = ptr(ibeta(float64(r.N-2)/2, .5, float64(r.N-2)/(float64(r.N-2)+f)))
	return r
}

func mannWhitney(a, b []float64) (u, p float64, method string) {
	type item struct {
		value float64
		group int
	}
	x := make([]item, 0, len(a)+len(b))
	for _, v := range a {
		x = append(x, item{v, 0})
	}
	for _, v := range b {
		x = append(x, item{v, 1})
	}
	sort.Slice(x, func(i, j int) bool { return x[i].value < x[j].value })
	n, na, nb := len(x), len(a), len(b)
	ranks := make([]int, n)
	rankA, ties := 0., 0.
	for i := 0; i < n; {
		j := i + 1
		for j < n && x[j].value == x[i].value {
			j++
		}
		rank2 := i + 1 + j
		for k := i; k < j; k++ {
			ranks[k] = rank2
			if x[k].group == 0 {
				rankA += float64(rank2) / 2
			}
		}
		t := float64(j - i)
		ties += t*t*t - t
		i = j
	}
	u = rankA - float64(na*(na+1))/2
	if n <= 30 {
		// Conditional randomization distribution, including tied observations.
		// Doubling the smaller inclusive tail matches the usual two-sided U test.
		maxSum := n * (n + 1)
		dp := make([][]float64, na+1)
		for k := range dp {
			dp[k] = make([]float64, maxSum+1)
		}
		dp[0][0] = 1
		for i, r := range ranks {
			for k := min(na, i+1); k >= 1; k-- {
				for sum := maxSum; sum >= r; sum-- {
					dp[k][sum] += dp[k-1][sum-r]
				}
			}
		}
		observed := int(math.Round(2 * rankA))
		lo, hi, total := 0., 0., 0.
		for sum, count := range dp[na] {
			total += count
			if sum <= observed {
				lo += count
			}
			if sum >= observed {
				hi += count
			}
		}
		return u, math.Min(1, 2*math.Min(lo, hi)/total), "Mann-Whitney U (exact conditional permutation)"
	}
	mu := float64(na*nb) / 2
	variance := float64(na*nb) / 12 * (float64(n+1) - ties/float64(n*(n-1)))
	if variance <= 0 {
		return u, 1, "Mann-Whitney U (all ranks tied)"
	}
	z := math.Max(0, math.Abs(u-mu)-.5) / math.Sqrt(variance)
	return u, math.Erfc(z / math.Sqrt2), "Mann-Whitney U (tie-corrected normal approximation)"
}

func boxValue(s SubjectMean, period string) *float64 {
	if period == "Light" {
		return s.Light
	}
	if period == "Dark" {
		return s.Dark
	}
	return s.Overall
}
func compareBoxMeans(rows []SubjectMean, period string, massDep bool, method string) (StatResult, BoxDiagnostics) {
	if method == "calr" {
		return compareCalRBoxMeans(rows, period, massDep)
	}
	// Legacy mathematical helpers remain regression-tested, but normalizeBoxStatistics
	// rejects them for all user-facing Box plots and export requests.
	var by [2][]float64
	for _, s := range rows {
		v := boxValue(s, period)
		if v != nil && finite(*v) {
			by[s.Group] = append(by[s.Group], *v)
		}
	}
	d := BoxDiagnostics{Scope: "independent animal means", Normality: [2]DistributionCheck{shapiroWilk(by[0]), shapiroWilk(by[1])}, Variance: brownForsythe(by[0], by[1]), Effect: "arithmetic mean B minus A"}
	r := StatResult{Period: period, Method: method, Note: "Independent animals; unsmoothed means; two-sided; no body-mass or batch adjustment"}
	for g := 0; g < 2; g++ {
		r.N[g] = len(by[g])
		r.Mean[g] = ptr(mean(by[g]))
	}
	if len(by[0]) < 2 || len(by[1]) < 2 {
		r.Note = "Each group needs at least 2 independent animal means; P not estimated"
		d.SelectionReason = r.Note
		return r, d
	}
	r.Difference = ptr(mean(by[1]) - mean(by[0]))
	if method == "auto" {
		if d.Normality[0].P != nil && d.Normality[1].P != nil && *d.Normality[0].P > .05 && *d.Normality[1].P > .05 {
			if d.Variance.P != nil && *d.Variance.P > .05 {
				method = "student"
				d.SelectionReason = "Neither Shapiro-Wilk rejects at 0.05; Brown-Forsythe P>0.05"
			} else {
				method = "welch"
				d.SelectionReason = "Neither Shapiro-Wilk rejects; unequal or unassessable variances: Welch t"
			}
		} else {
			method = "mannwhitney"
			d.SelectionReason = "Normality rejected or unassessable (including n<3 / constant sample): rank test"
		}
	} else {
		d.SelectionReason = "User-prespecified " + method + "; diagnostics are reported without changing the chosen test"
	}
	if method == "mannwhitney" {
		u, p, name := mannWhitney(by[0], by[1])
		r.Method = name
		r.P = ptr(p)
		d.Statistic = ptr(u)
		d.Effect = "descriptive arithmetic mean B minus A; U tests distributions, not this mean difference"
		r.Note += "; U refers to group A; exact for total n<=30, ties retained, 2*min inclusive tails; otherwise tie and continuity corrected; P does not test the reported arithmetic mean difference; no mean-difference CI"
		return r, d
	}
	na, nb := float64(len(by[0])), float64(len(by[1]))
	va, vb := math.Pow(sd(by[0]), 2), math.Pow(sd(by[1]), 2)
	variance, df := 0., 0.
	if method == "student" {
		r.Method = "Student independent-samples t (equal variance)"
		df = na + nb - 2
		variance = ((na-1)*va + (nb-1)*vb) / df * (1/na + 1/nb)
	} else {
		r.Method = "Welch independent-samples t"
		variance = va/na + vb/nb
		den := va*va/(na*na*(na-1)) + vb*vb/(nb*nb*(nb-1))
		if den > 0 {
			df = variance * variance / den
		}
	}
	if variance <= 0 || df <= 0 || !finite(variance) || !finite(df) {
		r.Note += "; zero or invalid standard error: no P or CI"
		return r, d
	}
	se := math.Sqrt(variance)
	stat := *r.Difference / se
	r.P = ptr(tP(stat, df))
	crit := tCritical(df)
	r.Low = ptr(*r.Difference - crit*se)
	r.High = ptr(*r.Difference + crit*se)
	d.Statistic = ptr(stat)
	d.DegreesFreedom = ptr(df)
	if method == "student" {
		r.DF = int(df)
	}
	if massDep {
		r.Note += "; mass-dependent endpoint: this test is unadjusted; consider the CalR ANCOVA mode"
	}
	r.Note += "; 95% CI is unadjusted for multiplicity"
	return r, d
}

func normalizeBoxStatistics(r *BoxRequest) error {
	if err := normalizeBoxPlotStyle(r); err != nil {
		return err
	}
	if r.SignificanceMode == "" {
		r.SignificanceMode = "stars"
	}
	if r.SignificanceMode != "stars" && r.SignificanceMode != "pvalue" {
		return fmt.Errorf("差异标注方式请选择星号或四位小数P值")
	}
	if r.TestMethod == "" {
		r.TestMethod = "calr"
	}
	if r.PAdjust == "" {
		r.PAdjust = "none"
	}
	if r.FamilyScope == "" {
		r.FamilyScope = "per_metric"
	}
	switch r.TestMethod {
	case "calr":
	default:
		return fmt.Errorf("新版Box plots使用CalR模型；请将比较方法设为calr并重新生成，旧的自动t/U设置不再适用")
	}
	switch r.PAdjust {
	case "BH", "BY", "holm", "none":
	default:
		return fmt.Errorf("多重校正应为BH、BY、holm或none")
	}
	if r.FamilyScope != "per_metric" && r.FamilyScope != "all_selected" {
		return fmt.Errorf("请选择各指标内或所有已选指标的校正范围")
	}
	return nil
}

func adjustBoxP(report *BoxReport) {
	families := map[string][]*BoxPhase{}
	for i := range report.Graphs {
		g := &report.Graphs[i]
		family := g.Metric
		if report.Request.FamilyScope == "all_selected" {
			family = "all_selected_metrics"
		}
		for j := range g.Phases {
			families[family] = append(families[family], &g.Phases[j])
		}
	}
	for family, all := range families {
		var valid []*BoxPhase
		for _, p := range all {
			p.AdjustedP = nil
			if p.Stats.P != nil && finite(*p.Stats.P) && *p.Stats.P >= 0 && *p.Stats.P <= 1 {
				valid = append(valid, p)
			}
		}
		sort.SliceStable(valid, func(i, j int) bool { return *valid[i].Stats.P < *valid[j].Stats.P })
		m := len(all)
		for _, p := range all {
			p.Correction = BoxCorrection{Method: report.Request.PAdjust, Family: family, Planned: m, Valid: len(valid)}
		}
		if report.Request.PAdjust == "none" {
			for i, p := range valid {
				p.AdjustedP = ptr(*p.Stats.P)
				p.Correction.Rank = i + 1
			}
			continue
		}
		if report.Request.PAdjust == "holm" {
			previous := 0.
			for i, p := range valid {
				previous = math.Min(1, math.Max(previous, *p.Stats.P*float64(m-i)))
				p.AdjustedP = ptr(previous)
				p.Correction.Rank = i + 1
			}
			continue
		}
		factor := 1.
		if report.Request.PAdjust == "BY" {
			factor = 0
			for i := 1; i <= m; i++ {
				factor += 1 / float64(i)
			}
		}
		next := 1.
		for i := len(valid) - 1; i >= 0; i-- {
			p := valid[i]
			next = math.Min(next, *p.Stats.P*float64(m)*factor/float64(i+1))
			p.AdjustedP = ptr(math.Min(1, next))
			p.Correction.Rank = i + 1
		}
	}
}
