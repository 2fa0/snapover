<p align="center">
  <img src="resources/app.png" alt="Snapover" width="96" height="96" />
</p>

<h1 align="center">Snapover</h1>

<p align="center">
  <strong>在 Mac 上 <code>⌘C</code>，在 Windows 上 <code>Ctrl+V</code>。</strong><br>
  文字、截图、文件，甚至整个文件夹。<br>
  局域网加密直连 · 无需账号 · 免费开源
</p>

<p align="center">
  <img src="docs/images/showcase_zh.png" alt="Snapover 主界面与快速粘贴" width="900" />
</p>

<p align="center">
  <a href="https://github.com/2fa0/snapover/releases/latest"><strong>下载 macOS 版</strong></a>&nbsp;&nbsp;·&nbsp;&nbsp;<a href="https://github.com/2fa0/snapover/releases/latest"><strong>下载 Windows 版</strong></a>&nbsp;&nbsp;·&nbsp;&nbsp;<a href="docs/media/snapover_promo_v5.mp4"><strong>观看演示视频</strong></a>&nbsp;&nbsp;·&nbsp;&nbsp;<a href="https://2fa0.github.io/snapover/"><strong>在线官网</strong></a>
</p>

<p align="center">
  <a href="https://2fa0.github.io/snapover/"><img src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-2fa0.github.io-2ea44f?style=flat-square" alt="官网" /></a>
  <a href="https://github.com/2fa0/snapover/releases"><img src="https://img.shields.io/github/v/release/2fa0/snapover?style=flat-square&color=blue" alt="Release" /></a>
  <img src="https://img.shields.io/badge/macOS%2013%2B-000000?style=flat-square&logo=apple" alt="macOS 13+" />
  <img src="https://img.shields.io/badge/Windows%2010%2F11-0078D4?style=flat-square&logo=windows" alt="Windows 10/11" />
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8.svg?style=flat-square&logo=go" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/license-Apache--2.0-green.svg?style=flat-square" alt="Apache-2.0 License" />
</p>

<p align="center">
  <strong>简体中文</strong> | <a href="README_en.md">English</a>
</p>

---

## 为什么需要 Snapover？

苹果的通用剪贴板只在自家设备之间生效。一旦桌上同时摆着 Mac 和 Windows，想在这边复制、去那边粘贴，系统就帮不上忙了。

于是每天都在绕弯路：传段文字或链接，得开聊天软件给自己发消息；截了张图，要先保存、发过去、再翻下载目录；导几个文件或目录，不是压缩打包就是等网盘同步。每多这一步，手头正在做的事就被打断一次。

Snapover 省掉的正是中间这些动作。两台电脑连上同一局域网、配对一次，之后就只剩最顺手的习惯：在这边复制，去那边粘贴。平时安静常驻菜单栏和系统托盘，关掉窗口也照常同步。

## 实际使用场景

- **跨电脑搬文件和整个文件夹**：在 Mac 的 Finder 里选中几个文件或整个目录按 `⌘C`，切到 Windows 资源管理器按 `Ctrl+V`，目录结构和空目录原样落地，不用压缩打包，也不用上传下载。
- **截图直接贴进另一台电脑的文档**：在 Windows 上截完图，回到 Mac 按 `⌘V` 就能直接粘进文档或聊天框，保留 PNG 透明通道，事后也不必清理下载目录。
- **链接、代码和临时片段随手粘**：在一边查资料、抄验证码或看终端报错，复制一下就能在另一边直接用，不再拿聊天软件当自己的中转站。

## 界面一览

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/images/screenshot_main1.png" alt="主窗口复制历史与双栏文本预览" /><br />
      <sub><strong>复制历史</strong> · 按日期分组，双栏预览长文本与行号</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/images/screenshot_txt_preview.png" alt="快捷粘贴与悬停预览" /><br />
      <sub><strong>快捷粘贴</strong> · <code>⌥⌘V</code> 全文搜索，悬停即预览、回车直接贴</sub>
    </td>
  </tr>
  <tr>
    <td align="center" width="50%">
      <img src="docs/images/screenshot_devices.png" alt="连接设备与互通拓扑" /><br />
      <sub><strong>连接设备</strong> · 局域网拓扑、Tailscale、LocalSend 与手机访问</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/images/screenshot_sendfile.png" alt="主动发送文件与文件夹" /><br />
      <sub><strong>发送文件</strong> · 拖拽直传大文件与整个文件夹，附带收发记录</sub>
    </td>
  </tr>
</table>

<details>
<summary><strong>查看更多界面截图（图片预览与紧凑快捷面板）</strong></summary>

<br>

<table>
  <tr>
    <td align="center" width="60%">
      <img src="docs/images/screenshot_main2.png" alt="主窗口图片缩略图与大图预览" /><br />
      <sub><strong>图片预览</strong> · 缩略图与原图双栏查看，支持独立窗口缩放与另存为</sub>
    </td>
    <td align="center" width="40%">
      <img src="docs/images/screenshot_cliphistory.png" alt="紧凑快捷历史面板" /><br />
      <sub><strong>紧凑快捷面板</strong> · 图标、色块与来源应用一目了然</sub>
    </td>
  </tr>
</table>

</details>

## 安装与配对

### 1. 两台电脑都装上

从 [Releases](https://github.com/2fa0/snapover/releases/latest) 下载对应的安装包：

- **macOS 13+**：Apple Silicon 用 `snapover-<版本>-arm64.dmg`，Intel 用 `snapover-<版本>-amd64.dmg`，打开后把 Snapover 拖进「应用程序」。
- **Windows 10/11 x64**：解压 `Snapover-<版本>-windows-x64.zip`，保留同目录文件并运行 `Snapover.exe`。在 exe 旁放一个空的 `portable.flag`，数据就会保存到同目录的 `data/` 文件夹。

<details>
<summary><strong>遇到系统安全拦截或发现不了设备？点此查看放行说明</strong></summary>

<br>

- **macOS**：使用固定自签名证书，尚未经过 Apple 公证。首次打开请右键 `Snapover.app` 选择「打开」，或执行 `xattr -cr /Applications/Snapover.app`。从早期 ad-hoc 版本升级到 `0.13.1` 后需重新授予一次「辅助功能」权限，之后使用同一证书更新即可保留。系统请求「本地网络」权限时请允许。
- **Windows**：尚未进行代码签名，SmartScreen 可能需要选择「更多信息 → 仍要运行」。防火墙需放行入站 TCP `47821`，自动发现还需要 UDP `5353`；配对前可在「连接设备」页一键添加防火墙规则。

</details>

### 2. 配对一次，以后自动连

1. 两台电脑接入同一局域网，分别打开「连接设备」并点击「添加设备」。
2. **只在一台电脑上**找到对方的名称，点击「配对」。列表为空时点「重新搜索」，或在「通过地址连接」里输入另一台电脑显示的「本机地址」，点「连接地址」。
3. 核对两边显示相同的**六位配对码**，然后在**两台电脑上分别确认**。

配对完成后，Snapover 会记住对方并自动重连；双方确认前不会同步任何内容。

### 3. 复制，切到另一台，粘贴

日常用法就这一步。Snapover 常驻菜单栏或系统托盘，关掉窗口也照常同步。

手动同步、网段选择、多设备与连接排查见[功能与行为细节](docs/features.md)。

## 剪贴板历史

平时复制过的内容都会留在本机历史里，按「置顶 / 今天 / 昨天 / 更早」分组。刚粘完一条又想用上一条，或者忘了刚才截的图放哪了，不必切回去重找一遍。

- 按 `⌥⌘V`（Windows 为 `Alt+V`）唤出快速历史，支持全文与来源应用筛选，回车直接贴进当前应用。
- 常用地址、模板或片段可以置顶并添加备注，前九项用 `⌘1`–`⌘9`（Windows 为 `Ctrl+1`–`Ctrl+9`）一键贴出。
- 图片和长文本自带悬停预览；点击「放大查看」可在独立无边框窗口里缩放和平移，图片也支持另存为本地文件。
- 默认保留 1000 条或 30 天，容量上限 2 GB，都在「设置 → 历史存储」里调整。

| 操作 | macOS | Windows |
| --- | --- | --- |
| 唤出复制历史 | `⌥⌘V` 或 `Cmd+Shift+V` | `Alt+V` |
| 手动模式下复制并同步 | `⌥⌘C` | `Ctrl+Alt+C` |
| 粘贴前九个置顶条目 | `⌘1`–`⌘9` | `Ctrl+1`–`Ctrl+9` |
| 只写入剪贴板，不直接粘贴 | `⌥Enter` | `Alt+Enter` |
| 置顶／取消置顶选中条目 | `⌘⇧P` | `Ctrl+Shift+P` |
| 删除选中条目 | `⌘⇧⌫` | `Ctrl+Shift+Backspace` |

所有快捷键都能在设置里改。macOS 的快捷粘贴需要在「系统设置 → 隐私与安全性 → 辅助功能」中授权。

## 隐私与安全

- **点对点加密直连**：设备之间通过 TLS 1.3 直接通信，不经过任何服务器。首次配对需两端核对六位码并分别确认，之后按保存的证书指纹校验；解除配对会立即撤销信任并断开连接。
- **自动跳过密码**：密码管理器标记为敏感的内容既不写入历史，也不会被发送。
- **一键隐私模式**：临时处理敏感信息时打开「隐私模式」，不记录本机复制，也不收不发；关掉之后从新的复制事件恢复，不补发期间被忽略的内容。
- **可控的发现可见性**：在「连接设备」页可将发现可见性切换为「所有人 / 仅已配对 / 关闭」，也可隐藏广播设备名。
- **数据只留在本机**：剪贴板数据、配对记录和历史都保存在本地（macOS 为 `~/Library/Application Support/Snapover`，Windows 为 `%AppData%\Snapover`）。没有遥测，不自动上传日志；日志不记录剪贴板正文、图片字节或私钥。
- 发现安全问题请参照 [SECURITY.md](SECURITY.md) 私下反馈，不要在公开场合披露细节。

## 更多高级功能

- **复制粘贴文件与文件夹**：Finder 或资源管理器里的多选文件和整个文件夹都能直接跨机粘贴，保留目录结构与空目录。整批默认上限 20 MB，可在「设置 → 剪贴板同步 → 大小限制」调整。
- **主动发送大文件与文件夹**：通过主窗口「发送文件」页拖拽、Finder「服务」或 Windows「发送到」，把文件或整个文件夹直接放进对方的接收目录，不改动当前剪贴板。支持多选、暂停、续传、断线重连和本地收发记录，不设应用层大小上限（CLI、LocalSend 与手机网页仅发送普通文件）。
- **按自己的习惯控制同步**：自动或手动同步、随时暂停、只同步文字、按应用排除或改成白名单、只忽略下一次复制，每项各有独立开关。
- **跨网络也能连**：两台电脑不在同一局域网时，接上 Tailscale 并在 Snapover 里开启，就能走加密点对点连接；默认仍只用物理网段发现和连接。
- **单机模式**：不需要跨机同步时，可以只保留本机历史和快速粘贴，不监听端口，也不广播设备。
- **与 LocalSend 互通**：在「设置 → 手机与互通 → LocalSend」开启「兼容 LocalSend」，就能在「连接设备」和「发送文件」页发现并选择附近的 LocalSend 设备；收到的文件进入接收文件夹。
- **手机扫码获取**：在复制历史或快速粘贴面板右键一条记录，选「手机扫码获取」。无需开启网页访问，只分享这一条，关闭二维码窗口或 5 分钟后失效。仅在可信局域网使用。
- **手机网页访问**：在「设置 → 手机与互通 → 手机访问」开启「网页访问」再扫码（多物理网段下可选择网卡），Android 和 iPhone 可在浏览器里搜索最近记录、预览图片、下载文件或文件夹 ZIP。设备页与发送页可直接选择已连接手机推送文件，开启接收权限后手机也能发送文字、照片和文件。网页使用明文 HTTP，仅在可信局域网开启。
- **其他设置**：自定义快捷键、独立浅色／深色配色方案、中英文界面、开机启动、自动更新；Windows 上还能在传输期间保持唤醒。

限制一览：

| 项目 | 默认值 | 说明 |
| --- | --- | --- |
| 文字 | 1 MB | 设置里可调 1–20 MB，按字节计算 |
| 图片 | 20 MB | 超过上限的图片只留在本机历史 |
| 复制粘贴的文件批次 | 20 MB | 可在设置里调整，不影响主动发送 |
| 历史 | 1000 条 / 30 天 / 2 GB | 超限先清理未置顶记录，置顶记录不会自动删除 |

已知限制：

- **远程桌面**：Windows RDP 会话请关闭剪贴板共享，否则 `rdpclip.exe` 可能在 Snapover 接收成功后覆盖内容。
- **图片格式**：以 PNG 传输，透明通道得以保留；Windows 上另提供一份 24 位位图给只认该格式的应用，在这些应用里粘贴会丢掉透明区域。
- **暂未内置**：公网发现与中继、富文本同步。

<details>
<summary><strong>和 Maccy / Ditto / LocalSend 有什么区别？</strong></summary>

<br>

Snapover 和这几个优秀的开源工具各有所长：只需要其中一样时，用对应的工具就够。

| 你的主要需求 | 更合适的选择 |
| :--- | :--- |
| 只在一台 Mac 上管理复制历史 | [Maccy](https://maccy.app) |
| 只在一台 Windows 上管理复制历史 | [Ditto](https://ditto-cp.sourceforge.io) |
| 偶尔在设备之间发文件 | [LocalSend](https://localsend.org) |
| **两台电脑摆在同一个桌面，文字、截图、文件、历史、终端高频来回走** | **Snapover** |

</details>

## 开发与构建

Snapover 的界面用 Go 和 [MyGo](https://github.com/egoist/mygo) 直接调用系统原生控件，没有嵌入式浏览器，也不是 Electron 套壳。

安装包里自带命令行工具 `snapover-cli`，直接复用桌面应用已经建立的配对与连接，不必二次配置。写脚本或把终端里的报错送去另一台电脑时直接调用即可：

```sh
snapover send file './报告.pdf' './截图.png'
snapover send text '你好'
snapover send image './截图.jpg'
cat ./error.log | snapover send text --stdin
```

文件进入对端的接收文件夹，文字和图片写进对端剪贴板。完整说明见[命令行指南](docs/cli.md)。

从源码运行需要 **Go 1.27.3+**（以 `go.mod` 为准），不需要 cgo：

```sh
git clone https://github.com/2fa0/snapover.git
cd snapover
go test ./...
go run ./cmd/snapover
```

源码直接运行不能自动更新；Finder「服务」等系统集成需要打包后的应用。打包与发布步骤见[构建与发布](docs/build.md)。

## 版权与致谢

原生界面、打包与自动更新这几层来自 [MyGo](https://github.com/egoist/mygo)，感谢 egoist 与所有为它提交过改动的人。

Snapover 以 [Apache License 2.0](LICENSE) 授权，版权归作者所有（© 2026 2fa0）。可以自由使用、修改和分发，包括商业用途，条件是保留版权与许可声明、随分发附带许可证全文，并遵守其中的专利与商标条款。随包分发的第三方组件遵循各自许可证，完整清单见 [THIRD_PARTY_NOTICES.txt](resources/THIRD_PARTY_NOTICES.txt)。

<p align="center">
  遇到 Bug 或有工作流改进的建议？欢迎 <a href="https://github.com/2fa0/snapover/issues">提交 Issue</a>。
</p>
