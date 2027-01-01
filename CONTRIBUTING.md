# Contributing to TomoDesk

Thank you for your interest in contributing to **TomoDesk**!

## Tech Stack

- **Core Engine & CLI**: Go 1.24+ (`cmd/tomodesk/`, `internal/`, loopback HTTP API + CLI)
- **Native Desktop Shell**: Rust + Tauri 2 (`desktop-tauri/src-tauri/`, tray popover, global hotkey, Win32 native 3D video pet)
- **Frontend UI**: React 19 + TypeScript + esbuild + Vitest (`frontend/`, bundled into `web/dist` at build time and embedded via `//go:embed`)

## Local Development

```bash
# 1. Install, check, test, and build the frontend bundle into web/dist
npm --prefix frontend install
npm --prefix frontend run check:layers
npm --prefix frontend run typecheck
npm --prefix frontend test
npm --prefix frontend run build

# 2. Run Go vet and full race tests
go vet ./...
go test -race -count=1 ./...

# 3. Build TomoDesk core/CLI locally
go build -o dist/tomo ./cmd/tomodesk

# 4. Run Rust desktop shell unit tests (optional)
cargo test --manifest-path desktop-tauri/src-tauri/Cargo.toml
```

## Great First Contributions

- **Add a new AI Coding client adapter**: See `internal/features/platforms/` and `frontend/src/shared/ui/PlatformLogo.tsx`.
- **macOS native transparent desktop pet**: Extend `desktop-tauri/src-tauri/src/pet.rs` for macOS native rendering.
- **Themes, wallpapers & HUD presets**: Submit directly to the open Workshop at `https://craft.nisoogo.cv`.

## Pull Request Checklist

- `npm --prefix frontend run check:layers && npm --prefix frontend run typecheck && npm --prefix frontend test && npm --prefix frontend run build` passes cleanly
- `go vet ./... && go test -race -count=1 ./...` passes with zero race conditions
- `cargo test --manifest-path desktop-tauri/src-tauri/Cargo.toml` passes cleanly when touching `desktop-tauri/`
- No hardcoded secrets, personal paths, or unattributed third-party assets
