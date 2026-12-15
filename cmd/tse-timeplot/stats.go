package main

import (
	"fmt"
	"math"
)

// Regularized incomplete beta, used for two-sided Student t probabilities.
func betaFraction(a, b, x float64) float64 {
	const tiny = 1e-300
	qab, qap, qam := a+b, a+1, a-1
	c, d := 1., 1-qab*x/qap
	if math.Abs(d) < tiny {
		d = tiny
	}
	d = 1 / d
	h := d
	for m := 1; m <= 300; m++ {
		mf := float64(m)
		aa := mf * (b - mf) * x / ((qam + 2*mf) * (a + 2*mf))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		h *= d * c
		aa = -(a + mf) * (qab + mf) * x / ((a + 2*mf) * (qap + 2*mf))
		d = 1 + aa*d
		if math.Abs(d) < tiny {
			d = tiny
		}
		c = 1 + aa/c
		if math.Abs(c) < tiny {
			c = tiny
		}
		d = 1 / d
		delta := d * c
		h *= delta
		if math.Abs(delta-1) < 3e-14 {
			break
		}
	}
	return h
}
func ibeta(a, b, x float64) float64 {
	if x <= 0 {
		return 0
	}
	if x >= 1 {
		return 1
	}
	ga, _ := math.Lgamma(a)
	gb, _ := math.Lgamma(b)
	gab, _ := math.Lgamma(a + b)
	bt := math.Exp(gab - ga - gb + a*math.Log(x) + b*math.Log1p(-x))
	if x < (a+1)/(a+b+2) {
		return bt * betaFraction(a, b, x) / a
	}
	return 1 - bt*betaFraction(b, a, 1-x)/b
}
func tP(t, df float64) float64 {
	if df <= 0 {
		return math.NaN()
	}
	return math.Max(0, math.Min(1, ibeta(df/2, 0.5, df/(df+t*t))))
}
func tCritical(df float64) float64 {
	lo, hi := 0., 1000.
	for i := 0; i < 90; i++ {
		m := (lo + hi) / 2
		if tP(m, df) > 0.05 {
			lo = m
		} else {
			hi = m
		}
	}
	return (lo + hi) / 2
}

type olsResult struct {
	Beta, SE []float64
	DF       int
}

func ols(x [][]float64, y []float64) (olsResult, error) {
	n := len(y)
	if n == 0 {
		return olsResult{}, fmt.Errorf("没有有效动物")
	}
	p := len(x[0])
	if n <= p {
		return olsResult{}, fmt.Errorf("有效动物数不足，无法估计误差")
	}
	mat := make([][]float64, p)
	for i := range mat {
		mat[i] = make([]float64, 2*p)
	}
	xty := make([]float64, p)
	for r := 0; r < n; r++ {
		for i := 0; i < p; i++ {
			xty[i] += x[r][i] * y[r]
			for j := 0; j < p; j++ {
				mat[i][j] += x[r][i] * x[r][j]
			}
		}
	}
	for i := 0; i < p; i++ {
		mat[i][p+i] = 1
	}
	for i := 0; i < p; i++ {
		pivot := i
		for j := i + 1; j < p; j++ {
			if math.Abs(mat[j][i]) > math.Abs(mat[pivot][i]) {
				pivot = j
			}
		}
		if math.Abs(mat[pivot][i]) < 1e-10 {
			return olsResult{}, fmt.Errorf("模型不可识别：体重没有变化、与组别完全对应或动物数不足")
		}
		mat[i], mat[pivot] = mat[pivot], mat[i]
		scale := mat[i][i]
		for j := 0; j < 2*p; j++ {
			mat[i][j] /= scale
		}
		for r := 0; r < p; r++ {
			if r != i {
				v := mat[r][i]
				for j := 0; j < 2*p; j++ {
					mat[r][j] -= v * mat[i][j]
				}
			}
		}
	}
	beta := make([]float64, p)
	for i := range beta {
		for j := 0; j < p; j++ {
			beta[i] += mat[i][p+j] * xty[j]
		}
	}
	sse := 0.
	for r := 0; r < n; r++ {
		fit := 0.
		for j := 0; j < p; j++ {
			fit += x[r][j] * beta[j]
		}
		sse += (y[r] - fit) * (y[r] - fit)
	}
	se := make([]float64, p)
	for i := range se {
		se[i] = math.Sqrt(math.Max(0, sse/float64(n-p)*mat[i][p+i]))
	}
	return olsResult{beta, se, n - p}, nil
}
func compareMeans(rows []SubjectMean, period string, massDep bool) StatResult {
	result, details := compareCalRBoxMeans(rows, period, massDep)
	result.ModelDetails = &details
	return result
}
