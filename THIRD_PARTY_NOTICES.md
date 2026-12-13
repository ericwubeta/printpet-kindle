# 第三方来源与许可

发布材料版本 0.7.0-rc1。本组合源码采用 AGPL-3.0-only；新增源码/文档按同一许可提供，以下上游声明继续保留，不改变原权利归属。角色 PNG 保留独立来源声明。下载与发布状态以 [PrintPet Kindle 页面](https://printpet.684159.xyz/kindle.html#install) 为准。

| 项目 | 使用方式 | 处理 |
|---|---|---|
| [BambuStudio](https://github.com/bambulab/BambuStudio) | 原始耗材色表与298条单色派生表 | 遵循上游AGPLv3，完整原输入、转换工具、许可证与来源哈希随源码保留 |
| [AI Passport monitor](https://github.com/ericwubeta/ai-passport-bambu-monitor) | MQTT只读状态流程参考/改编 | 保留FoloToy和EricWU的MIT全文、文件注释；不复制原ESP32固件 |
| [Go](https://go.dev/LICENSE) 与 `golang.org/x/{image,text}` | 标准库、纯 Go TrueType 渲染、静态编译、内嵌时区数据 | 安装包附 Go BSD 许可、`native/vendor` 对应源码与构建脚本；不分发工具链 |
| [FBInk](https://github.com/NiLuJe/FBInk/blob/master/LICENSE) | 设备已有命令行工具，GPLv3 | 不链接/复制或分发二进制；来源指向官方，由用户按当前环境安装 |
| 设备已有的 KPM 或 Scriptlet 环境 | 从书库启动项目应用 | 各组件保留原许可，按用户已有安装使用 |
| Kindle系统字体/固件 | 调用设备现有资源 | 不复制字体、固件或系统镜像；不主张再分发权限 |
| [Open-Meteo](https://open-meteo.com/en/licence) | API数据，CC BY 4.0 | 界面、README保留来源、许可链接；免费托管API非商业限制与代码许可分开 |
| 设备已有 GStreamer／LIPC／蓝牙服务 | 独立进程和系统 API 调用 | 不复制、链接或分发系统二进制、库、脚本及固件资源 |
| [大肥鱼示例](examples/demo-pack/README.md) | 已确认冻结基线的 AI 辅助角色改编立绘 | 保留来源与父文件 SHA；AGPL 不重新授权角色、原参考或第三方身份权利，不附独立商业素材许可 |

BambuStudio色表未发现文件单独许可说明，本审阅包按仓库AGPLv3处理，而非假定数据可任意再许可；完整保留上游授权文本。精确输入与变更见 [色表来源](third_party/bambustudio/README.md)。如权利人提供更具体的文件许可，需据此更新。项目名、产品名和商标仅用于说明兼容性，不代表合作或背书。

公开源码时保留本声明与许可证。编译包一起提供对应源码、构建/安装脚本及第三方声明，不能只发一个可执行文件。原生 FIFO 路径不依赖 KinAMP／FAAD，本公开包不包含二者二进制，仅附选定大肥鱼静态示例，不含其他角色或克隆语音。兼容代码检测到用户另装播放器时，其许可和来源由相应安装另行保留。再分发其他工具或字体前另行核对其许可，不能用本项目LICENSE覆盖。

包含的许可全文：

- `LICENSE`：GNU AGPL v3。
- `third_party/licenses/BambuStudio-AGPL-3.0.txt`：上游仓库许可原文。
- `third_party/licenses/AI-Passport-MIT.txt`：FoloToy / EricWU MIT声明。
- `third_party/licenses/Go-BSD.txt`：验证所用Go工具链的标准库BSD声明（Go Authors）。

本说明是本次工程交付采用的许可处理方案，不代表第三方为本项目提供额外授权。
