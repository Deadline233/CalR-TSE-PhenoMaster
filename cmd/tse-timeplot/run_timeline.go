package main

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"
	"time"
)

// Range previews use wall-clock positions, independently of Time plots binning.
// Calendar months/years are actual anniversaries (clamped at month end).
type rangeBar struct {
	Name       string
	Start, End time.Time
}
type rangeCluster struct {
	Start, End time.Time
	X1, X2     float64
}
type rangeTick struct {
	At    time.Time
	Label string
}
type rangeLayout struct {
	Bars                 []rangeBar
	Clusters             []rangeCluster
	First, Last, AxisEnd time.Time
	Unit                 string
	Ticks                []rangeTick
	Compressed           bool
	Omitted, Invalid     int
	Left, Right          float64
}

func rangeSeconds(a, b time.Time) float64 {
	return float64(b.Unix()-a.Unix()) + float64(b.Nanosecond()-a.Nanosecond())/1e9
}
func calendarMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	day := t.Day()
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()
	if day > last {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}
func rangeDuration(a, b time.Time) string {
	if b.Before(a) {
		return "无正间隔"
	}
	seconds := rangeSeconds(a, b)
	if seconds == 0 {
		return "0min"
	}
	if seconds < 60 {
		return "不足1分钟"
	}
	months := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
	for months > 0 && calendarMonths(a, months).After(b) {
		months--
	}
	at := calendarMonths(a, months)
	mins := int64(math.Floor(rangeSeconds(at, b)/60 + 1e-9))
	var parts []string
	if months >= 12 {
		parts = append(parts, fmt.Sprintf("%d年", months/12))
	}
	if months%12 > 0 {
		parts = append(parts, fmt.Sprintf("%d个月", months%12))
	}
	days := mins / (24 * 60)
	mins %= 24 * 60
	if months == 0 && days >= 7 {
		parts = append(parts, fmt.Sprintf("%d周", days/7))
		days %= 7
	}
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%d天", days))
	}
	if mins/60 > 0 {
		parts = append(parts, fmt.Sprintf("%dh", mins/60))
	}
	if mins%60 > 0 {
		parts = append(parts, fmt.Sprintf("%dmin", mins%60))
	}
	return strings.Join(parts, "")
}
func rangeAxis(first, last time.Time) (string, time.Time, []rangeTick) {
	span := rangeSeconds(first, last)
	unit, base, months := "小时", 3600., 0
	switch {
	case span < 2*3600:
		unit, base = "分钟", 60
	case span < 7*86400:
	case span < 56*86400:
		unit, base = "周", 7*86400
	case span < 730*86400:
		unit, months = "个月", 1
	default:
		unit, months = "年", 12
	}
	units := span / base
	if months > 0 {
		units = float64((last.Year()-first.Year())*12+int(last.Month()-first.Month())) / float64(months)
		if units < 1 {
			units = 1
		}
	}
	step := int(math.Ceil(niceStep(math.Max(units/6, 1))))
	if step < 1 {
		step = 1
	}
	var ticks []rangeTick
	var end time.Time
	for i := 0; i < 100; i++ {
		n := i * step
		at := first.Add(time.Duration(float64(n)*base) * time.Second)
		if months > 0 {
			at = calendarMonths(first, n*months)
		}
		ticks = append(ticks, rangeTick{at, fmt.Sprint(n)})
		if i > 0 && !at.Before(last) {
			end = at
			break
		}
	}
	return unit, end, ticks
}
func buildRangeLayout(d *Dataset, by, mode string) rangeLayout {
	l := rangeLayout{Left: 300, Right: 1152}
	if d == nil {
		return l
	}
	add := func(name, a, b string) {
		st, e1 := time.Parse("2006-01-02 15:04:05", a)
		en, e2 := time.Parse("2006-01-02 15:04:05", b)
		if e1 != nil || e2 != nil || en.Before(st) {
			l.Invalid++
			return
		}
		l.Bars = append(l.Bars, rangeBar{name, st, en})
	}
	if by == "subject" {
		// A continued animal can have separated source runs. Draw each actual
		// subject/run segment rather than inventing coverage between its endpoints.
		if len(d.Records) > 0 {
			type subjectSpan struct {
				ID, Run    string
				Start, End time.Time
			}
			spans := map[string]*subjectSpan{}
			for _, r := range d.Records {
				key := r.Subject + "\x00" + r.Run
				s := spans[key]
				if s == nil {
					spans[key] = &subjectSpan{r.Subject, r.Run, r.Time, r.Time}
					continue
				}
				if r.Time.Before(s.Start) {
					s.Start = r.Time
				}
				if r.Time.After(s.End) {
					s.End = r.Time
				}
			}
			keys := make([]string, 0, len(spans))
			for k := range spans {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				s := spans[k]
				add(s.ID+" · "+s.Run, stamp(s.Start), stamp(s.End))
			}
		} else {
			for _, s := range d.Subjects {
				add(s.ID, s.Start, s.End)
			}
		}
	} else {
		for _, r := range d.Runs {
			add(r.ID+"  "+r.File, r.Start, r.End)
		}
	}
	if len(l.Bars) == 0 {
		return l
	}
	sort.SliceStable(l.Bars, func(i, j int) bool { return l.Bars[i].Start.Before(l.Bars[j].Start) })
	l.First, l.Last = l.Bars[0].Start, l.Bars[0].End
	for _, b := range l.Bars {
		if b.End.After(l.Last) {
			l.Last = b.End
		}
	}
	// Derive gaps from RUN envelopes, even when plotting individual animals.
	var envelopes []rangeBar
	for _, r := range d.Runs {
		a, e1 := time.Parse("2006-01-02 15:04:05", r.Start)
		b, e2 := time.Parse("2006-01-02 15:04:05", r.End)
		if e1 == nil && e2 == nil && !b.Before(a) {
			envelopes = append(envelopes, rangeBar{r.ID, a, b})
		}
	}
	if len(envelopes) == 0 {
		envelopes = append(envelopes, l.Bars...)
	}
	// Include every displayed range in case run metadata is less complete.
	envelopes = append(envelopes, l.Bars...)
	sort.Slice(envelopes, func(i, j int) bool { return envelopes[i].Start.Before(envelopes[j].Start) })
	for _, b := range envelopes {
		if len(l.Clusters) == 0 || b.Start.After(l.Clusters[len(l.Clusters)-1].End) {
			l.Clusters = append(l.Clusters, rangeCluster{Start: b.Start, End: b.End})
		} else if b.End.After(l.Clusters[len(l.Clusters)-1].End) {
			l.Clusters[len(l.Clusters)-1].End = b.End
		}
	}
	occupied, largest := 0., 0.
	for i, c := range l.Clusters {
		occupied += math.Max(rangeSeconds(c.Start, c.End), 60)
		if i > 0 {
			largest = math.Max(largest, rangeSeconds(l.Clusters[i-1].End, c.Start))
		}
	}
	l.Compressed = mode == "durations" || (mode != "continuous" && largest >= 7*86400 && largest >= 4*occupied)
	if l.Compressed {
		width := l.Right - l.Left
		gap := 0.
		if len(l.Clusters) > 1 {
			gap = math.Min(32, width*.25/float64(len(l.Clusters)-1))
		}
		available := width - gap*float64(len(l.Clusters)-1)
		x := l.Left
		for i, c := range l.Clusters {
			w := available * (.35/float64(len(l.Clusters)) + .65*math.Max(rangeSeconds(c.Start, c.End), 60)/occupied)
			l.Clusters[i].X1 = x
			l.Clusters[i].X2 = x + w
			x += w + gap
		}
	} else {
		l.Unit, l.AxisEnd, l.Ticks = rangeAxis(l.First, l.Last)
	}
	if len(l.Bars) > 120 {
		l.Omitted = len(l.Bars) - 120
		l.Bars = l.Bars[:120]
	}
	return l
}
func (l rangeLayout) position(t time.Time) float64 {
	var x float64
	if l.Compressed {
		x = l.Right
		for _, c := range l.Clusters {
			if t.Before(c.Start) {
				x = c.X1
				break
			}
			if !t.After(c.End) {
				span := rangeSeconds(c.Start, c.End)
				if span <= 0 {
					x = (c.X1 + c.X2) / 2
				} else {
					x = c.X1 + rangeSeconds(c.Start, t)/span*(c.X2-c.X1)
				}
				break
			}
		}
	} else {
		x = l.Left + rangeSeconds(l.First, t)/rangeSeconds(l.First, l.AxisEnd)*(l.Right-l.Left)
	}
	return math.Max(l.Left, math.Min(l.Right, x))
}
func runTimelineSVGWithMode(d *Dataset, by, mode string) string {
	return runTimelineSVGStyled(d, by, mode, "Arial")
}
func runTimelineSVGStyled(d *Dataset, by, mode, family string) string {
	return renderRunTimelineSVG(d, by, mode, family, nil)
}

// A Continuous preview identifies the selected runs' exact end/start pair.
// This lets the same annotation work on both calendar and compressed axes.
type continuousRangeGap struct {
	from, to time.Time
	label    string
}

func renderRunTimelineSVG(d *Dataset, by, mode, family string, continuousGap *continuousRangeGap) string {
	l := buildRangeLayout(d, by, mode)
	if len(l.Bars) == 0 {
		return ""
	}
	nGaps := 0
	if continuousGap != nil {
		nGaps = 1
	} else if l.Compressed {
		nGaps = len(l.Clusters) - 1
	}
	height := 180. + float64(len(l.Bars))*76 + float64(nGaps)*54
	p := &svgPainter{}
	fmt.Fprintf(p, "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"1200\" height=\"%g\" viewBox=\"0 0 1200 %g\" font-family=\"%s\">", height, height, svgFontFamily(family))
	p.Rect(0, 0, 1200, height, "#FFFFFF", 1)
	title := "记录范围 · 自动适配时间轴"
	if l.Compressed {
		title = "记录范围 · 仅标时长与间隔（无横坐标）"
	}
	p.Text(28, 27, title, 17, "#0F172A", "start", 0)
	dateLayout := "2006-01-02 15:04"
	if continuousGap != nil {
		dateLayout = "2006-01-02 15:04:05"
	}
	p.Text(28, 51, l.First.Format(dateLayout)+" → "+l.Last.Format(dateLayout)+"；总跨度 "+rangeDuration(l.First, l.Last), 13, "#475569", "start", 0)
	note := "以最早记录为0；坐标上限向外取整，包含全部记录；显示省略秒。"
	if l.Compressed {
		note = "长间隔已压缩；横向距离不按统一时间比例，以标注为准。显示省略秒。"
	}
	if continuousGap != nil {
		note = "原始记录起止和段间间隔均显示到秒。"
		if l.Compressed {
			note = "长间隔已压缩，横向距离不按统一时间比例。起止与间隔以秒级标注为准。"
		}
	}
	p.Text(28, 74, note, 12, "#64748B", "start", 0)
	colors := []string{"#2563EB", "#D97C20"}
	for i, b := range l.Bars {
		y := 104. + float64(i)*76
		fmt.Fprintf(p, "<g class=\"range-bar\"><title>%s</title>", html.EscapeString(b.Name))
		name := []rune(b.Name)
		for line := 0; len(name) > 0 && line < 3; line++ {
			n := 24
			if len(name) < n {
				n = len(name)
			}
			text := string(name[:n])
			name = name[n:]
			if line == 2 && len(name) > 0 {
				text += "…"
			}
			p.Text(28, y-9+float64(line)*15, text, 12, "#334155", "start", 0)
		}
		x1, x2 := l.position(b.Start), l.position(b.End)
		// Butt caps and inward point markers prevent tiny final runs escaping the axis.
		if x2-x1 < 2 {
			cx := math.Max(l.Left+1, math.Min(l.Right-1, (x1+x2)/2))
			p.Rect(cx-1, y-5, 2, 10, colors[i%2], .85)
		} else {
			fmt.Fprintf(p, "<path d=\"M%.3f %.3f L%.3f %.3f\" fill=\"none\" stroke=\"%s\" stroke-width=\"9\" opacity=\"0.8\" stroke-linecap=\"butt\"/>\n", x1, y, x2, y, colors[i%2])
		}
		p.Text(l.Left, y+24, b.Start.Format(dateLayout)+" → "+b.End.Format(dateLayout)+"  ·  时长 "+rangeDuration(b.Start, b.End), 12, "#475569", "start", 0)
		p.WriteString("</g>")
	}
	y := 110. + float64(len(l.Bars))*76
	if continuousGap != nil {
		x1, x2 := l.position(continuousGap.from), l.position(continuousGap.to)
		p.WriteString("<g class=\"continuous-gap\">")
		p.Line([]xy{{x1, y - 10}, {x1, y}, {x2, y}, {x2, y - 10}}, "#7C3AED", 2, 1)
		p.Text(l.Left, y+22, "两段间隔："+continuousGap.label, 15, "#5B21B6", "start", 0)
		p.Text(l.Left, y+41, stamp(continuousGap.from)+" → "+stamp(continuousGap.to), 12, "#475569", "start", 0)
		p.WriteString("</g>")
		y += 54
	}
	if l.Compressed && continuousGap == nil {
		if len(l.Clusters) == 1 {
			p.Text(28, y, "Run范围重叠或相接，无正间隔。", 12, "#64748B", "start", 0)
		}
		for i := 1; i < len(l.Clusters); i++ {
			prev, next := l.Clusters[i-1], l.Clusters[i]
			gy := y + float64(i-1)*54
			p.Line([]xy{{prev.X2, gy - 7}, {prev.X2, gy}, {next.X1, gy}, {next.X1, gy - 7}}, "#94A3B8", 1, 1)
			text := fmt.Sprintf("间隔 %d：%s  ·  %s → %s", i, rangeDuration(prev.End, next.Start), prev.End.Format("2006-01-02 15:04"), next.Start.Format("2006-01-02 15:04"))
			p.Text(28, gy+21, text, 12, "#475569", "start", 0)
		}
	} else if !l.Compressed {
		p.Line([]xy{{l.Left, y}, {l.Right, y}}, "#64748B", 1, 1)
		for _, t := range l.Ticks {
			x := l.position(t.At)
			p.Line([]xy{{x, y}, {x, y + 5}}, "#64748B", 1, 1)
			p.Text(x, y+21, t.Label, 12, "#475569", "middle", 0)
		}
		p.Text((l.Left+l.Right)/2, y+43, "距最早记录（"+l.Unit+"）", 13, "#475569", "middle", 0)
	}
	if l.Omitted > 0 || l.Invalid > 0 {
		p.Text(28, height-8, fmt.Sprintf("另有%d行未展开；%d条无效范围未显示。轴与间隔按所有有效范围计算。", l.Omitted, l.Invalid), 11, "#9A3412", "start", 0)
	}
	p.WriteString("</svg>")
	return p.String()
}
