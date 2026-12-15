# TSE TimePlot

[English](#english) · [简体中文](#简体中文) · [Downloads / 下载](https://github.com/Deadline233/CalR-TSE-PhenoMaster/releases)

## English

Version 1.2.35. TSE TimePlot is an offline Windows application for two-group indirect calorimetry analysis using TSE PhenoMaster/LabMaster CSV or CalR Data. It provides time plots, box plots and model results, energy-balance quality control, and run alignment, cropping, and stitching.

### Quick start

1. Open [GitHub Releases](https://github.com/Deadline233/CalR-TSE-PhenoMaster/releases). Under Assets, download the Windows x64 ZIP, extract it, and run `TSE_TimePlot.exe`. The application opens in your browser and processes files locally. Use 中文/English in the top right to switch languages.
2. To try the app, click Load CSV template in Time plots. To use your own data, select the source date format, then import the file. For TSE exports, use Format 1 and include the unnormalized columns VO2(3), VCO2(3), H(3), and RER as needed.
3. Check animal groups and body mass. Set the analysis window, light/dark times, and intake format. Select your measures, click Update plots and analysis, and review the filters. Confirm changes if you want to export the cleaned CSV with its plot settings.
4. Open Box plots for comparisons or Quality Control for energy balance. These pages use the confirmed Time plots data by default. Under Data processing tools, use Combine runs, Crop runs, or Continuous runs to prepare source files before analysis.

In Box plots, choose multiple summary periods and leave them on the same figure to enable Spacing between periods. A single period uses a compact layout. In Time plots, open Advanced curve analysis to overlay individual curves and inspect the plotted data.

### Methods

Each animal contributes one unsmoothed mean per period. Mass-independent outcomes use one-way ANOVA. For mass-dependent outcomes, the analysis tests the group × body mass interaction, then uses a common-slope ANCOVA or retains the interaction in a GLM. Enter body mass for all included animals when using mass-adjusted models. Optional multiple-testing adjustments are documented in the app. See [CalR](https://calrapp.org/), [Mina et al. 2018](https://doi.org/10.1016/j.cmet.2018.06.019), and the [indirect calorimetry consensus guide](https://doi.org/10.1038/s42255-025-01360-4).

### Build from source

From the repository root, with Go 1.23 or later:

```bash
go run -mod=vendor ./cmd/tse-timeplot
go test -mod=vendor ./...
```

Build the Windows x64 portable package with `python -B qa/release_assets.py` (Python 3.10 or later). Run the full public checks with `python -B qa/check_public.py --output ci-output` (also requires Node.js 18 or later). See the [release guide](docs/RELEASING.md), [changelog](CHANGELOG.md), [citation metadata](CITATION.cff), and [license](LICENSE).

## 简体中文

版本 1.2.35。TSE TimePlot 是用于两组间接测热分析的 Windows 离线程序，支持 TSE PhenoMaster/LabMaster CSV 和 CalR Data。可绘制时间曲线和箱线图、进行组间模型比较与能量平衡检查，以及对齐、裁切与接续实验批次。

### 快速开始

1. 打开 [GitHub Releases](https://github.com/Deadline233/CalR-TSE-PhenoMaster/releases)。在 Assets 下下载 Windows x64 ZIP，解压后双击 `TSE_TimePlot.exe`。界面在浏览器中打开，文件在本机处理。右上角「中文/English」可切换语言。
2. 试用时，在「时间曲线」点击「载入 CSV 模板」。分析自己的数据时，先选择源日期格式，再导入文件。TSE 建议使用 Format 1，按需导出 VO2(3)、VCO2(3)、H(3) 和 RER 等未按体重归一化的列。
3. 核对动物分组和体重，设置分析时窗、开关灯时间与摄入量格式。选择指标，点击「更新图形与分析」并检查筛除结果。需要导出含绘图设置的清洗 CSV 时，先点击「修改完成」。
4. 进入「组间比较」或「质量控制」，默认使用时间曲线已确认的数据。需要先整理原始文件时，在「数据处理」中使用「批次整理」「时间裁切」或「实验接续」。

选择多个汇总时段并保持合图时，可调整「多栏比较间距」。单时段使用紧凑布局。在「时间曲线」展开「进阶曲线分析」，可叠加个体曲线并检查绘图数据。

### 分析方法

每只动物在每个时段贡献一个未平滑均值。与体重无关的指标使用单因素 ANOVA。对体重相关指标，先检验组别与体重的交互，再选择共同斜率 ANCOVA 或保留交互项的 GLM。使用体重调整模型时，请为全部纳入动物填写体重。界面中提供可选的多重检验校正说明。参考 [CalR](https://calrapp.org/)、[Mina 等，2018](https://doi.org/10.1016/j.cmet.2018.06.019)和[间接测热共识指南](https://doi.org/10.1038/s42255-025-01360-4)。

### 从源码运行

安装 Go 1.23 或更新版本，在仓库根目录运行：

```bash
go run -mod=vendor ./cmd/tse-timeplot
go test -mod=vendor ./...
```

使用 `python -B qa/release_assets.py` 构建 Windows x64 便携包（需要 Python 3.10 或更新版本）。使用 `python -B qa/check_public.py --output ci-output` 运行完整公开测试（另需 Node.js 18 或更新版本）。参见[发布说明](docs/RELEASING.md)、[更新记录](CHANGELOG.md)、[引用信息](CITATION.cff)和[许可证](LICENSE)。
