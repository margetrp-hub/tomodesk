<div align="center">

# TomoDesk · 伴桌

**面向 12+ 款 AI 编程工具的开源桌面伴侣与控制中枢**

跨端记忆与知识图谱 · MCP 与密钥安全护栏 · 多端官方额度看板 · 模块化外观与开放创意工坊 · 全电脑屏幕 60fps 桌宠 · 20MB 纯 Go 单文件

[English](./README.md) · [简体中文](./README.zh-CN.md) · [开放创意工坊](https://craft.nisoogo.cv) · [下载发布版](https://github.com/margetrp-hub/tomodesk/releases)

</div>

---

## 为什么做 TomoDesk？（不止是切 Key / 看额度）

重度 AI 开发者每天都在 **Antigravity、Claude Code、Codex、Cursor、Gemini CLI、OpenCode、VS Code、Zed、Cline、Roo Code** 之间来回切换，真正的痛点早已不止是换 Key，而是**规则不互通、记忆碎一地、MCP 重复配、终端冰冷单调**：

| 核心能力 | 切 Key 工具 (CCS) | 单端监控 (Cockpit) | **TomoDesk · 伴桌** |
| :--- | :---: | :---: | :---: |
| **12+ AI 客户端官方账号 & 任意中转站管理** | 部分 | 单 IDE | **支持（100% 供应商中立，无强制绑定）** |
| **跨端持久记忆 + 规则同步 + Obsidian 级知识图谱** | — | — | **支持（统一图谱 + 共享记忆 MCP）** |
| **多端 MCP 中心 + 纯 Go 防泄露护栏 (`tomo guard`)** | — | — | **支持（一键跨端开关 + 实时上游技能源）** |
| **Prompt Cache 掉线诊断 + 跨端用量分析** | — | — | **支持（会话级缓存剖析 + Markdown 导出）** |
| **全电脑屏幕 60fps 透明桌宠 + 自由组合外观 + 开放工坊** | — | — | **支持（3D/像素/Live2D 互斥 + 自定义工坊源）** |
| **体积与内存开销** | Node / Electron | Electron / 插件 | **纯 Go + 原生 WebView 单文件 ~20 MB** |

---

## 核心特性

1. **全端工作台与官方多账号额度看板**
   - 支持任意 OpenAI / Anthropic / Sub2API / NewAPI 站点与官方账号多号切换，实时查看额度进度与重置倒计时，配置改动自动留 `.bak` 备份。
2. **跨端记忆与知识图谱**
   - 一键将全局规则同步至多款 AI 编程客户端；去噪聚合各端本地持久记忆，可挂载 Obsidian 知识库并在交互式图谱中双向检索。
3. **插件中心与安全护栏 (`tomo guard`)**
   - 跨端集中管理 MCP 服务器，实时发现上游开源 Skills，内置纯 Go 零密钥脱敏与敏感信息扫描护栏。
4. **模块化外观、全屏 60fps 桌宠与开放创意工坊**
   - **全端通用**（主题 / 壁纸 / 桌宠 / 字体与光标 / 开机与提示音）+ **终端专属**（Antigravity 动态侧栏 / CLI HUD 状态栏与 Starship/OMP 提示符），顶部槽位支持自由混搭、单项独立卸下。
   - **全电脑屏幕悬浮桌宠**：Windows 原生 `SetWindowRgn` 像素裁切无白框、区域外内核级鼠标穿透、100Hz 跨多屏拖拽，3D 动态与像素桌宠严格单只互斥。
   - **开放创意工坊协议**：默认连接社区工坊 [`craft.nisoogo.cv`](https://craft.nisoogo.cv)，支持全模块双向投稿上传，亦可在设置中填入任意自建 HTTPS 工坊源。
5. **本地优先安全设计**
   - 本地服务严格绑定 `127.0.0.1` + 会话级随机 Token，系统钥匙串/DPAPI 加密凭证，更新采用“弹窗征求同意 + SHA-256 校验”机制，绝不静默覆盖。

---

## 一键安装

### Windows (PowerShell)
```powershell
irm https://tomo.nisoogo.cv/install.ps1 | iex
```

### macOS / Linux
```bash
curl -fsSL https://tomo.nisoogo.cv/install.sh | sh
```

也可直接前往 [GitHub Releases](https://github.com/margetrp-hub/tomodesk/releases) 下载各平台便携包并核验 `SHA256SUMS.txt`。

---

## 从源码构建

环境要求：**Node.js 22+** 与 **Go 1.24+**

```bash
# 1. 构建 React 19 前端至 web/dist
npm --prefix frontend install
npm --prefix frontend run check:layers
npm --prefix frontend run build

# 2. 运行架构边界守卫与 Go 并发安全测试
go vet ./...
go test -race -count=1 . ./pkg/... ./editions/... ./internal/platform/... ./internal/core/... ./internal/features/... ./internal/transport/...

# 3. 编译单文件 TomoDesk / tomo
go build -trimpath -ldflags "-s -w" -o dist/tomo ./cmd/tomodesk
```

---

## 开源协议与素材说明

- **全部源代码**：[MIT License](./LICENSE)
- **原创角色立绘与 3D 动画素材**：见 [ASSETS-LICENSE.md](./ASSETS-LICENSE.md)（随软件免费使用，保留原创版权）
- **第三方开源组件与品牌商标归属**：见 [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

---

## Sponsor 赞助支持

TomoDesk 坚持 100% 开源与供应商中立。项目研发与免费社区工坊由 **[OHLAO API](https://ohlaoai.com)** 赞助支持（应用内推荐项完全可选，可一键隐藏或删除）。
