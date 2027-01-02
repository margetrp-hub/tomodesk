<div align="center">

# TomoDesk (伴桌)

**Open-source control plane & native desktop companion for 20 AI coding tools.**

Go Core + React 19 UI + Open-Source Rust/Tauri 2 Desktop Shell · Cross-Client Memory & Rules · MCP Hub & Local Secret Guard · Multi-Account Quota · Native Win32 3D Video Pet

[English](./README.md) · [简体中文](./README.zh-CN.md) · [Open Workshop](https://craft.nisoogo.cv) · [Releases](https://github.com/ohlao/tomodesk/releases)

</div>

---

## Architecture: What Is in This Repository

Everything needed to run either the standalone core/CLI or the full native desktop experience lives directly in this open-source repository:

| Component | Path | Tech Stack | Role |
| :--- | :--- | :--- | :--- |
| **Core Engine & CLI (`tomo`)** | `cmd/tomodesk/`, `internal/` | Go 1.24 (loopback HTTP + CLI) | Config switching for 20 AI tools, quota & billing sync, memory vault, MCP matrix, `tomo guard`, sidecar protocol |
| **Frontend UI** | `frontend/` | React 19 + TypeScript + Craft UI | Embedded into Go core (`web/dist`, built at compile time — not committed as minified blobs) |
| **Native Desktop Shell** | `desktop-tauri/` | Rust + Tauri 2 + Win32 Media Foundation | Frameless window, system tray popover, lightweight resident mode (~24 MB idle, 0 WebView2), global hotkey, pure-Rust native Win32 layered 3D video pet |

> **Standalone Core vs. Native Desktop Shell**: Running the standalone Go binary (`tomo`) opens the local web console in your default browser and provides all CLI commands. Building or installing the `desktop-tauri/` shell wraps the same Go core as a supervised sidecar with native tray, hotkey, lightweight resident mode, and the transparent desktop pet.

---

## Core Capabilities

1. **Unified Workbench & Multi-Account Quota (20 AI Coding Tools)**
   - Manage official accounts and OpenAI / Anthropic / Sub2API / NewAPI compatible endpoints across Antigravity, Claude Code, Codex, Cursor, Grok Build, Gemini CLI, OpenCode, VS Code, Zed, Cline, Roo Code, DSH NEXT, Nisoo, Magpie, and more.
   - Real-time quota bars, low-quota relay recommendations, automatic `.bak` backups, and safe rollback.
2. **Cross-Client Memory, Rules & Knowledge Graph**
   - Sync global system rules (`AGENTS.md` / `CLAUDE.md` / `GEMINI.md`) across installed clients.
   - Unified persistent Markdown memory vault, Obsidian vault linking, and interactive Knowledge Graph.
3. **MCP Center, Skills & Local Secret Guard (`tomo guard`)**
   - One-click per-client MCP server matrix, upstream Skills discovery, and a pure-Go rule & entropy scanner (`tomo guard`) to help catch accidental secret leaks before committing or sharing configs.
4. **Native Desktop Shell & Transparent 3D Companion Pet**
   - Lightweight Resident Mode destroys the main WebView2 window on close and stays in the tray at ~24 MB RAM (0 WebView2 processes), preserving exact window geometry and UI preferences on disk (`ui-prefs.json` & `shell-prefs.json`).
   - Windows pure-Rust layered pet (`desktop-tauri/src-tauri/src/pet_native.rs` + `pet_video.rs`) decodes 3D animated MP4 clips natively via Windows Media Foundation (zero WebView2, zero FFmpeg) with foreground tool awareness and SSE event speech bubbles.
   - Open Workshop protocol defaults to [`craft.nisoogo.cv`](https://craft.nisoogo.cv) and accepts any custom HTTPS workshop URL in Settings.

---

## Security, Signing & Compliance Notices

- **Loopback-Only Local API**: The core binds exclusively to `127.0.0.1` (preferred `48765..48779`, fallback ephemeral port) with a per-session CSPRNG `X-AG-Token` header, strict `Host`/`Origin` validation, and OS Keychain/DPAPI encryption for stored credentials.
- **Local Secret Guard Limitations**: `tomo guard` uses regex patterns and entropy heuristics to reduce the risk of accidental credential leaks. It is a local safeguard, **not an absolute guarantee** — always verify diffs and rely on proper server-side access controls.
- **Unsigned Binaries Notice**: Current prebuilt binaries are **not yet code-signed**. Windows SmartScreen and macOS Gatekeeper may display an "unrecognized developer" prompt on first launch. Verify downloads against `SHA256SUMS.txt` on [GitHub Releases](https://github.com/ohlao/tomodesk/releases) or build from source below. Open-source code signing is planned.
- **Platform Verification Status**: Core engine & tests run on Linux CI (`go test -race ./...`) and Windows CI (`cargo test`). Windows native desktop shell GUI/tray/3D pet is verified on real Windows hosts; macOS native shell builds are currently community-tested unsigned previews.
- **Third-Party Provider Terms**: Official multi-account switching automates local client configuration files. Users are solely responsible for complying with each upstream AI provider's Terms of Service.

---

## Build & Test From Source

Requires **Node.js 22+**, **Go 1.24+**, and (for the native desktop shell) **Rust stable**:

```bash
# 1. Install, typecheck, test, and build the React 19 UI into web/dist
npm --prefix frontend install
npm --prefix frontend run check:layers
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build

# 2. Run Go vet & full race tests
go vet ./...
go test -race -count=1 ./...

# 3. Build standalone Go core & CLI binary
go build -trimpath -ldflags "-s -w" -o dist/tomo ./cmd/tomodesk

# 4. (Optional) Test & build the native Rust/Tauri 2 desktop shell
cargo test --manifest-path desktop-tauri/src-tauri/Cargo.toml
cargo build --release --manifest-path desktop-tauri/src-tauri/Cargo.toml
```

---

## CLI Commands

```bash
tomo --version        # Show version
tomo --sidecar-serve  # Run loopback sidecar mode for the Tauri 2 desktop shell
tomo statusline       # Render Claude Code / terminal HUD statusline
tomo guard            # Scan working tree or stdin for leaked API keys/secrets
tomo banner           # Print styled terminal welcome banner
tomo notify task_done # Emit live event to desktop pet & optional sound engine
```

---

## License & Project Boundaries

- **Source Code**: [MIT License](./LICENSE) (Go core, React frontend, and Rust/Tauri 2 desktop shell in this repository).
- **Original Character & Mascot Artwork**: See [ASSETS-LICENSE.md](./ASSETS-LICENSE.md) (character illustrations and optional 3D clips are copyrighted separately and must be replaced in commercial forks).
- **Third-Party Notices**: See [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md).
- **Project & Sponsor Relationship**: **TomoDesk (伴桌)** is a vendor-neutral open-source project maintained under `ohlao/tomodesk`. Optional community Workshop hosting and development sponsorship are supported by **[OHLAO API](https://ohlaoai.com)** (all sponsor recommendations are optional and dismissible inside Settings).
