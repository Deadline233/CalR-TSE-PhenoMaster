package main

import (
	"fmt"
	"math"
	"time"
)

// Two independent inputs determine a closed crop window. Older Start/End
// requests remain valid. A supplied third input must agree, never win silently.
func normalizeCropWindow(v RunWindowChoice) (RunWindowChoice, error) {
	basis := v.Basis
	if basis == "" {
		switch {
		case v.Start != "" && v.End != "":
			basis = "start_end"
		case v.Start != "" && v.DurationHours != nil:
			basis = "start_duration"
		case v.End != "" && v.DurationHours != nil:
			basis = "end_duration"
		default:
			return v, fmt.Errorf("起始时间、结束时间、测试时长请至少填写两项")
		}
	}
	var start, end time.Time
	var err error
	if v.DurationHours != nil && (!finite(*v.DurationHours) || *v.DurationHours <= 0 || *v.DurationHours > 876000) {
		return v, fmt.Errorf("裁切时长须为有限正数（小时）")
	}
	switch basis {
	case "start_end":
		start, err = mergeDateTime(v.Start)
		if err == nil {
			end, err = mergeDateTime(v.End)
		}
	case "start_duration":
		if v.DurationHours == nil {
			return v, fmt.Errorf("请填写起始时间和测试时长")
		}
		start, err = mergeDateTime(v.Start)
		end = start.Add(time.Duration(math.Round(*v.DurationHours*3600)) * time.Second)
	case "end_duration":
		if v.DurationHours == nil {
			return v, fmt.Errorf("请填写结束时间和测试时长")
		}
		end, err = mergeDateTime(v.End)
		start = end.Add(-time.Duration(math.Round(*v.DurationHours*3600)) * time.Second)
	default:
		return v, fmt.Errorf("自定义裁切填写方式无效")
	}
	if err != nil {
		return v, fmt.Errorf("请填写完整有效的裁切日期时间")
	}
	if !end.After(start) {
		return v, fmt.Errorf("裁切结束时间必须晚于开始时间")
	}
	if basis == "start_end" && v.DurationHours != nil && math.Abs(end.Sub(start).Hours()-*v.DurationHours) > 1./3600000 {
		return v, fmt.Errorf("三项裁切数据不一致：结束减起始必须等于测试时长")
	}
	// Milliseconds are not representable in the date-time controls or TSE CSV.
	if start.Nanosecond() != 0 || end.Nanosecond() != 0 {
		return v, fmt.Errorf("裁切时间须精确到整秒，请调整时长")
	}
	hours := end.Sub(start).Hours()
	v.Start, v.End, v.Basis, v.DurationHours, v.Confirmed = stamp(start), stamp(end), basis, &hours, true
	return v, nil
}
