# 参与 TSE TimePlot 开发

在提交问题前，用内置演示或合成数据检查是否能重现。报告程序版本、操作系统和浏览器、日期/摄入解释、分析参数、预期与实际结果。公开 Issue、PR 及附件只使用可以公开的数据，包含 `input/` 的分析 ZIP 和带动物编号的 SVG/CSV 也请先检查。

源码目录为含 `go.mod` 的目录。安装 Go 1.23 或以上、Node.js 18 或以上、Python 3.10 或以上，运行公开检查：

```sh
python -B qa/check_public.py --output ci-output
```

可单独运行 `go test -mod=vendor ./...`、`go vet -mod=vendor ./...` 和 `node qa/ui/box_significance_ui_test.js`。Go 改动运行 `gofmt`。涉及导入、筛除、对齐、统计或导出的修复，请用最小合成样例说明差异，并提供受影响的导出字段或检查结果。形状、轴、字体和标注的改动请同时查看 SVG 和 PDF。

公开检查与程序内置示例使用合成输入。发行前校验模板文件和版本信息，流程见 [发行说明](docs/RELEASING.md)。
