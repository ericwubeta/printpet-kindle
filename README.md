# PrintPet Kindle

[English](README.en.md) · [中英文安装指南](docs/快速开始.md) · [更新日志](CHANGELOG.md)

用 Kindle 墨水屏查看拓竹打印进度和 AMS。0.7.0-rc1 新增 Spirit 模式 **800×600 横屏布局**与**竖屏 / 横屏(左充) / 横屏(右充)** 自由切换，方便老 Kindle 侧插充电线常亮摆放；保留同账号最多八台多机总览（每页四台）、单台详情与实时状态。

**安装前须完成 Kindle 越狱，并确认书库能启动第三方程序。** 实测组合为 Kindle KT3（2016 年第八代入门款）和固件 5.16.2.1.1。Core 是简洁信息屏，Spirit 可导入自己的角色，随包提供一个无语音的大肥鱼示例。只看日期和天气时可跳过拓竹登录。

[官网下载](https://printpet.684159.xyz/kindle#install) · [GitHub Releases](https://github.com/ericwubeta/printpet-kindle/releases) · [拓竹登录与换机](docs/拓竹.md)

## 构建

在 Windows 的 PowerShell 运行 `.\scripts\Build.ps1`。需要 Go 1.24 或更新版本。Python 3 用于源文件审计和耗材色表维护。

## 验证与许可

一台 KT3（固件 5.16.2.1.1）本机 Spirit 环境已完成 0.7.0-rc1 横屏显示、设置页方向切换、触摸交互、打印状态与退出实测；此前同机已验证多机总览、首台详情、返回和退出。八台订阅与分页覆盖模拟测试，公开包全新安装通过主机和模拟安装检查，在另一台 Kindle 上全新实机安装待验证。 [验证记录](VALIDATION.md)

源码采用 AGPL-3.0-only。对应源码随完整安装包分发。大肥鱼图片另有来源声明。 [许可](LICENSE) · [第三方声明](THIRD_PARTY_NOTICES.md)
