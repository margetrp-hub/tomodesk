# Antigravity Craft Studio

> Full-shell UI craft, custom theme creator & Craft Workshop, Pearl 4-view Token Analytics dashboard, zero-CLI `5h / w` quota pill, auto open-source font engine, 60fps video mascot pet, 4-mode fullscreen boot splash, and built-in browser free-form region screenshot & text extraction for Antigravity Desktop (`v1.0.0`).

## Features

1. **5 Full-Shell Design Languages + Custom Theme Creator (`+`)**
   - **6-Icon Unified Bar**: Native `A` + **Liquid Glass (iOS 26)** (with 3 live sliders: `Opacity` / `Blur` / `Fluid Aura`), **Material M3**, **Pop Neo-Brutal**, **Obsidian Black Gold**, and **Geist Mono Dark**.
   - **Custom Themes & Wallpaper**: Import `.json` / `.css` themes or build themes inline with 4 color pickers & live preview (`user/themes/`); customize workspace background gradients or upload wallpapers (`user/backgrounds/`) with veil & blur sliders.
2. **Craft Workshop Ecosystem (`.craft-pack.json`)**
   - Browse and one-click install community themes, mascots, boot splashes, wallpapers, and fonts inside the solid centered **Craft Studio** modal; export or import single-file `.craft-pack.json` bundles, or connect any `https://` community workshop index for one-click cloud submission.
3. **Pearl Token Analytics Dashboard (`craft-token-analytics` Plugin)**
   - Borderless top KPI strip, 4-view trend switcher (`Cost Trend`, `Token Trend`, `14-Day Daily Bars`, `26-Week Contribution Grid`), distribution rings, live quota panel, and breakdown tables powered by local read-only SQLite metrics.
4. **Zero-CLI `5h / w` Inline Quota Pill & Live `tok/s` Metrics**
   - Real-time `5h` & weekly quota pill next to the composer model selector with time-marker pace bars, burn-rate forecast, and 30-day API equivalent estimate—zero CLI dependency, side-by-side with live `tok/s` & context window metrics.
5. **Auto Open-Source Font Engine + Custom Font Upload**
   - Zero silent Google Fonts external requests by default; one-click OFL installer (**Inter Variable**, **JetBrains Mono Variable**, optional **LXGW WenKai**) plus direct `.ttf / .otf / .woff2` upload in `user/fonts/`.
6. **60fps Video Mascot Pet (`#ag-mascot-pet-dock`)**
   - 7 built-in chibi personas + **`+` Create Custom Mascot** slot supporting `.mp4 / .webm` live 60fps looping clips and hover/click interactive state bursts.
7. **4-Mode Fullscreen Cinematic Boot Splash**
   - Choose between **Arcade 6-Hero Select OP**, **Cyber Hive Matrix**, **Liquid Prism / Obsidian Gold**, or **1080p Cinema Video Mode** (with custom `.mp4 / .webm` upload and Web Audio synth SFX).
8. **Built-in Browser Free-Form Region Snip (`Alt+Shift+S`)**
   - Drag any rectangle over the embedded browser to paste a crisp PNG screenshot into the composer (and clipboard) or extract all text inside the selected region.

## Quick Start

```bash
# 1. Install & hot-inject (auto-installs missing open-source Inter + JetBrains Mono fonts)
node install.mjs install --no-auto-relaunch

# 2. Optional: also install LXGW WenKai CJK font
node install.mjs install-fonts --auto-download --with-cjk

# 3. Diagnostics / Rollback / Uninstall
node install.mjs doctor
node install.mjs rollback
node install.mjs uninstall
```

## License & Third-Party Notices

Licensed under the **MIT License**. See [LICENSE](./LICENSE) and [THIRD_PARTY_NOTICES.md](./THIRD_PARTY_NOTICES.md) for upstream MIT attribution and OFL font licenses.
