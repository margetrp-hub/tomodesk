# 正式 sidecar 模式（`--sidecar-serve`）

Go 核心被桌面壳（Tauri Rust 壳，阶段 1）作为 sidecar 子进程守护时的正式
运行模式。实现：`internal/runtime/sidecar.go`（与 `--preview-serve` 共用
`runServeCore`）。前端、HTTP API、数据路径与 GUI 壳完全一致，零改动；
单实例 / 托盘 / 全局热键 / 窗口由壳持有，核心不再自管。

## 启动与协议（stdout）

```text
tomo --sidecar-serve         # 别名：sidecar-serve
```

- 优先监听 `127.0.0.1:48765..48779` 固定优先环回端口（全被占用时降级 `127.0.0.1:0` 随机端口，仅回环）。
- stdout **只**输出三行协议，随后保持沉默（日志走文件 + stderr）：

  ```text
  OHLAO_PREVIEW_URL=http://127.0.0.1:<port>/
  OHLAO_SIDECAR_URL=http://127.0.0.1:<port>/
  OHLAO_SIDECAR_LOG=<sidecar.log 绝对路径>
  ```

  首行沿用 `--preview-serve` 的 `OHLAO_PREVIEW_URL=`，使 spike 壳与旧
  工具无需改动即可解析；新壳应认第二行 `OHLAO_SIDECAR_URL=`（正式名），
  两行同址。壳应逐行读 stdout 直到拿到 URL，不要假设行数固定。
- 监听失败：stderr 输出原因，退出码 1，且不输出协议行。

## 生命周期

| 触发 | 行为 |
|---|---|
| stdin EOF | 优雅退出（`http.Server.Shutdown`，5s 超时后强制 `Close`），退出码 0 |
| SIGINT / SIGTERM | 同上，退出码 0 |
| 服务异常 | 退出码 1 |
| stdin 收到数据 | 丢弃，不退出（stdin 是存活管道；保留给将来壳→核心命令） |

壳侧义务：

1. 以**管道**方式 spawn 核心的 stdin/stdout/stderr 并持有 stdin 写端；
   壳退出或崩溃时管道关闭，核心靠 stdin EOF 自退，不留孤儿进程。
   （Windows 上若 stdio 句柄无效，核心的 CLI 控制台桥接会尝试
   AttachConsole 到父控制台，管道协议即失效——三路都必须给管道。）
2. 主动退出时先关 stdin（或发 SIGTERM），等核心退出码 0；超时再强杀
   进程组 / Job Object 兜底。
3. 核心崩溃（退出码非 0 或 stdout 关闭）由壳重启并重新解析 URL。

## 日志与数据路径（与现壳一致，不变）

数据目录 = `appData()/appName`（`appName` 由 edition 注入，OSS 为
`TomoDesk`，OHLAO 版为其品牌名）：

| 平台 | appData() |
|---|---|
| Windows | `%APPDATA%` |
| macOS | `~/Library/Application Support` |
| Linux | `$XDG_CONFIG_HOME`，缺省 `~/.config` |

unix 上可用 `AG_APPDATA` 环境变量覆盖 appData()（与 settings 同一逻辑；
Windows 现实现不读 `AG_APPDATA`，为存量不对称，本次未改）。

日志文件（均在数据目录，权限 0600）：

- `sidecar.log`：sidecar 生命周期（启动/监听/退出原因），同时镜像 stderr。
- `app.log`：与 GUI 壳共用，`emit()` 事件日志，逻辑不变。

轮转：启动时检查大小，`sidecar.log` > 2 MiB、`app.log` > 5 MiB 时改名
为 `<name>.1`（覆盖旧的一份）后新建。简单可靠，不做多份保留。

## 与 GUI / preview 的差异

- 后台调度与 GUI 一致：启动 cost-audit scheduler、insights worker 随
  退出停止；`--preview-serve` 不启 scheduler、不写日志、不看 stdin，
  行为与旧版一致（仅服务异常时退出码由恒 0 改为 1）。
- 不写 runtime instance 文件、不抢单实例锁：单实例与 deeplink 转发
  归壳；核心被壳守护期间若用户再双击旧 GUI 版，两者数据目录相同，
  冲突面与现状（GUI + preview 并存）一致，后续由壳的单实例统一收口。
- `AG_NO_KILL=1` 内部置位（与 preview 一致）：sidecar 不主动杀
  Antigravity 等外部进程。
