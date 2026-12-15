//go:build !windows

package main

import "fmt"

func nativeCSVSavePath(english bool) (string, error) {
	return nativeExportSavePath("Time_plots_cleaned.csv", english)
}

func nativeExportSavePath(string, bool) (string, error) {
	return "", fmt.Errorf("此系统无法打开原生另存为窗口，请使用支持文件另存为的Edge或Chrome")
}

func nativeExportDirectory(english bool) (string, error) {
	return "", fmt.Errorf("此浏览器无法选择保存目录，请使用支持目录选择的 Edge 或 Chrome")
}
