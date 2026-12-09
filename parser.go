package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/simplifiedchinese"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

func decodeCSV(b []byte) (string, string, error) {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		le := b[0] == 0xff
		b = b[2:]
		if len(b)%2 != 0 {
			return "", "", fmt.Errorf("UTF-16文件字节数不完整")
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			if le {
				u[i] = uint16(b[i*2]) | uint16(b[i*2+1])<<8
			} else {
				u[i] = uint16(b[i*2])<<8 | uint16(b[i*2+1])
			}
		}
		return string(utf16.Decode(u)), "UTF-16", nil
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	if utf8.Valid(b) {
		return string(b), "UTF-8", nil
	}
	// TSE's Western export uses a Windows-1252 degree sign immediately before C.
	if bytes.Contains(b, []byte{0xb0, 'C'}) || bytes.Contains(b, []byte{0xb0, 'F'}) {
		d, e := charmap.Windows1252.NewDecoder().Bytes(b)
		return string(d), "Windows-1252", e
	}
	if d, e := simplifiedchinese.GB18030.NewDecoder().Bytes(b); e == nil && !bytes.Contains(d, []byte("\uFFFD")) {
		return string(d), "GB18030", nil
	}
	d, e := charmap.Windows1252.NewDecoder().Bytes(b)
	if e != nil {
		return "", "", e
	}
	return string(d), "Windows-1252", nil
}

var headerNormalizer = strings.NewReplacer(" ", "", "_", "", ".", "", "-", "", "\t", "", "\r", "", "\n", "")

func norm(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(s, "\uFEFF"))
	if i := strings.Index(s, "["); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(s)
	return headerNormalizer.Replace(s)
}
func number(s string) float64 {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\u00a0", "")
	if s == "" || s == "-" || strings.EqualFold(s, "NA") || strings.EqualFold(s, "NaN") {
		return math.NaN()
	}
	if strings.Contains(s, ",") && !strings.Contains(s, ".") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	v, e := strconv.ParseFloat(s, 64)
	if e != nil || !finite(v) {
		return math.NaN()
	}
	return v
}
func value(row []string, j int) string {
	if j < 0 || j >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[j])
}
func idx(h []string, keys ...string) int {
	for i, s := range h {
		for _, k := range keys {
			if norm(s) == norm(k) {
				return i
			}
		}
	}
	return -1
}
func delimiter(s string) rune {
	lines := strings.Split(s, "\n")
	bestScore := -1
	best := ','
	for _, d := range []rune{',', ';', '\t'} {
		for _, l := range lines {
			lo := strings.ToLower(l)
			if strings.Contains(lo, "date") || strings.Contains(lo, "日期") || strings.Contains(lo, "datetime") {
				n := strings.Count(l, string(d))
				if n > bestScore {
					bestScore = n
					best = d
				}
			}
		}
	}
	return best
}

var dateDigits = regexp.MustCompile("[0-9]+")

// Infer one date order for the entire file, rather than guessing separately for
// each row. An explicitly contradictory order must not cause partial import.
func resolveDateOrder(rows [][]string, dateColumn, dateTimeColumn int, requested string) (string, error) {
	dmy, mdy, ymd, other := 0, 0, 0, 0
	for _, row := range rows {
		s := value(row, dateColumn)
		if dateTimeColumn >= 0 {
			s = value(row, dateTimeColumn)
		}
		p := dateDigits.FindAllString(s, 3)
		if len(p) != 3 {
			continue
		}
		a, _ := strconv.Atoi(p[0])
		b, _ := strconv.Atoi(p[1])
		c, _ := strconv.Atoi(p[2])
		if len(p[0]) == 4 {
			if a >= 1990 && a <= 2200 && b >= 1 && b <= 12 && c >= 1 && c <= 31 {
				ymd++
			}
			continue
		}
		if c < 100 {
			c += 2000
		}
		if c < 1990 || c > 2200 || a < 1 || a > 31 || b < 1 || b > 31 {
			continue
		}
		other++
		if a > 12 && b <= 12 {
			dmy++
		}
		if b > 12 && a <= 12 {
			mdy++
		}
	}
	if dmy > 0 && mdy > 0 {
		return "", fmt.Errorf("文件同时出现日/月/年和月/日/年的无歧义记录，不能安全自动混合；请核对原始导出格式")
	}
	if requested == "" || requested == "AUTO" {
		switch {
		case mdy > 0:
			return "MDY", nil
		case dmy > 0:
			return "DMY", nil
		case ymd > 0 && other == 0:
			return "YMD", nil
		default:
			return "", fmt.Errorf("日期先后无法无歧义自动识别（例如04/05/2026）；请按实验记录手动选择日/月/年或月/日/年后重新导入")
		}
	}
	if requested == "DMY" && mdy > 0 {
		return "", fmt.Errorf("日期格式选择冲突：文件出现10/16/2026一类月份在前的记录，请选择“月/日/年”或“自动识别”后重新导入")
	}
	if requested == "MDY" && dmy > 0 {
		return "", fmt.Errorf("日期格式选择冲突：文件存在日期在前的记录，请选择“日/月/年”或“自动识别”后重新导入")
	}
	if requested == "YMD" && other > 0 {
		return "", fmt.Errorf("文件并非统一的年/月/日格式，请选择正确顺序或自动识别后重新导入")
	}
	if ymd > 0 && other == 0 {
		return "YMD", nil
	}
	return requested, nil
}

func parseTime(d, t, order string) (time.Time, error) {
	s := strings.TrimSpace(d + " " + t)
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02 15:04", "2006/01/02 15:04:05", "2006/01/02 15:04", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02_15:04:05"} {
		if q, e := time.Parse(layout, s); e == nil {
			return q, nil
		}
	}
	p := dateDigits.FindAllString(s, -1)
	if len(p) < 5 {
		return time.Time{}, fmt.Errorf("无法识别日期时间 %q", s)
	}
	ns := make([]int, len(p))
	for i := range p {
		ns[i], _ = strconv.Atoi(p[i])
	}
	y, m, dd := ns[0], ns[1], ns[2]
	if len(p[0]) != 4 {
		y = ns[2]
		if y < 100 {
			y += 2000
		}
		if order == "MDY" {
			m, dd = ns[0], ns[1]
		} else {
			dd, m = ns[0], ns[1]
		}
	}
	h, mi, se := ns[3], ns[4], 0
	if len(ns) > 5 {
		se = ns[5]
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "pm") && h < 12 {
		h += 12
	}
	if strings.Contains(low, "am") && h == 12 {
		h = 0
	}
	if y < 1990 || y > 2200 || m < 1 || m > 12 || dd < 1 || dd > 31 || h > 23 || mi > 59 || se > 59 {
		return time.Time{}, fmt.Errorf("日期时间越界 %q，请检查DMY/MDY设置", s)
	}
	q := time.Date(y, time.Month(m), dd, h, mi, se, 0, time.UTC)
	if q.Month() != time.Month(m) || q.Day() != dd {
		return time.Time{}, fmt.Errorf("无效日期 %q", s)
	}
	return q, nil
}
func unitScale(metric, unit string) (float64, error) {
	u := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(unit), " ", ""))
	u = strings.Trim(u, "[]")
	if u == "" {
		return 1, nil
	}
	if metric == "mass" {
		switch u {
		case "g", "gram", "grams":
			return 1, nil
		case "kg":
			return 1000, nil
		case "mg":
			return .001, nil
		}
		return 0, fmt.Errorf("无法将总质量单位 %q 换算为 g", unit)
	}
	if metric == "bodytemp" && u != "c" && u != "°c" && u != "℃" && u != "degc" && u != "celsius" {
		return 0, fmt.Errorf("动物体温需要摄氏度数据，当前单位为 %q", unit)
	}
	if (metric == "feed" || metric == "drink") && (strings.Contains(u, "/kg") || strings.Contains(u, "kg-1") || strings.Contains(u, "kg⁻¹")) {
		return 0, fmt.Errorf("%s 使用了按体重归一化的单位 %q，组间模型需要每只动物的绝对摄入量", metric, unit)
	}
	if (metric == "vo2" || metric == "vco2" || metric == "ee") && strings.Contains(u, "kg") {
		return 0, fmt.Errorf("字段仍包含/kg单位，必须导出VO2(3)、VCO2(3)、H(3)")
	}
	if metric == "vo2" || metric == "vco2" {
		switch u {
		case "ml/h", "ml/hr":
			return 1, nil
		case "ml/min":
			return 60, nil
		case "l/h", "l/hr":
			return 1000, nil
		case "l/min":
			return 60000, nil
		}
		return 0, fmt.Errorf("不能自动确认气体单位 %q，支持mL/h、mL/min、L/h、L/min", unit)
	}
	if metric == "ee" {
		switch u {
		case "kcal/h", "kcal/hr":
			return 1, nil
		case "kj/h", "kj/hr":
			return 1 / 4.184, nil
		case "w", "watt":
			return 3600 / 4184., nil
		}
		return 0, fmt.Errorf("不能自动确认EE单位 %q", unit)
	}
	return 1, nil
}

func columnUnit(header, units []string, col int) string {
	if u := value(units, col); u != "" {
		return u
	}
	if s := header[col]; strings.Contains(s, "[") {
		return s[strings.IndexByte(s, '['):]
	}
	return ""
}

// TSE can supply two columns called SumR+L, one measured in rotations
// and the other in cm. CalR Data defines its unqualified wheel column in m.
func wheelMetric(header, unit string, isCalR bool) (string, float64, error) {
	name := norm(header)
	switch name {
	case "wheel", "wheelrunning", "wheeldistance", "wheelrotations", "sumr+l":
	default:
		return "", 0, nil
	}
	u := strings.ToLower(strings.Trim(strings.TrimSpace(unit), "[] "))
	switch u {
	case "m", "m/interval":
		return "wheel", 1, nil
	case "cm", "cm/interval":
		return "wheel", .01, nil
	case "mm", "mm/interval":
		return "wheel", .001, nil
	case "cnt", "cnts", "count", "counts", "rev", "revs", "turns", "rotations", "turns/interval":
		return "wheelturns", 1, nil
	case "":
		if isCalR && name == "wheel" {
			return "wheel", 1, nil
		}
		if name == "wheelrotations" {
			return "wheelturns", 1, nil
		}
	}
	return "", 0, fmt.Errorf("跑轮列 %s 的单位 %q 未识别，请标明每间隔距离或转数", header, unit)
}
func parseFile(name string, b []byte, runID, order string) ([]Record, []Subject, Run, []string, error) {
	if bytes.HasPrefix(b, []byte{'P', 'K', 3, 4}) || bytes.HasPrefix(b, []byte{0x1f, 0x8b}) || bytes.HasPrefix(b, []byte("RDX")) || bytes.HasPrefix(b, []byte("RDA")) {
		return nil, nil, Run{}, nil, fmt.Errorf("%s不是CSV/CalR文本数据，请导出CalR Data CSV后读取", name)
	}
	text, enc, e := decodeCSV(b)
	if e != nil {
		return nil, nil, Run{}, nil, e
	}
	sep := delimiter(text)
	rd := csv.NewReader(strings.NewReader(text))
	rd.Comma = sep
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	rd.TrimLeadingSpace = true
	var rows [][]string
	for {
		r, e := rd.Read()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, nil, Run{}, nil, fmt.Errorf("%s: CSV解析失败：%w", name, e)
		}
		rows = append(rows, r)
	}
	header := -1
	for i, r := range rows {
		date := idx(r, "Date", "日期")
		dt := idx(r, "Date.Time", "DateTime", "Date_Time", "日期时间")
		animal := idx(r, "Animal No.", "Animal", "subject.id", "Subject", "AnimalID", "动物编号")
		cage := idx(r, "Box", "Cage", "笼号")
		if (date >= 0 || dt >= 0) && (animal >= 0 || cage >= 0) {
			header = i
			break
		}
	}
	if header < 0 {
		for _, row := range rows {
			if idx(row, "group_names", "group.names") >= 0 || (idx(row, "group1") >= 0 && idx(row, "xrange") >= 0) {
				return nil, nil, Run{}, nil, fmt.Errorf("%s是CalR Session设置文件，缺少逐时测量数据；请选择CalR Data文件", name)
			}
		}
		if strings.HasSuffix(strings.ToLower(name), ".calr") {
			return nil, nil, Run{}, nil, fmt.Errorf("%s未找到CalR逐时数据表，需要Date.Time及subject.id/cage列；Session文件不能用于合并数据", name)
		}
		return nil, nil, Run{}, nil, fmt.Errorf("%s：找不到Date/Time与Animal No./Box主数据表。请在TSE选择Export table Format 1，而非Format 2", name)
	}
	h := rows[header]
	timeState, timeStateErr := parseTimePlotHeader(rows[:header])
	if timeStateErr != nil {
		return nil, nil, Run{}, nil, fmt.Errorf("%s：%w", name, timeStateErr)
	}
	isCalR := idx(h, "Date.Time") >= 0 && idx(h, "subject.id", "subject.mass") >= 0
	di, ti, dt := idx(h, "Date", "日期"), idx(h, "Time", "时间"), idx(h, "Date.Time", "DateTime", "Date_Time", "日期时间")
	ai, ci := idx(h, "Animal No.", "Animal", "subject.id", "Subject", "AnimalID", "动物编号"), idx(h, "Box", "Cage", "笼号")
	sourceDateIndex, sourceSubjectIndex := idx(h, "Source.DateTime"), idx(h, "Source.Subject")
	filterGapIndex := idx(h, "Filter.GapBefore")
	interruptIndex := idx(h, "Continuous.Interrupt")
	var photoperiod *[2]float64
	declaredDate, declaredFeed, declaredDrink := "", "", ""
	for _, row := range rows[:header] {
		switch value(row, 0) {
		case "Export_Photoperiod":
			l, e := strconv.ParseFloat(value(row, 1), 64)
			d, f := strconv.ParseFloat(value(row, 2), 64)
			if e != nil || f != nil || !finite(l) || !finite(d) || l < 0 || l >= 24 || d < 0 || d >= 24 || l == d {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：光周期设置无效", name)
			}
			photoperiod = &[2]float64{l, d}
		case "Export_Date_Order":
			declaredDate = value(row, 1)
		case "Export_Intake_Modes":
			if value(row, 1) != "feed" || value(row, 3) != "drink" {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：导出摄入类型声明无效", name)
			}
			declaredFeed, declaredDrink = value(row, 2), value(row, 4)
		}
	}
	if declaredDate != "" || declaredFeed != "" || declaredDrink != "" {
		if _, err := normalizeCSVExportFormat(CSVExportFormat{DateOrder: declaredDate, FeedMode: declaredFeed, DrinkMode: declaredDrink}); err != nil {
			return nil, nil, Run{}, nil, fmt.Errorf("%s：%w", name, err)
		}
	}
	companion := map[string]int{}
	for channel, mode := range map[string]string{"feed": declaredFeed, "drink": declaredDrink} {
		if mode == "cumulative" {
			column := "Export.Feed.Interval"
			if channel == "drink" {
				column = "Export.Drink.Interval"
			}
			companion[channel] = idx(h, column)
			if companion[channel] < 0 {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：累计导出文件缺少%s伴随增量列", name, column)
			}
		}
	}
	cleanedInterval := false
	groupNames := [2]string{}
	for _, row := range rows[:header] {
		if value(row, 0) == "TSE TimePlot group names" {
			groupNames = exportGroupNames([2]string{value(row, 1), value(row, 2)})
		}
	}
	for _, row := range rows[:header] {
		if value(row, 0) == "Filter_Intake_Mode" && value(row, 1) == "interval" {
			cleanedInterval = true
		}
	}
	autoDate := order == "AUTO" || order == ""
	if declaredDate != "" {
		if autoDate {
			order = declaredDate
		} else if order != declaredDate {
			return nil, nil, Run{}, nil, fmt.Errorf("%s：文件声明日期%s，与所选%s不一致，请按导出设置选择", name, declaredDate, order)
		}
	}

	order, e = resolveDateOrder(rows[header+1:], di, dt, order)
	if e != nil {
		return nil, nil, Run{}, nil, fmt.Errorf("%s：%w", name, e)
	}
	specs := map[string][]string{
		"vo2": {"VO2(3)", "vo2"}, "vco2": {"VCO2(3)", "vco2"}, "ee": {"H(3)", "ee"},
		"rer": {"RER", "RQ"}, "feed": {"Feed", "Food", "Feed1"}, "drink": {"Drink", "Water", "Drink1"},
		"activity": {"XT+YT", "xytot", "Activity"}, "ambulation": {"xyamb", "XA+YA"},
		"bodytemp": {"body.temp", "BodyTemperature", "CoreTemperature", "TempT", "体温"},
		"temp":     {"TempC", "CageTemp", "Temperature", "Temp"}, "mass": {"Weight", "subject.mass", "BodyMass"},
	}
	columns := map[string]int{}
	for k, a := range specs {
		if j := idx(h, a...); j >= 0 {
			columns[k] = j
		}
	}
	accumulated := map[string]bool{}
	if isCalR {
		for _, key := range []string{"feed", "drink"} {
			j, exists := columns[key]
			hasValues := false
			if exists {
				for _, row := range rows[header+1:] {
					if finite(number(value(row, j))) {
						hasValues = true
						break
					}
				}
			}
			if !hasValues {
				if acc := idx(h, key+".acc"); acc >= 0 {
					for _, row := range rows[header+1:] {
						if finite(number(value(row, acc))) {
							columns[key] = acc
							accumulated[key] = true
							break
						}
					}
				}
			}
		}
	}
	warnings := []string{}
	if isCalR {
		warnings = append(warnings, name+"：已识别CalR标准逐时数据；vo2/vco2按mL/h、ee按kcal/h读取，subject.mass用于动物体重。分组请按实验记录核对。")
		for _, key := range []string{"feed", "drink"} {
			if accumulated[key] {
				warnings = append(warnings, name+"："+key+"无可用增量，读取"+key+".acc累计列；按源文件模式分析/导出时先作差。")
			}
		}
	}
	if autoDate {
		if declaredDate != "" {
			warnings = append(warnings, fmt.Sprintf("%s：按文件Export_Date_Order声明读取为%s；请核对下方原始起止时间", name, order))
		} else {
			warnings = append(warnings, fmt.Sprintf("%s：按整文件无歧义日期自动识别为%s；请核对下方原始起止时间", name, order))
		}
	}
	for _, k := range []string{"feed", "drink"} {
		if j, ok := columns[k]; ok && (norm(h[j]) == "feed1" || norm(h[j]) == "drink1") {
			warnings = append(warnings, fmt.Sprintf("%s：已识别%s为%s；如有多个传感通道，仅使用当前识别列，不自动合并", name, h[j], metricFor(k).Label))
		}
	}
	_, hasVO2 := columns["vo2"]
	if idx(h, "VO2(1)", "VO2(2)") >= 0 && !hasVO2 {
		warnings = append(warnings, name+"：未找到VO2(3)，不会使用归一化的VO2(1)/(2)替代")
	}
	scales := map[string]float64{}
	unitRow := -1
	var units []string
	if header+1 < len(rows) && strings.Contains(strings.Join(rows[header+1], ""), "[") {
		unitRow = header + 1
		units = rows[unitRow]
	}
	for k, j := range columns {
		scale, ue := unitScale(k, columnUnit(h, units, j))
		if ue != nil {
			delete(columns, k)
			warnings = append(warnings, name+"："+ue.Error())
			continue
		}
		scales[k] = scale
	}
	for j, field := range h {
		k, scale, err := wheelMetric(field, columnUnit(h, units, j), isCalR)
		if err != nil {
			warnings = append(warnings, name+"："+err.Error())
		} else if k != "" {
			if _, exists := columns[k]; exists {
				continue
			}
			columns[k], scales[k] = j, scale
		}
	}
	if len(columns) == 0 {
		return nil, nil, Run{}, nil, fmt.Errorf("%s 中没有可用的指标和单位。%s", name, strings.Join(warnings, " "))
	}
	masses := map[string]float64{}
	for i := 0; i < header; i++ {
		if idx(rows[i], "Box", "Cage") >= 0 && idx(rows[i], "Animal No.", "Animal", "AnimalID") >= 0 && idx(rows[i], "Weight") >= 0 {
			mh := rows[i]
			mc, ma, mw := idx(mh, "Box", "Cage"), idx(mh, "Animal No.", "Animal", "AnimalID"), idx(mh, "Weight")
			var mu []string
			if i+1 < header && strings.HasPrefix(value(rows[i+1], mw), "[") {
				mu = rows[i+1]
			}
			factor, err := unitScale("mass", columnUnit(mh, mu, mw))
			if err != nil {
				warnings = append(warnings, name+"："+err.Error())
				continue
			}
			for j := i + 1; j < header; j++ {
				v := number(value(rows[j], mw)) * factor
				if finite(v) && (v > 0 || timeState != nil && v == 0) {
					masses[value(rows[j], ma)] = v
					masses["cage:"+value(rows[j], mc)] = v
				}
			}
		}
	}
	var records []Record
	type interruptRow struct {
		Record
		animal, cage string
	}
	var interrupts []interruptRow
	subjects := map[string]*Subject{}
	seen := map[string]bool{}
	bad := 0
	dupes := 0
	missing := map[string]int{}
	nonpositiveVO2 := 0
	rerLow, rerHigh := math.Inf(1), math.Inf(-1)
	for i := header + 1; i < len(rows); i++ {
		row := rows[i]
		if i == unitRow || len(row) < 3 {
			continue
		}
		date, tm := value(row, di), value(row, ti)
		if dt >= 0 {
			date, tm = value(row, dt), ""
		}
		// Inspect the date field only. Scanning and normalizing every numeric
		// cell to look for repeated headers caused excessive work on long runs.
		normalDate := norm(date)
		if normalDate == "date" || normalDate == "datetime" || normalDate == "日期" || normalDate == "日期时间" {
			continue
		}
		if date == "" {
			continue
		}
		at, er := parseTime(date, tm, order)
		if er != nil {
			bad++
			continue
		}
		animal, cage := value(row, ai), value(row, ci)
		if flag := strings.ToUpper(value(row, interruptIndex)); flag != "" && flag != "FALSE" {
			if flag != "TRUE" || missingID(cage) {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：第%d行断点标记须为TRUE/FALSE，且TRUE行必须有BOX", name, i+1)
			}
			for _, indexes := range []map[string]int{columns, companion} {
				for _, col := range indexes {
					if value(row, col) != "" {
						return nil, nil, Run{}, nil, fmt.Errorf("%s：第%d行是断点行，测量值须留空", name, i+1)
					}
				}
			}
			rec := Record{Run: runID, File: name, Time: at, Row: i + 1, ContinuousInterrupt: true}
			if timeState != nil {
				if err := parseTimePlotRecord(&rec, row, h); err != nil {
					return nil, nil, Run{}, nil, fmt.Errorf("%s第%d行：%w", name, i+1, err)
				}
			}
			interrupts = append(interrupts, interruptRow{Record: rec, animal: animal, cage: cage})
			continue
		}
		if missingID(animal) {
			animal = cage
		}
		if missingID(animal) {
			bad++
			continue
		}
		id := runID + ":" + animal
		key := id + "@" + at.Format(time.RFC3339Nano)
		if seen[key] {
			dupes++
			continue
		}
		seen[key] = true
		v := map[string]float64{}
		for k, j := range columns {
			z := number(value(row, j))
			if finite(z) {
				v[k] = z * scales[k]
			} else {
				missing[k]++
			}
		}
		if _, hasRER := columns["rer"]; !hasRER {
			a, ok1 := v["vo2"]
			z, ok2 := v["vco2"]
			if ok1 && ok2 && a > 0 {
				v["rer"] = z / a
			}
		}
		if len(v) == 0 {
			continue
		}
		if z, ok := v["vo2"]; ok && z <= 0 {
			nonpositiveVO2++
		}
		if z, ok := v["rer"]; ok {
			rerLow = math.Min(rerLow, z)
			rerHigh = math.Max(rerHigh, z)
		}
		rec := Record{Subject: id, Run: runID, File: name, Time: at, Values: v, Row: i + 1}
		rec.SourceRun = value(row, idx(h, "Source.Run"))
		if col := idx(h, "Continuous.Interpolated"); col >= 0 {
			flag := value(row, col)
			if flag != "" && flag != "true" && flag != "false" {
				return nil, nil, Run{}, nil, fmt.Errorf("%s第%d行Continuous.Interpolated无效", name, i+1)
			}
			rec.ContinuousInterpolated = flag == "true"
			rec.ContinuousLeft = value(row, idx(h, "Continuous.Left"))
			rec.ContinuousRight = value(row, idx(h, "Continuous.Right"))
		}
		if timeState != nil {
			if err := parseTimePlotRecord(&rec, row, h); err != nil {
				return nil, nil, Run{}, nil, fmt.Errorf("%s第%d行：%w", name, i+1, err)
			}
		}
		if len(companion) > 0 {
			rec.IntakeIntervals = map[string]*float64{}
			for channel, j := range companion {
				text := value(row, j)
				rec.IntakeIntervals[channel] = nil
				if text != "" {
					increment := number(text)
					if !finite(increment) {
						return nil, nil, Run{}, nil, fmt.Errorf("%s：第%d行伴随增量无效", name, i+1)
					}
					rec.IntakeIntervals[channel] = &increment
				}
			}
		}

		if filterGapIndex >= 0 {
			gap := strings.ToLower(value(row, filterGapIndex))
			if gap != "" && gap != "true" && gap != "false" {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：第%d行Filter.GapBefore必须为true/false或空白", name, i+1)
			}
			rec.FilterGapBefore = gap == "true"
		}
		if sourceDateIndex >= 0 {
			if t, e := parseTime(value(row, sourceDateIndex), "", "YMD"); e == nil {
				rec.OriginalTime = t
			}
		}
		if sourceSubjectIndex >= 0 {
			rec.SourceSubject = value(row, sourceSubjectIndex)
		}
		records = append(records, rec)
		sub := subjects[id]
		if sub == nil {
			mass, saved := masses[animal]
			if !saved {
				mass = masses["cage:"+cage]
			}
			sub = &Subject{ID: id, Animal: animal, Cage: cage, Run: runID, File: name, Group: 0, Mass: mass, Start: stamp(at), End: stamp(at)}
			// Explicit numeric codes preserve A/B even for identical or numeric names.
			j := idx(h, "Group.Code", "GroupCode")
			if j < 0 {
				j = idx(h, "Group")
			}
			if j >= 0 {
				g := number(value(row, j))
				if g == 2 && idx(h, "Group.Code", "GroupCode") >= 0 {
					sub.Group = -1
				} else if finite(g) && g == math.Trunc(g) && g >= -1 && g <= 1 {
					sub.Group = int(g)
				}
			}
			subjects[id] = sub
		}
		if sub.Mass <= 0 {
			// The Time plots animal table records zero for a cleared static
			// weight. Dynamic Weight readings must not overwrite that setting.
			_, saved := masses[animal]
			if m, ok := v["mass"]; ok && m > 0 && (timeState == nil || !saved) {
				sub.Mass = m
			}
		}
		sub.Count++
		if stamp(at) < sub.Start {
			sub.Start = stamp(at)
		}
		if stamp(at) > sub.End {
			sub.End = stamp(at)
		}
	}
	if len(records) == 0 {
		return nil, nil, Run{}, nil, fmt.Errorf("%s没有可用记录，请检查日期格式、表头和数字格式", name)
	}
	if len(interrupts) > 0 {
		byCage := make(map[string]*Subject)
		ambiguous := make(map[string]bool)
		for _, subject := range subjects {
			cage := continuousBox(*subject)
			if byCage[cage] != nil {
				ambiguous[cage] = true
			}
			byCage[cage] = subject
		}
		for _, gap := range interrupts {
			cage := continuousBox(Subject{Cage: gap.cage})
			var subject *Subject
			if !missingID(gap.animal) {
				subject = subjects[runID+":"+gap.animal]
			} else if !ambiguous[cage] {
				subject = byCage[cage]
			}
			if subject == nil || continuousBox(*subject) != cage {
				return nil, nil, Run{}, nil, fmt.Errorf("%s：第%d行的断点BOX无法唯一匹配实测动物", name, gap.Row)
			}
			gap.Subject = subject.ID
			key := gap.Subject + "@" + gap.Time.Format(time.RFC3339Nano)
			if seen[key] {
				dupes++
				continue
			}
			seen[key] = true
			subject.Count++
			records = append(records, gap.Record)
		}
	}
	if bad > 0 {
		warnings = append(warnings, fmt.Sprintf("%s：%d行日期/编号无法识别，未导入；请核对DMY/MDY", name, bad))
	}
	if dupes > 0 {
		warnings = append(warnings, fmt.Sprintf("%s：%d条重复的动物/时间记录被忽略，请核查原文件", name, dupes))
	}
	var miss []string
	for _, k := range []string{"rer", "vo2", "vco2", "ee"} {
		if missing[k] > 0 {
			miss = append(miss, fmt.Sprintf("%s %d条", metricFor(k).Label, missing[k]))
		}
	}
	if len(miss) > 0 {
		warnings = append(warnings, name+"：缺失/非数字读数："+strings.Join(miss, "，")+"；保留各行其他有效指标，不补零")
	}
	if nonpositiveVO2 > 0 || rerLow < 0 {
		rangeNote := ""
		if finite(rerLow) {
			rangeNote = fmt.Sprintf("；RER实际范围[%g, %g]", rerLow, rerHigh)
		}
		warnings = append(warnings, fmt.Sprintf("%s：检测到VO2≤0的记录%d条%s。原值未自动删除；请结合仪器记录和可选3SD筛除核查", name, nonpositiveVO2, rangeNote))
	}
	_, hasVCO2 := columns["vco2"]
	if _, exists := columns["rer"]; !exists && hasVO2 && hasVCO2 {
		warnings = append(warnings, name+"：没有RER列，已用每行VCO2/VO2计算，未使用组均值相除")
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].Subject == records[j].Subject {
			return records[i].Time.Before(records[j].Time)
		}
		return records[i].Subject < records[j].Subject
	})
	var subs []Subject
	var deltas []float64
	for _, s := range subjects {
		subs = append(subs, *s)
	}
	sort.Slice(subs, func(i, j int) bool { return subs[i].ID < subs[j].ID })
	earliest, latest := records[0].Time, records[0].Time
	var lastMeasured Record
	for _, r := range records {
		if r.Time.Before(earliest) {
			earliest = r.Time
		}
		if r.Time.After(latest) {
			latest = r.Time
		}
		if r.ContinuousInterrupt {
			continue
		}
		if lastMeasured.Subject == r.Subject {
			d := r.Time.Sub(lastMeasured.Time).Minutes()
			if d > 0 {
				deltas = append(deltas, d)
			}
		}
		lastMeasured = r
	}
	step := median(deltas)
	if !finite(step) {
		step = 10
	}
	maxGap := 0.
	for _, d := range deltas {
		maxGap = math.Max(maxGap, d)
	}
	if maxGap > 3*step {
		warnings = append(warnings, fmt.Sprintf("%s：同鼠记录最长间隔%.2f分钟，采样间隔中位数%.2f分钟；缺测分箱保留断点，不跨缺口平滑", name, maxGap, step))
	}
	suggestion := ""
	format := "TSE / compatible CSV"
	feedMode, drinkMode := "interval", "interval"
	if isCalR {
		format = "CalR Data"
		suggestion = "interval"
		if accumulated["feed"] {
			feedMode = "cumulative"
		}
		if accumulated["drink"] {
			drinkMode = "cumulative"
		}
		if feedMode == "cumulative" && drinkMode == "cumulative" {
			suggestion = "cumulative"
		}
	}
	if !cleanedInterval && numberedIntakeLooksCumulative(records, columns, h) {
		suggestion = "cumulative"
		feedMode, drinkMode = "cumulative", "cumulative"
		warnings = append(warnings, name+"：Feed1/Drink1持续非递减且有多次增长，呈累计趋势；默认选择“累计值先作差”，请按仪器设置核对。该选项不影响RER/VO2/EE")
	}
	if declaredFeed != "" || declaredDrink != "" {
		feedMode, drinkMode = declaredFeed, declaredDrink
		suggestion = ""
		if feedMode == drinkMode {
			suggestion = feedMode
		}
		if len(companion) > 0 {
			warnings = append(warnings, name+"：累计列附带Export.*.Interval增量；按文件累计设置读取时，保留首条及缺失后的增量，不重复差分。")
		}
	}
	digest := sha256.Sum256(b)
	run := Run{Photoperiod: photoperiod, ID: runID, File: name, SHA256: hex.EncodeToString(digest[:]), Encoding: enc, Delimiter: string(sep), DateOrder: order, IntakeSuggestion: suggestion, Format: format, FeedInputMode: feedMode, DrinkInputMode: drinkMode, Start: stamp(earliest), End: stamp(latest), Count: len(records), Interval: step}
	run.GroupNames = groupNames
	run.TimeImport = timeState
	if cleanedInterval {
		run.InputIntakeMode, run.FeedInputMode, run.DrinkInputMode, run.IntakeSuggestion = "interval", "interval", "interval", "interval"
		warnings = append(warnings, name+"：Time plots清洗导出文件，摄食/饮水已为间隔增量；按源文件模式读取时不再次作差，Filter.GapBefore标记的已删除时点不跨越积分。")
	}
	return records, subs, run, warnings, nil
}

func missingID(s string) bool {
	return s == "" || strings.EqualFold(s, "NA") || strings.EqualFold(s, "NaN") || strings.EqualFold(s, "null")
}

func numberedIntakeLooksCumulative(records []Record, columns map[string]int, header []string) bool {
	found := false
	for _, k := range []string{"feed", "drink"} {
		j, ok := columns[k]
		if !ok {
			continue
		}
		if norm(header[j]) != "feed1" && norm(header[j]) != "drink1" {
			return false
		}
		previous := map[string]float64{}
		pairs, rises := 0, 0
		for _, r := range records {
			v, ok := r.Values[k]
			if !ok {
				continue
			}
			if p, exists := previous[r.Subject]; exists {
				pairs++
				if v < p-1e-9 {
					return false
				}
				if v > p+1e-9 {
					rises++
				}
			}
			previous[r.Subject] = v
		}
		if pairs < 20 || rises < 3 {
			return false
		}
		found = true
	}
	return found
}
func addFile(ds *Dataset, name string, b []byte, order string) error {
	next := 1
	for _, run := range ds.Runs {
		if n, err := strconv.Atoi(strings.TrimPrefix(run.ID, "R")); err == nil && n >= next && n < 1000000 {
			next = n + 1
		}
	}
	runID := fmt.Sprintf("R%02d", next)
	records, subs, r, w, e := parseFile(name, b, runID, order)
	if e != nil {
		return e
	}
	for _, existing := range ds.Runs {
		if existing.SHA256 == r.SHA256 {
			return fmt.Errorf("%s与已导入的%s字节完全相同，已阻止重复计入动物", name, existing.File)
		}
	}
	ds.Records = append(ds.Records, records...)
	ds.Subjects = append(ds.Subjects, subs...)
	ds.Runs = append(ds.Runs, r)
	ds.Warnings = append(ds.Warnings, w...)
	if ds.Inputs == nil {
		ds.Inputs = map[string][]byte{}
	}
	ds.Inputs[runID+"_"+name] = b
	found := map[string]bool{}
	for _, r := range ds.Records {
		for k := range r.Values {
			found[k] = true
		}
	}
	ds.Metrics = nil
	for _, m := range Metrics {
		if found[m.Key] {
			ds.Metrics = append(ds.Metrics, m)
		}
	}
	return nil
}
