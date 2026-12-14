# CHRONO // 高精度网络对时 · 开售倒计时提醒（跨平台四端版）

> 合规辅助工具：提供毫秒级多源网络对时（UDP NTP / HTTP / 自定义源 / 系统时钟）、真置顶悬浮画中画与多级声光/语音/震动开售倒计时提醒，不自动操作或干预任何第三方购票页面。

![CHRONO 桌面端界面预览](docs/screenshot-desktop.png)

---

## 一、核心功能特性

| 模块 | 功能说明 |
| :--- | :--- |
| **多源高精度对时** | 支持 **自动择优（NTP → HTTP）**、阿里云 NTP、腾讯云 NTP、中国 NTP Pool、Windows NTP、HTTP 授时及系统时钟；支持用户**自定义添加任意 NTP 域名或目标网站 `https://` 地址**并持久化保存。 |
| **实时偏差 & 同步历史** | 基于 RFC 4330 四时间戳算法计算精确偏移与 RTT，每 120ms 动态刷新**本机实时偏差（ms）**；内置最近 8 条**对时历史记录**，支持网络恢复与切回前台自动重校。 |
| **精度切换 & 小数高亮** | 默认精确显示至 **10 毫秒（`0.01s`）**，一键切换 **`0.1s` / `0.01s` / `0.001s`**；支持青/暗红/翠绿/琥珀 4 种小数位高亮色与 **±20ms / ±100ms** 手动微调。 |
| **真置顶悬浮画中画** | **Windows / macOS**：基于浏览器原生 **Document Picture-in-Picture API** 弹出系统级始终置顶小窗；**Android**：支持原生 **PiP 画中画**，切去购票 App 自动缩成置顶纯数字浮窗。 |
| **多级零延迟提醒** | 在 **5 分钟 / 60 秒 / 30 秒 / 10 秒 / 5-4-3-2-1 / 0 秒** 自动触发 Web Audio 零延迟节拍音 + 中文语音播报 + 全屏紧急脉冲闪烁 + 手机震动；内置 **15 秒模拟演练** 与防息屏常亮。 |
| **多任务 & 局域网共享** | 支持保存多个开售场次并一键切换；桌面端运行时自动暴露局域网地址，同 Wi-Fi 手机浏览器打开即可共享桌面端的毫秒级 UDP NTP 对时。 |

---

## 二、技术架构说明

```text
countdown-timer/
├── index.html                  # 单文件零外部 CDN 前端（Stitch CHRONO 视觉体系 + 全部时钟/提醒逻辑）
├── manifest.json               # PWA 清单（支持移动端添加到主屏幕）
├── main.go / go.mod            # Windows & macOS 零依赖单文件服务端（go:embed 打包 + RFC 4330 UDP SNTP + HTTP 授时）
├── server.py / 启动对时工具.bat  # 可选 Python 零依赖本地对时脚本
├── android/                    # 原生 Android (Kotlin + WebView + UDP SNTP + 原生 PiP/TTS/震动/防息屏)
├── ios/                        # 原生 iOS (SwiftUI + WKWebView + 原生 AVSpeech/Haptics/防息屏 + XcodeGen)
└── .github/workflows/          # GitHub Actions 四端全自动云端构建流水线
```

### 关键精度保障机制
1. **RFC 4330 四时间戳 SNTP 校准**：客户端记录发送时刻 $T_1$ 与接收时刻 $T_4$，结合服务端接收时刻 $T_2$ 与发送时刻 $T_3$，通过 $\text{offset} = \frac{(T_2 - T_1) + (T_3 - T_4)}{2}$ 消除网络单程延迟；每个节点连续采样 2 次取最低 RTT 样本。
2. **单调时钟稳频（Monotonic Clock）**：完成网络对时后，前端以 `performance.now()` 作为单调递增时间源推算当前校准时间，避免本机系统时间跳变或漂移影响倒计时准确性。
3. **零外部依赖离线可用**：界面样式与 SVG 图标全部内联，无 Google Fonts / Tailwind CDN 阻断风险，桌面端和移动端离线打开均可毫秒级秒开。

---

## 三、四端获取与使用方式

本仓库配置了 GitHub Actions（[.github/workflows/build-all-platforms.yml](.github/workflows/build-all-platforms.yml)），每次推送代码或手动触发工作流后，可在仓库顶部 **Actions → 最新构建记录 → Artifacts** 直接下载四端安装包：

1. **Windows 版（`CHRONO-windows-amd64.exe`）**
   - 单文件绿色免安装（约 6.4 MB），双击即可以独立无地址栏应用窗口打开。
   - 点击顶部 **「置顶悬浮窗」** 即可弹出始终置顶的迷你倒计时浮窗。
2. **macOS 版（`CHRONO-macos-arm64` / `CHRONO-macos-amd64`）**
   - Apple Silicon（M 系列芯片）选 `arm64`，Intel Mac 选 `amd64`。
   - 首次运行在终端执行 `chmod +x CHRONO-macos-arm64 && ./CHRONO-macos-arm64`（如遇系统安全拦截，在「系统设置 → 隐私与安全性」点击仍要打开）。
3. **Android 版（`CHRONO-android.apk`）**
   - 下载解压后直接传到手机安装，支持手机直连 UDP 123 NTP、原生中文语音、震动、防息屏及切后台自动 **PiP 画中画置顶**。
4. **iOS 版（`CHRONO-ios-unsigned.ipa` 或 Safari PWA）**
   - **免签名最简方式**：电脑运行桌面版时，iPhone 同 Wi-Fi 用 Safari 打开局域网地址，点击「分享 → 添加到主屏幕」即可全屏使用。
   - **原生 App 侧载**：下载 `CHRONO-ios-unsigned.ipa`，使用 AltStore / SideStore / Sideloadly 等工具自签名安装到 iPhone。

---

## 四、GitHub About 信息参考

- **Description（简介）**：`高精度网络对时与开售倒计时提醒工具（Win/macOS/Android/iOS 四端支持 · NTP/HTTP/自定义多源对时 · 10ms精度 · 真置顶画中画 · 语音声光提醒）`
- **Topics（标签）**：`ntp` `countdown` `floating-clock` `millisecond` `time-sync` `windows` `macos` `android` `ios` `picture-in-picture`
