# TSE TimePlot

TSE TimePlot 是用于小鼠间接测热的离线分析程序。它读取 TSE PhenoMaster / LabMaster CSV 或 CalR Data，整理 Run、绘制两组实验的代谢曲线和箱线图，并利用逐时体重、摄食与耗能做质量检查。Windows 64 位便携版在默认浏览器打开本机界面，日常分析无需安装 Go、R 或 Python。程序由 Go 和原生 HTML/CSS/JavaScript 实现，统计方法参考 CalR 及间接测热共识。

版本 1.2.34 · [快速开始](QUICKSTART_中文.txt) · [方法与引用](#方法与引用) · [源码构建](#源码构建) · [参与开发](CONTRIBUTING.md) · [更新记录](CHANGELOG.md)

## 快速开始

1. 解压 Windows x64 便携包，运行 `TSE_TimePlot.exe`。程序在本机 `127.0.0.1` 提供界面，关闭最后一个应用页面后约 5 秒退出。
2. 在 Time plots 先选择源日期格式，再导入数据。也可以载入内置演示熟悉全流程，或先在 Data processing tools 整理实验批次。
3. 核对动物编号、分组、静态体重、开关灯、分析时段和饮食饮水输入类型。选择要绘制的指标及筛除规则，点击“修改完成”。
4. 在 Time plots 导出修改后 CSV 与矢量图。进入 Box plots 或 Quality Control，使用同一份经核验的筛除数据。两个页面均提供临时结果 CSV 的另存为入口。

所有导出均会打开“另存为”窗口，可修改文件名和位置。优先使用浏览器提供的文件保存窗口。Windows 便携版在浏览器无法打开此窗口时使用系统“另存为”。


## CSV 模板

- Time plots 提供 48 小时模板。点击「载入 CSV 模板」即可绘图，点击「导出 CSV 模板」可保存同一份文件。手动导入时选择年 / 月 / 日（YMD）。
- 批次整理分别导出批次 1 和批次 2 的 CSV，指定为第 1 和第 2 个 Run 后读取。
- 时间裁切上传单份模板。可在样例开始后的 1–25 小时范围内练习自定义裁切。
- 实验接续分别导出首段和次段 CSV，并按此顺序导入。两份文件沿用同一组样例动物编号及 BOX，中间间隔 30 分钟。预览前勾选动物身份核对项。

对应的「导出空白模板」按钮保存仅含动物表头、测量表头、单位和导入格式设置的 CSV。填写动物信息和逐条测量记录后即可导入。所有模板的食水数据均为每间隔增量。公开源码和 Windows 便携版使用同一套由程序生成的合成示例。

## 完整功能

| 页面 | 操作及输出 |
| --- | --- |
| Time plots | VO₂、VCO₂、RER、Heat/EE、进食、饮水可同时出图。支持分箱、1–12 点滚动平均、明暗期标记、组均值/SEM、最多 8 只动物的个体曲线、按 A/B 组一键选择个体及自定义 RGB/HEX 配色。支持自定义时间窗口、标题、轴、字体、线宽、画布。个体模式可报告断段、缺失时长及 RER 波动和日间超界。可导出每图 SVG/PDF、样本分析 CSV、逐条结果 CSV 和完整分析 ZIP。 |
| Box plots | 对六项指标分别做两组比较。支持整个时窗汇总、逐 24 小时比较、全时段及明/暗期、每鼠观测均值散点和箱线。横纵刻度独立设置，默认外向。全部线条使用同一线宽。组均值标识默认用同组配色的菱形，可分别改用调色盘或 HEX 修改两组标识颜色。差异文字可选星号或四位小数 P 值，比较线可放在统一顶端或贴近数据。多时段可在一张图内紧凑排列，也可按时段拆图。可单张或按指标批量导出 SVG/PDF，也可将已生成的全部图形一键保存到所选目录。另支持动物均值、组汇总、统计和逐条读数 CSV。 |
| Quality Control | 输入饲料可代谢能（kcal/g），支持每鼠覆盖设置。使用仪器逐时体重或同一时窗手工体重变化，产生能量平衡 × 体重变化散点、单鼠体重轨迹和累计能量图。提供有效共同覆盖率、最大积分间隔及端点选择，散点标注动物编号和组名。导出 SVG/PDF、汇总及区间 CSV、参数表和完整 ZIP。 |
| Combine runs | 合并不同动物的两批数据，每批独立设置日期和摄入解释。可使用最大重叠或自定义窗口，预览原始和对齐范围；超过共同窗至少 24 小时的长 Run 要明确源日期。后批 BOX 号码接续前批，表头和主表同步。Split 模式可将一个 Run 按多个时间段拆开。 |
| Crop runs | 可多次分批追加导入，或明确替换，最多 32 个原始 Run。显示每个 Run 的起止、跨度、采样间隔及相邻 Run 的间隔/重叠。支持多 Run 最大重叠或逐 Run 自定义窗口。自定义时从开始、结束、时长中填写两项，第三项自动计算；单 Run 仅提供自定义。支持范围预览、逐 Run CSV、说明包和应用至 Time plots。 |
| Continuous runs | 将同一批动物在相同笼位的两段连续实验接成一个 Run。检查时间顺序、重叠、BOX 和动物编号，并要求用户核对动物身份。间隔 ≤60 分钟时保留两个 Run 的原始时间。间隔 >60 分钟时，第二段须严格超过 24 小时，按第二段第一次出现首段结束的钟表时刻裁切和平移续接。按当前分箱在续接空档中添加空白断点，支持范围预览、逐笼核查、CSV、TXT 和说明包。 |

数据处理导出支持 DMY、MDY、YMD 及独立的进食/饮水累计或间隔增量，默认 DMY 与间隔增量。`Source.DateTime`、`Source.Subject` 和 `Source.Run` 保留实测记录的来源。Continuous CSV 按 BOX 数值升序排列，同一 BOX 内按时间升序。

### 查看续接间隔和字段含义

在 Continuous runs 选择首段和后续 Run 后，左侧“两段间隔”显示第二段第一条记录与首段最后一条记录之间的时差。页面按 Time plots 当前分箱时长折算相隔的采样间隔数。例如原始间隔 30 分钟，当前分箱 3 分钟，显示 10 次。非整倍数保留小数，最多显示四位小数。可在 Time plots 调整分箱。预览中的新增空白断点数按每个 BOX 的续接后时间轴计算。

点“核查并预览续接”后，原始两段范围图用紫色括线标出原始间隔，显示时长和两个端点，精确到秒。导出按钮下方“连续 CSV 字段含义”可查阅续接说明、动物表及逐条记录表。`Continuous.Interrupt` 是唯一的断点字段。`TRUE` 表示空白断点，仅填写日期、时间、BOX 和该标记。`FALSE` 表示实测行。分箱为 5 分钟时，如果同一 BOX 的两段分别在 08:25 结束、08:35 开始，仅补 08:30 一行，测量值留空。应用到 Time plots 时同样保留空白断点。

## 界面文字管理

点击右上角“界面文字”进入原位编辑。点击原页面的标题、按钮、说明文字或控件，在旁边的小窗修改并应用到草稿。修改立即在原位置预览，仅作用于选中的位置。一个控件有多个文字项时，可选择要改的文字、选项或占位提示。按住 Alt 点击导航可切页。Esc 可关闭当前编辑窗或结束原位编辑。

右上角“搜索与修改”可按关键词和页面筛选，也可直接从原位工具条打开。搜索原文、修改稿或页面名后，选择一个条目并修改。原位条目可在搜索页继续修改。要统一改同页或跨页同一原文，可在搜索页选择对应范围或新增规则。原位规则优先，其次是当前页面规则，再次是跨页面规则。

动态消息可在搜索页使用 `{1}`、`{2}` 等占位符，例如把原文 `已读取 {1}，共 {2} 行` 改成 `{1} 导入完成（{2} 行）`。每个占位符应使用不同编号，相邻占位符需用固定文字隔开。原位编辑适用于点选时显示的原文，变化值可用搜索中的动态模板统一处理。

点击“应用并保存”后，下次启动仍会应用。两个入口共用草稿、撤销及保存。搜索页提供预览、导入导出 JSON、恢复单条或全部默认值。原有文字配置可继续使用。Windows 默认保存于 `%APPDATA%/TSETimePlot/interface-text.json`。开发或便携使用时可用 `-interface-text-file` 指定其他配置。Ctrl+Alt+T 可打开原位编辑。

界面文字修改会作用于界面显示，包括 SVG 图形预览、提示及占位文字。原始数据值、分析规则和导出的 CSV/SVG/PDF 由对应的分析与绘图设置决定。浏览器及操作系统的原生文件窗口使用系统文字。

## 输入、筛除与复现

| 项目 | 支持范围 |
| --- | --- |
| TSE 输入 | 含 `Date`、`Time`、动物号、`BOX`、指标及可选体重的 TSE 文本导出。支持逗号、分号或制表符，以及 UTF‑8、UTF‑16、Windows‑1252。请保留原单位行，尤其是 VO₂、VCO₂、Heat、摄入及体重。 |
| CalR 输入 | CSV 或 `.CalR` 文本 Data 文件，含 `Date.Time`、`subject.id`、可选 `subject.mass`、`cage` 与指标列。如手头是 CalR Session，请从 CalR 另外导出 Data 文件。 |
| 日期和摄入量 | Time plots 导入前明确选 DMY、MDY 或 YMD。数据处理页按文件核对。累计摄入先转换成间隔增量，再筛除或裁切。原始输入的行级副本可随分析包保留。 |
| 筛除和缺失 | RER 范围筛除与按组和明暗期的 ±3SD 均为可选。启用范围筛除时，RER 低于 0.5 或高于 1.3 的同一动物同一时点整行被剔除。启用 ±3SD 时，按组别和明暗期计算每项指标的阈值，任一受检指标越界也整行剔除。原始缺测本身不触发筛除。Time plots 的分箱、滚动和显示补点用于绘图。Box/QC 默认使用相同时窗和筛除快照。使用未剔除数据需在各页手动勾选。 |
| 导出和恢复 | 点击“修改完成”再导出逐条 CSV。文件保存组名、`Group.Code`、时间窗、分箱、摄入解释、开关灯和绘图设置。不纳入组写为 `Non` / `2`。重新导入时选择 DMY，可恢复已保存的设置及来源时间。绘图设置行可带尾部空白列。可识别大小写布尔值，并核对按分钟显示的设置时间；分析时间参考仍保留到秒。导入后点击“更新图形与分析”可重绘。要对旧版已筛除数据应用新版规则，请从原始文件重新分析。 |

质量检查的能量平衡按各动物的共同可用时段计算。摄食乘饲料可代谢热量，耗能对真实时间间隔做梯形积分。散点覆盖率限制用于图形显示，表格保留各动物的相应结果。QC 输出用于诊断。

### 数据与图形文件

程序在本机读取输入并渲染。完整分析 ZIP 可以包含原始 `input/`、分组、体重、动物编号、结果与设置。SVG 元数据可能保存动物分配和绘图配置。上传公开仓库、Issue、论文补充材料前检查导出内容。

图形直接由 Go 读取数据、计算坐标并写出 SVG 路径、矢量文字和 PDF。审计覆盖 Time plots、Box plots、QC 和 Run 范围图，检查 SVG 内容、PDF 文字、字体、文档属性及 XMP。检查的输出中未见程序加入的 AI 水印或生成标签。PDF 的 `Producer` 显示 FPDF，SVG 可包含复现绘图所需的设置。程序继续使用 Go 绘图。审计的方法和可复现命令见 [绘图来源审计](PLOT_PROVENANCE.md)。

## 方法与引用

Box plots 以每只动物在时段内的有效读数均值为观测单位。RER、动物体温、跑轮距离或转数、身体活动量用两组单因素 ANOVA。VO₂、VCO₂、EE/Heat、进食、饮水纳入体重协变量，先检验组别 × 体重交互，交互 P < 0.05 时保留交互模型，其余采用 ANCOVA。参考体重为该指标、时窗及时段纳入动物的合并平均体重；箱体和散点显示观测均值，模型 P 和调整后组间差异在参考体重处计算。诊断基于残差，体重依赖指标无需先做除以体重的归一化。

默认报告模型 P，BH、BY、Holm 可按预先定义的比较家族选用。逐日图是各时段内两组比较；若需要批次协变量、纵向或交叉设计模型，请另用适合该实验设计的分析。TSE TimePlot 是独立实现，引用 CalR 说明方法来源。发表时请记录程序版本、数据筛除规则、摄入解释、时间窗、模型和实际用到的校正。程序的机器可读引用见 [CITATION.cff](CITATION.cff)。

差异线选择「贴近数据」时，取该时段两组中最高的单鼠均值，在其上方留出绘图间距。多时段拆图沿用同一指标的纵轴范围和原比较家族。批量另存在所选目录中创建 `BoxPlots-…` 子文件夹，每张图以指标、测试日和时段命名。逐日页面的显示筛选只控制预览，批量操作覆盖本次已生成的相应图形。[rstatix 差异标注位置说明](https://rpkgs.datanovia.com/rstatix/reference/get_pvalue_position.html) · [ggstatsplot 论文](https://doi.org/10.21105/joss.03167)

1. Mina AI, LeClair RA, LeClair KB, Cohen DE, Lantier L, Banks AS. CalR: A Web-Based Analysis Tool for Indirect Calorimetry Experiments. *Cell Metabolism*. 2018;28(4):656–666.e1. [DOI 10.1016/j.cmet.2018.06.019](https://doi.org/10.1016/j.cmet.2018.06.019) · [全文](https://pmc.ncbi.nlm.nih.gov/articles/PMC6170709/)
2. Banks AS, Allison DB, Alquier T, et al. A consensus guide to preclinical indirect calorimetry experiments. *Nature Metabolism*. 2025;7:1765–1780. [DOI 10.1038/s42255-025-01360-4](https://doi.org/10.1038/s42255-025-01360-4)
3. Banks Lab 的 CalR 工具及使用资料。[CalR 官网](https://calrapp.org/) · [教程与示例入口](https://calrapp.org/tutorials.html) · [故障排查](https://calrapp.org/troubleshooting.html) · [Combine Runs](https://calrapp.org/templates/CalR_Combine_Runs_2/)

## 源码构建

源码根目录是包含 `go.mod` 的目录。Go 1.23 或以上可用本仓库的 `vendor/` 离线构建依赖。界面和备用字体都嵌入可执行文件。

```sh
go run -mod=vendor .
go build -mod=vendor -trimpath -o tse-timeplot .
```

`-no-browser` 选项在终端打印本地地址并跳过自动打开浏览器。`-version` 打印版本。`-render-demo` 可载入同一份 Time plots CSV 模板并导出分析示例。

```sh
go run -mod=vendor . -render-demo ./dist/demo
sh build.sh
```

`sh build.sh` 在 Linux/macOS 上生成 `dist/TSE_TimePlot.exe`。Windows PowerShell 对应命令为 `./build_windows.ps1`。公开回归需要 Node.js 18+ 和 Python 3.10+。

```sh
python -B qa/check_public.py --output ci-output
```

源码包按仓库根目录整理。Windows 便携包包含可执行文件、使用说明和许可证。发布版本、构建校验和 Release 附件见 [发行说明](RELEASING.md)。

## 许可证

项目自有源码以 [MIT](LICENSE) 发布。供应商名称用于标识输入格式。第三方依赖、字体及 Go 运行时的许可证见 [第三方声明](THIRD_PARTY_NOTICES.txt)。

## English summary

TSE TimePlot is an offline, two-group indirect calorimetry desktop utility for TSE exports and CalR Data. It provides six-metric time and box plots, energy-balance QC, and Combine, Split, Crop and Continuous Run tools. Windows users can launch the portable executable. Developers can build from the source root using Go 1.23 or newer and run `python -B qa/check_public.py --output ci-output`. The source archive is structured for GitHub with a public CI workflow and synthetic regression inputs. See [CITATION.cff](CITATION.cff) for citation metadata and the methods section above for the CalR paper and consensus guide.
