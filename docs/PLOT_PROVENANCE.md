# 绘图来源审计

本程序以 Go 绘图。`render.go` 实现时间序列共用的 SVG/PDF 绘图与矢量绘图接口，`boxplots.go` 绘制箱线图，`mass_regression.go` 使用逐鼠观测和统计模型系数绘制总质量回归图，`qc_render.go` 绘制 QC 散点，QC 单鼠轨迹复用时间序列绘图，`run_timeline.go` 绘制各 Run 工具的范围图。PDF 使用 `go-pdf/fpdf`，默认生产者为 `FPDF 1.7`。字体根据操作系统及用户选择，随系统字体可用性变化；程序内置 Noto Sans SC 系备用字体。

在 1.2.17 的合成测试输出中，审计逐项检查 SVG 可见文字、XML 元数据、属性及注释，和 PDF 文字、文档属性、XMP、链接、注释、对象字典及字体名。覆盖六指标时间图、六指标汇总和逐日箱线图、QC 三种图、Combine/Split/Crop 以及短间隔和长间隔 Continuous 的范围图，兼查单独文件及 ZIP 内文件。受检图形为矢量图，未发现程序生成的 AI 标签或水印，因此继续使用现有 Go 绘图实现。用户填写的标题、组名及文件名会依功能进入标签或设置，审计使用合成输入。

## 复现

需安装 Go、Node、Python 及检查 PDF 用的 PyMuPDF。可在 Python 虚拟环境安装 PyMuPDF。

```sh
python -B qa/check_public.py --output ci-output
python -m pip install PyMuPDF
python -B qa/audit_plot_provenance.py ci-output
```

结果写入 `ci-output/plot_provenance_audit.json`。扫描不用于推断软件开发过程或识别任意外部图像的生成方式。CalR 的方法学参考与链接见 [README](../README.md)。
