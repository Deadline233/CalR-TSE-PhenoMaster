package main

import "fmt"

type CSVExportFormat struct{ DateOrder, FeedMode, DrinkMode string }

func defaultCSVExportFormat() CSVExportFormat {
	return CSVExportFormat{DateOrder: "DMY", FeedMode: "interval", DrinkMode: "interval"}
}
func normalizeCSVExportFormat(f CSVExportFormat) (CSVExportFormat, error) {
	if f.DateOrder == "" {
		f.DateOrder = "DMY"
	}
	if f.FeedMode == "" {
		f.FeedMode = "interval"
	}
	if f.DrinkMode == "" {
		f.DrinkMode = "interval"
	}
	if f.DateOrder != "DMY" && f.DateOrder != "MDY" && f.DateOrder != "YMD" {
		return f, fmt.Errorf("导出日期请选择DMY、MDY或YMD")
	}
	for _, mode := range []string{f.FeedMode, f.DrinkMode} {
		if mode != "interval" && mode != "cumulative" {
			return f, fmt.Errorf("导出进食/饮水请选择每间隔增量或累计值")
		}
	}
	return f, nil
}
func processingExportFormat(c RunToolsConfig) CSVExportFormat {
	return CSVExportFormat{DateOrder: c.ExportDateOrder, FeedMode: c.ExportFeedMode, DrinkMode: c.ExportDrinkMode}
}
func preparedCSVExport(d *Dataset, inputMode string, f CSVExportFormat) ([]byte, error) {
	f, e := normalizeCSVExportFormat(f)
	if e != nil {
		return nil, e
	}
	return preparedCSVGroupsFormat(d, inputMode, nil, &f), nil
}
func exportDateLayout(order string) string {
	switch order {
	case "MDY":
		return "01/02/2006"
	case "YMD":
		return "2006-01-02"
	default:
		return "02/01/2006"
	}
}
func exportFormatDescription(c RunToolsConfig) string {
	f, _ := normalizeCSVExportFormat(processingExportFormat(c))
	name := func(mode string) string {
		if mode == "cumulative" {
			return "累计值（已知增量从0累加）"
		}
		return "每间隔增量"
	}
	text := fmt.Sprintf("导出日期格式：%s；进食：%s；饮水：%s。\n", f.DateOrder, name(f.FeedMode), name(f.DrinkMode))
	text += "导出设置只改变CSV日期表示和摄入表示，不改变范围、动物、BOX或应用到Time plots的数据。Source.DateTime继续使用无歧义的年-月-日来源时间。\n"
	if f.FeedMode == "cumulative" || f.DrinkMode == "cumulative" {
		text += "累计列按每只动物、每个源Run累计当前结果中的已知间隔值；缺失位置仍为空，不推算缺失摄入。Export.Feed.Interval/Export.Drink.Interval保留对应间隔值，供本程序重导入时保留首条和缺失后的有效增量。原仪器绝对计数器保留在input原文件副本。\n"
	}
	text += fmt.Sprintf("重新导入：日期选择%s，源进食/饮水优先按文件设置自动读取；若手动指定，则须与各通道的导出类型一致。\n", f.DateOrder)
	return text
}

// A generated cumulative file retains a finite companion increment or an
// explicit missing value. This prevents first-point loss and double differencing.
func intervalRecordValues(r Record, modes map[string]map[string]string, previous map[string]map[string]float64) map[string]float64 {
	values := copyValues(r.Values)
	key := r.Subject + "\x00" + r.Run
	if previous[key] == nil {
		previous[key] = map[string]float64{}
	}
	for _, channel := range []string{"feed", "drink"} {
		if modes[r.Run][channel] != "cumulative" {
			continue
		}
		if increment, declared := r.IntakeIntervals[channel]; declared {
			if increment == nil {
				delete(values, channel)
			} else {
				values[channel] = *increment
			}
			continue
		}
		if value, ok := values[channel]; ok {
			before, exists := previous[key][channel]
			previous[key][channel] = value
			if !exists || value < before {
				delete(values, channel)
			} else {
				values[channel] = value - before
			}
		}
	}
	return values
}
