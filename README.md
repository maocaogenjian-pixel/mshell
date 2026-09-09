# MShell

MShell 是一个用 Go 编写的轻量桌面 SSH 客户端，目标是逐步实现类似 Xshell 的常用工作流。

## 当前功能

- SSH 会话的新建、编辑、删除与本地持久化
- 启动后自动进入当前系统的本机 Shell（优先使用 `$SHELL`）
- 密码认证、OpenSSH 私钥认证（包括带密码的私钥）
- 首次连接时显示并确认服务器 SHA-256 指纹，后续连接检测指纹变化
- 交互式远程 Shell、命令发送、连接状态与主动断开
- 连接 SSH 时自动切换到远程终端，断开后返回本机终端
- 会话配置文件权限设为 `0600`，密码和私钥密码不会写入磁盘

当前终端区域会清理常见 ANSI 控制序列，但还不是完整的 VT100/xterm 模拟器。`vim`、`top`、方向键补全等全屏交互将在后续版本实现。

## 运行

需要 Go 1.24（项目也通常可在较新的 Go 版本上运行）和 Fyne 所需的桌面编译环境。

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

## 下一阶段建议

1. 接入真正的 xterm/VT100 终端组件，支持全屏程序和快捷键。
2. 增加多标签页、会话分组与自动重连。
3. 增加 SFTP 文件管理器、端口转发和代理跳板机。
4. 使用系统钥匙串安全保存密码。
