# MShell

MShell 是一个用 Go 编写的轻量桌面 SSH 客户端，目标是逐步实现类似 Xshell 的常用工作流。

## 当前功能

- SSH 会话的新建、编辑、复制、删除与本地持久化
- 启动后自动进入当前系统的本机 Shell（优先使用 `$SHELL`）
- 密码认证、OpenSSH 私钥认证（包括带密码的私钥）
- 首次连接时显示并确认服务器 SHA-256 指纹，后续连接检测指纹变化
- 交互式远程 Shell、命令发送、连接状态与主动断开
- SSH 终端支持 ZMODEM 文件传输：远程 `sz 文件名` 选择本地保存目录，远程 `rz` 选择本地文件上传；支持取消和传输进度
- 终端支持 ANSI 基本色、256 色和 RGB 真彩色的文字与背景显示
- 终端输出支持鼠标拖拽选取，通过 ⌘C / Ctrl+C 或右键菜单复制；未选中文字时 Ctrl+C 中断命令
- 新连接在当前聚焦的终端标签页打开；SSH 断开后保留终端，按回车在原标签页重新连接
- 会话配置文件权限设为 `0600`。保存的登录密码以加密形式写入配置，私钥口令仅用于当前连接

当前终端区域会清理常见 ANSI 控制序列，但还不是完整的 VT100/xterm 模拟器。`vim`、`top`、方向键补全等全屏交互将在后续版本实现。

## 运行

需要 Go 1.25（项目也通常可在较新的 Go 版本上运行）和 Fyne 所需的桌面编译环境。

```bash
go mod download
go run ./cmd/mshell
```

macOS 首次编译 Fyne 会花费一些时间。会话默认保存在：

```text
~/Library/Application Support/mshell/sessions.json
```

## 测试与构建

```bash
go test ./...
go build -o bin/mshell ./cmd/mshell
```

## 源码目录

| 目录 | 内容 |
| --- | --- |
| `cmd/mshell/` | 桌面应用入口 |
| `internal/` | 界面、终端、SSH 和会话配置 |
| `scripts/` | macOS 打包脚本及资源生成工具 |
| `third_party/trzsz-go/` | 项目使用的 trzsz-go 源码和本地补丁 |

## 打包成安装软件

### 1. macOS 应用程序与安装包（推荐一键打包）

项目内已内置原生自动化打包脚本，可自动提取高清应用图标并打包：

```bash
brew install lrzsz
./scripts/package_macos.sh
```

打包 Intel Mac 版本，使用专用脚本（固定为 `darwin/amd64`，支持在 Intel 或 M 系列 Mac 上运行）：

```bash
bash ./scripts/package_macos_intel.sh
```

需要已安装 Go 和 Xcode 命令行工具。Intel 打包脚本首次运行会自动下载、校验并编译 Intel 版 `sz/rz`，之后复用缓存，无需手动配置路径、安装 Intel Homebrew 或 Rosetta。图标与背景生成工具按本机架构运行。运行时会清理旧的 `dist/` 输出。

Intel 脚本生成的安装包名称带有 `Intel` 标识：`MShell-6.0.0-Intel.dmg`、`MShell-6.0.0-macOS-Intel.zip`。

macOS 安装包最低系统版本为 12.0（Go 1.25 的最低要求）；打包时会检查实际二进制的系统要求，避免新版 SDK 默认要求 macOS 26。

执行后会在 `dist/` 目录下生成：
- **`MShell.app`**：macOS 应用程序包，可直接双击运行或拖拽到 `/Applications` 文件夹；
- **`MShell-6.0.0.dmg`**：macOS 磁盘镜像安装包（双击打开后拖拽到 Applications 安装）；
- **`MShell-6.0.0-macOS.zip`**：可用于发布的 ZIP 压缩包。

### 2. 使用 Fyne 官方 CLI 打包

```bash
go install fyne.io/fyne/v2/cmd/fyne@latest
~/go/bin/fyne package -os darwin -src ./cmd/mshell -name MShell -appID com.mshell.client
```

### 3. 跨平台打包（Windows / Linux）

推荐使用 Fyne 官方跨平台工具 `fyne-cross`（基于 Docker 编译）：

```bash
go install github.com/fyne-io/fyne-cross@latest

# 打包 Windows (.exe)
fyne-cross windows -arch=amd64 ./cmd/mshell

# 打包 Linux
fyne-cross linux -arch=amd64 ./cmd/mshell
```

## 下一阶段建议

1. 接入真正的 xterm/VT100 终端组件，支持全屏程序和快捷键。
2. 增加多标签页、会话分组与自动重连。
3. 增加 SFTP 文件管理器、端口转发和代理跳板机。
4. 使用系统钥匙串安全保存密码。

## sz / rz 文件传输

在 SSH 会话里运行 `sz 文件名`，选择本地保存目录进行下载；运行 `rz`，选择本地文件进行上传。可以选择多个文件；在选择窗口取消，或传输时按 Ctrl+C，可中止传输。下载遇到同名文件时，本地工具会重命名接收文件，避免覆盖。

服务器需要安装 `lrzsz`。macOS 应用包包含本地 `sz` / `rz` 工具；从源码运行时本机也需安装 `lrzsz`（macOS：`brew install lrzsz`；Linux：通过系统包管理器安装）。Linux 的文件选择窗口还需要 Zenity。Windows 的 sz/rz 依赖配置尚未验证。

协议接入使用 trzsz-go，本地协议工具使用 lrzsz。应用包附带 lrzsz 的 `COPYING` 文件。 [trzsz-go](https://github.com/trzsz/trzsz-go) · [lrzsz](https://github.com/UweOhse/lrzsz)

## 许可证

MShell 采用 MIT 许可证。 [项目许可证](LICENSE)

仓库内的 trzsz-go 副本附有上游许可证和本地修改记录。 [trzsz-go 许可证](third_party/trzsz-go/LICENSE) · [补丁说明](third_party/trzsz-go/MSHELL-PATCHES.md)
