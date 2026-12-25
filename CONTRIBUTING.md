# Contributing to TomoDesk

Thank you for your interest in contributing to **TomoDesk**!

## Tech Stack

- **Backend / Desktop Shell / CLI**: Go 1.24+ (single binary, ~20 MB, native WebView2 on Windows)
- **Frontend UI**: React 19 + TypeScript + esbuild (bundled into `agapp/ui/dist` and embedded via `//go:embed`)

## Local Development

```bash
# 1. Build the frontend bundle into agapp/ui/dist
npm --prefix frontend install
npm --prefix frontend run typecheck
npm --prefix frontend run build

# 2. Run Go tests with race detector
cd agapp
go test -race -count=1 ./...

# 3. Build TomoDesk desktop + tomo CLI locally
go build -o dist/tomo .
```

## Great First Contributions

- **Add a new AI Coding client adapter**: See `agapp/platforms.go` and `frontend/src/components/PlatformLogo.tsx`.
- **macOS native transparent desktop pet**: Implement `NSWindow` + `WKWebView` overlay in `agapp/pet_overlay_darwin.go`.
- **Live2D pet engine renderer**: Plug into the reserved `Live2D` slot inside `frontend/src/components/diy/MascotPanel.tsx`.
- **Themes, wallpapers & HUD presets**: Submit directly to the open Workshop at `https://craft.nisoogo.cv`.

## Pull Request Checklist

- `npm --prefix frontend run typecheck && npm --prefix frontend run build` passes cleanly
- `go test -race ./...` passes with zero race conditions
- No hardcoded secrets, personal paths, or unattributed third-party assets
