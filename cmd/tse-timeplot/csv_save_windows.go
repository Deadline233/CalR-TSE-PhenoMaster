package main

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unicode/utf16"
)

// Fallback for browsers without showSaveFilePicker. Only a local system Save
// dialog selects the target; the HTTP caller cannot submit an arbitrary path.
func nativeCSVSavePath(english bool) (string, error) {
	return nativeExportSavePath("Time_plots_cleaned.csv", english)
}

func nativeExportSavePath(name string, english bool) (string, error) {
	const script = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$d = New-Object System.Windows.Forms.SaveFileDialog
$d.Title = $env:TSE_TIMEPLOT_DIALOG_TITLE
$d.FileName = $env:TSE_TIMEPLOT_EXPORT_NAME
$ext = [IO.Path]::GetExtension($d.FileName)
$d.Filter = $ext.Substring(1).ToUpperInvariant() + ' (*' + $ext + ')|*' + $ext
$d.DefaultExt = $ext.Substring(1)
$d.AddExtension = $true
$d.OverwritePrompt = $true
$d.RestoreDirectory = $true
try { if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Write([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($d.FileName))) } } finally { $d.Dispose() }`
	title := "TSE TimePlot · 另存为"
	if english {
		title = "TSE TimePlot · Save as"
	}
	return runNativeSaveDialog(script, "TSE_TIMEPLOT_EXPORT_NAME="+name, "TSE_TIMEPLOT_DIALOG_TITLE="+title)
}

func nativeExportDirectory(english bool) (string, error) {
	const script = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$d = New-Object System.Windows.Forms.FolderBrowserDialog
$d.Description = $env:TSE_TIMEPLOT_DIALOG_TITLE
$d.ShowNewFolderButton = $true
try { if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Write([Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($d.SelectedPath))) } } finally { $d.Dispose() }`
	title := "选择 Box plots 图形的保存目录"
	if english {
		title = "Choose a folder for the box plots"
	}
	return runNativeSaveDialog(script, "TSE_TIMEPLOT_DIALOG_TITLE="+title)
}

func runNativeSaveDialog(script string, env ...string) (string, error) {
	wide := utf16.Encode([]rune(script))
	b := make([]byte, len(wide)*2)
	for i, v := range wide {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-EncodedCommand", base64.StdEncoding.EncodeToString(b))
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, e := cmd.Output()
	if e != nil {
		return "", fmt.Errorf("系统另存为窗口未能打开；请使用Edge或Chrome的另存为按钮：%w", e)
	}
	if strings.TrimSpace(string(out)) == "" {
		return "", nil
	}
	path, e := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if e != nil {
		return "", fmt.Errorf("无法读取系统另存为位置：%w", e)
	}
	return string(path), nil
}
