# 耗材色表来源

- 上游：[bambulab/BambuStudio](https://github.com/bambulab/BambuStudio)。Copyright Bambu Lab 及上游贡献者。
- 文件：`resources/profiles/BBL/filament/filaments_color_codes.json`。
- 获取日期：2026-10-31。
- 原始下载：[官方 raw 文件](https://raw.githubusercontent.com/bambulab/BambuStudio/master/resources/profiles/BBL/filament/filaments_color_codes.json)。master 会变动，以本包完整输入和哈希为准；没有冒称已固定到某个线上提交。
- 输入 SHA-256：`5af6c01befa0a3cd67b604869671ce05a1caf4df2bf473df644554ce98d559b4`。
- 本包原样保留于 `filaments_color_codes.json`，318个条目。许可见 `../licenses/BambuStudio-AGPL-3.0.txt`。

修改：只选 `fila_color_type=单色`、单个RGBA且有中文名的条目，提取系列ID、完整RGBA、中文名、材质系列；298行生成 `native/bambu_colors.json`。不修改名称，不混入私人AMS报文。派生数据遵循相同AGPLv3条款。

```powershell
python .\scripts\Generate-Colors.py --check
```

删除 `--check` 会从随包原始输入重建派生表；校验输入哈希，不在线自动更新。未知ID/色值回退色号，多色不按单色匹配。更新时需重新核对上游来源、许可、输入哈希和测试，不能只覆盖JSON。
