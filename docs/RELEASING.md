# TSE TimePlot 发行说明

`cmd/tse-timeplot/VERSION` 定义程序版本。维护者更新版本时同步调整 README、界面版本、快速开始、更新记录、引用信息和 `RELEASE_NOTES.md`。发布标签使用 `vX.Y.Z`。

先运行公开测试和构建命令。需要 Go 1.23+、Node.js 18+、Python 3.10+。

```sh
python -B qa/check_public.py --output ci-output
python -B qa/release_assets.py --tag "v$(cat cmd/tse-timeplot/VERSION)" --output dist/release
```

构建命令在 `dist/release` 生成 Windows x64 便携版 ZIP 与 `SHA256SUMS.txt`。PowerShell 中可将标签参数写为 `"v$((Get-Content cmd/tse-timeplot/VERSION -Raw).Trim())"`。源码和便携版均嵌入经 SHA-256 校验的合成 CSV。使用固定种子重新生成模板的命令为 `python -B qa/generate_templates.py`。

推送匹配版本号的标签或手动运行 Release assets 工作流后，可从 Actions 下载发布附件。GitHub Release 使用相同标签，说明正文见 `RELEASE_NOTES.md`，附件为 Windows ZIP 和 SHA-256 校验文件。GitHub 会提供对应标签的源码归档。发布操作见 [GitHub Releases 文档](https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository)。

Windows 下可用 `Get-FileHash -Algorithm SHA256 <文件路径>` 计算下载文件的校验值，并与校验文件对照。发布包包含项目 MIT 许可证、Go 和其他第三方许可声明。
