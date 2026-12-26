---
name: antigravity-craft-studio
description: Manage Antigravity Craft Studio (5 full-shell themes, live glass tuning, auto open-source fonts, AI Troupe mascot pet, fullscreen boot splash, zero-CLI 5h/w quota pill, and built-in browser free-form region snip).
---

# Antigravity Craft Studio CLI Reference

- Install / hot-reload without killing active windows:
  `node install.mjs install --no-auto-relaunch`
- Auto-install open-source fonts (Inter + JetBrains Mono, add `--with-cjk` for LXGW WenKai):
  `node install.mjs install-fonts --auto-download`
- Rebuild integrity manifest after modifying `core/`:
  `node install.mjs build-manifest`
- Health check / rollback / clean uninstall:
  `node install.mjs doctor`
  `node install.mjs rollback`
  `node install.mjs uninstall`
- Custom fullscreen startup video:
  Drop an `.mp4` or `.webm` clip at `~/.gemini/antigravity/theme-patch/user/splash.mp4`.
