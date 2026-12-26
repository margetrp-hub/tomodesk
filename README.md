<div align="center">

# TomoDesk (伴桌)

**The open-source desktop companion & control plane for 12+ AI coding tools.**

Unified Cross-Client Memory Graph · MCP & Secret Guard · Multi-Account Quota · Modular Themes & Open Workshop · 60fps Full-Desktop Pet · Single ~20 MB Go Binary

[English](./README.md) · [简体中文](./README.zh-CN.md) · [Open Workshop](https://craft.nisoogo.cv) · [Releases](https://github.com/margetrp-hub/tomodesk/releases)

</div>

---

## Why TomoDesk? (Not Another API Key Switcher)

Most AI coding helper tools stop at swapping API keys or monitoring a single IDE's quota. When you code across **Antigravity, Claude Code, Codex, Cursor, Gemini CLI, OpenCode, VS Code, Zed, Cline, and Roo Code** every day, the real friction is fragmentation:

| Capability | Key Switchers (CCS) | Single-IDE Monitors (Cockpit) | **TomoDesk** |
| :--- | :---: | :---: | :---: |
| **12+ AI Clients Key & Official Account Switching** | Partial | Single IDE | **Yes (100% Vendor-Neutral)** |
| **Cross-Client Memory, Rules Sync & Knowledge Graph** | — | — | **Yes (Obsidian-style Graph + Shared MCP)** |
| **Unified MCP Center + Secret Guard CLI (`tomo guard`)** | — | — | **Yes (6-Client MCP + Zero-Leak Guard)** |
| **Prompt Cache Drop & Multi-Client Usage Diagnostics** | — | — | **Yes (Cache Hit Audit + Markdown Export)** |
| **60fps Full-Desktop Pet + Modular Themes + Open Workshop** | — | — | **Yes (3D / Pixel / Live2D + Custom Feed URL)** |
| **Footprint & Runtime Dependencies** | Node / Electron | Electron / Extension | **Single ~20 MB Go Binary + Native WebView** |

---

## Core Features

1. **Unified Workbench & Official Multi-Account Quota**
   - Manage official OAuth accounts and any OpenAI / Anthropic / Sub2API / NewAPI compatible endpoint across 12+ installed AI tools.
   - Real-time quota bars, low-quota alerts, and 1-click safe switching with automatic `.bak` backup & restore.
2. **Cross-Client Memory & Knowledge Graph**
   - Sync global system rules (`AGENTS.md` / `CLAUDE.md` / `GEMINI.md`) across all installed coding clients in one click.
   - Browse denoised local persistent memory across clients, link Obsidian vaults, and explore your unified interactive Knowledge Graph.
3. **Plugin Center, MCP Hub & `tomo guard`**
   - One-click MCP server toggling across clients, live upstream Skill discovery (Anthropic / OpenAI / Community Workshop), and a pure-Go secret leak guard (`tomo guard`).
4. **Modular Appearance, 60fps Full-Desktop Pet & Open Workshop**
   - Orthogonal two-tier customization: **Cross-Client** (`Themes / Wallpapers / Pet / Fonts & Cursor / Splash & Sound`) + **Client-Specific** (`Antigravity Sidebar / CLI Statusline HUD & Starship/OMP Prompts`).
   - **Full-Desktop Transparent Pet Overlay**: 60fps 3D animated desktop companion (with Win32 `SetWindowRgn` pixel-exact click-through & 100Hz multi-monitor drag) + strictly mutually-exclusive Pixel Pet & reserved Live2D slot.
   - **Open Workshop Protocol**: Defaults to the community workshop at [`craft.nisoogo.cv`](https://craft.nisoogo.cv), and supports pointing to **any custom HTTPS Workshop URL** in Settings.
5. **Local-First Security**
   - Loopback-only (`127.0.0.1`) API with per-session CSPRNG token, OS Keychain/DPAPI storage, zero silent auto-overwrites (consent-first SHA-256 verified updates), and zero-secret profile sharing.

---

## Quick Install

### Windows (PowerShell)
```powershell
irm https://tomo.nisoogo.cv/install.ps1 | iex
```

### macOS / Linux
```bash
curl -fsSL https://tomo.nisoogo.cv/install.sh | sh
```

Or download portable binaries & `SHA256SUMS.txt` directly from [GitHub Releases](https://github.com/margetrp-hub/tomodesk/releases).

---

## Build From Source

Requires **Node.js 22+** and **Go 1.24+**:

```bash
# 1. Install and bundle the React 19 frontend into web/dist
npm --prefix frontend install
npm --prefix frontend run check:layers
npm --prefix frontend run build

# 2. Run Go architecture guard & race tests
go vet ./...
go test -race -count=1 . ./pkg/... ./editions/... ./internal/platform/... ./internal/core/... ./internal/features/... ./internal/transport/...

# 3. Build TomoDesk single-file binary (GUI + CLI)
go build -trimpath -ldflags "-s -w" -o dist/tomo ./cmd/tomodesk
```

---

## CLI Commands

```bash
tomo --version        # Show version
tomo statusline       # Render Claude Code / terminal HUD statusline
tomo guard            # Scan working tree or stdin for leaked API keys/secrets
tomo banner           # Print styled terminal welcome banner
tomo notify task_done # Emit live event to desktop pet & optional sound engine
```

---

## License

- **Source Code**: [MIT License](./LICENSE)
- **Original Character & Mascot Artwork**: See [ASSETS-LICENSE.md](./ASSETS-LICENSE.md)
- **Third-Party Notices & Brand Trademarks**: See [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md)

---

## Sponsor

TomoDesk is 100% open-source and vendor-neutral. Development and community Workshop hosting are sponsored by **[OHLAO API](https://ohlaoai.com)** (completely optional and dismissible inside the app).
