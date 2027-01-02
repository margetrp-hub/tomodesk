<div align="center">

# TomoDesk · 伴桌

**面向 20 款 AI 编程工具的开源控制中枢与原生桌面伴侣**

Go 核心引擎 + React 19 界面 + 开源 Rust/Tauri 2 原生桌面壳 · 跨端记忆与规则 · MCP 矩阵与本地防泄露扫描 · 多账号配额看板 · 纯 Rust 原生 3D 动态桌宠

[English](./README.md) · [简体中文](./README.zh-CN.md) · [开放创意工坊](https://craft.nisoogo.cv) · [下载发布版](https://github.com/ohlao/tomodesk/releases)

</div>

---

## 仓库架构：本仓库包含什么？

本仓库已同时包含**独立 Go 核心 / CLI** 与 **去品牌化的 Rust + Tauri 2 原生桌面壳**，从本仓库即可源码构建完整桌面体验：

| 模块 | 路径 | 技术栈 | 职责 |
| :--- | :--- | :--- | :--- |
| **核心引擎与 CLI (`tomo`)** | `cmd/tomodesk/`、`internal/` | Go 1.24（本地环回 HTTP + CLI） | 20 款 AI 客户端配置切换、额度与账单同步、记忆库、MCP 矩阵、`tomo guard`、sidecar 协议 |
| **前端控制台** | `frontend/` | React 19 + TypeScript + Craft UI | 构建期打包至 `web/dist` 并嵌入核心（构建产物不提交进 Git） |
| **原生桌面壳** | `desktop-tauri/` | Rust + Tauri 2 + Win32 Media Foundation | 无边框原生窗、系统托盘快捷面板、轻量常驻模式（关窗仅约 24 MB / 0 WebView2）、全局热键、纯 Rust Win32 3D 视频桌宠 |

> **独立核心 vs 原生桌面壳**：直接运行 `tomo` Go 单文件会在默认浏览器中打开本地控制台并提供全部 CLI 能力；编译或安装 `desktop-tauri/` 桌面壳则以 sidecar 模式托管同一核心，提供托盘秒切、全局热键、轻量常驻与原生透明 3D 桌宠。

---

## 核心特性

1. **20 款 AI 编程工具工作台与多账号配额**
   - 统一管理 Antigravity、Claude Code、Codex、Cursor、Grok Build、Gemini CLI、OpenCode、VS Code、Zed、Cline、Roo Code、DSH NEXT、Nisoo、Magpie 等 20 款工具的官方账号与任意 OpenAI / Anthropic / Sub2API / NewAPI 中转接口。
   - 实时配额条、低余量接力推荐、自动 `.bak` 备份与无损还原，所有删除操作具备内联二次确认与 5 秒 `Ctrl+Z` 撤销。
2. **跨端记忆、规则同步与知识图谱**
   - 一键同步全局指令（`AGENTS.md` / `CLAUDE.md` / `GEMINI.md`），统一维护跨端 Markdown 记忆库，支持挂载 Obsidian 知识库与交互式知识图谱。
3. **MCP 中心、Skills 与本地防泄露扫描 (`tomo guard`)**
   - 多端复选矩阵一键下发 MCP 服务，内置纯 Go 规则与高熵扫描器（`tomo guard`）辅助拦截误提交的密钥与敏感凭据。
4. **轻量原生桌面壳与纯 Rust 3D 动态桌宠**
   - 开启轻量常驻模式后关闭主窗自动回收 WebView2，托盘 + 原生 3D 桌宠总内存约 24 MB，窗口位置尺寸与全部界面偏好落盘持久化（`shell-prefs.json` + `ui-prefs.json`）。
   - Windows 原生分层桌宠通过系统 Media Foundation 硬件解码 3D 动态 MP4（零 WebView2、零 FFmpeg），支持前台 AI 工具感知与事件云朵气泡播报。
   - 开放工坊默认连接 [`craft.nisoogo.cv`](https://craft.nisoogo.cv)，亦可在设置中切换为任意自建 HTTPS 工坊源。

---

## 安全边界、签名现状与合规声明

- **仅限本机环回**：核心仅监听 `127.0.0.1`（优先 `48765..48779`，冲突降级随机端口），强校验会话级随机 `X-AG-Token` 与 `Host`/`Origin`，凭证经系统钥匙串 / DPAPI 加密存储。
- **本地防泄露扫描边界**：`tomo guard` 是基于正则规则与熵值启发式的本地辅助防线，用于显著降低误泄露风险，**不能作为绝对安全保证**，也不替代服务端鉴权与人工提交审查。
- **未签名安装包提示**：当前预编译发布包**尚未进行商业代码签名**，首次运行在 Windows 上可能触发 SmartScreen、在 macOS 上可能触发 Gatekeeper 提示。请务必对照 [GitHub Releases](https://github.com/ohlao/tomodesk/releases) 中的 `SHA256SUMS.txt` 校验哈希，或按下方步骤自行从源码构建（开源代码签名通道已纳入计划）。
- **跨平台验证现状**：Go 全量并发测试与前端 Vitest 测试由 Linux CI 持续门禁；Rust 原生桌面壳测试由 Windows CI 持续门禁；Windows 桌面 GUI / 托盘 / 3D 桌宠已真机实测验证；macOS 原生桌面壳目前为社区未签名预览状态。
- **第三方服务条款提醒**：官方多账号切换仅自动化管理本机客户端配置文件，使用者须自行遵守各上游 AI 服务提供商的使用条款（ToS）。

---

## 从源码构建与测试

环境要求：**Node.js 22+**、**Go 1.24+**；如需构建原生桌面壳，另需 **Rust stable**：

```bash
# 1. 安装依赖、分层校验、类型检查、运行 Vitest 单测并构建前端至 web/dist
npm --prefix frontend install
npm --prefix frontend run check:layers
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build

# 2. 运行 Go 静态检查与全量并发安全测试
go vet ./...
go test -race -count=1 ./...

# 3. 编译独立 Go 核心与 CLI
go build -trimpath -ldflags "-s -w" -o dist/tomo ./cmd/tomodesk

# 4. （可选）测试并编译开源 Rust/Tauri 2 原生桌面壳
cargo test --manifest-path desktop-tauri/src-tauri/Cargo.toml
cargo build --release --manifest-path desktop-tauri/src-tauri/Cargo.toml
```

---

## 开源协议与品牌边界

- **全部源代码**：[MIT License](./LICENSE)（涵盖本仓库内的 Go 核心、React 前端与 Rust/Tauri 2 桌面壳）。
- **原创角色立绘与 3D 动画素材**：见 [ASSETS-LICENSE.md](./ASSETS-LICENSE.md)（角色美术版权独立保留，商业二次品牌分发需自行替换）。
- **第三方开源组件声明**：见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)。
- **项目与赞助商关系**：**TomoDesk（伴桌）** 是托管于 `ohlao/tomodesk` 的供应商中立开源项目；研发与社区工坊托管由 **[OHLAO API](https://ohlaoai.com)** 赞助支持（应用内赞助推荐完全可选，可随时隐藏）。
