# Changelog

## v2.4.0

- **Antigravity v2.43.0 Full Chinese UI Coverage (`+4,775` Net Keys -> `7,199` Total)**: Merged curated `v2.43.0` Chinese localization entries into `core/i18n.json` (0 duplicate keys, 0 case collisions, preserving all 2,424 existing Craft Studio translations) with full MIT attribution to `antigravity-cn-community/Antigravity-Chinese-Localization` (`v2.43.0`), covering the redesigned onboarding flow, native Memory, Response/Display Language, custom extension marketplaces, media/PDF/CSV viewers, Local Machine Bridge, and remote permissions.
- **26 New P0/P1 DOM User-Content Anti-Mistranslation Shields**: Hardened `core/runtime.js` `DEFAULT_EXCLUDE_I18N` with 26 new `data-testid` guards (`csv-scroll-viewport`, `pdf-text-layer`, `inline-artifact-comment-quote/body`, `running-subagent-title`, `context-provider-hover-card-{link,description}`, `mcp-app-context-group-{pill,item}`, `rc-pairing-code`, `custom-mcp-server-url-readonly`, `compact-media-caption`, `lsp-hover-*`, etc.) to keep user code, CSV/PDF content, file paths, and pairing codes untouched.

## v1.0.0

- **Open-Source Clean Architecture & Solid Studio Modal**: Removed all legacy third-party themes, silent external Google Fonts links, and private mirrors; built a solid centered **Craft Studio** control modal with 6 channels (`Appearance`, `Quota & Tools`, `Mascot`, `Boot Splash`, `Craft Workshop`, `Modular Controls`) including `--only-i18n` pure localization mode.
- **5 Design Languages + Custom Theme Creator & Wallpaper**: Rebuilt Liquid Glass (iOS 26), Material M3, Pop Neo-Brutal, Obsidian Black Gold, and Geist Mono Dark with instant dark-mode switching, 3 live glass sliders, `.json/.css` custom theme import & 4-color inline creator, and custom workspace wallpapers.
- **Craft Workshop Ecosystem**: Added offline-first + optional `https://` community index workshop supporting one-click theme/asset install, `.craft-pack.json` import/export, system-proxy-aware sync, and direct cloud submission.
- **Pearl 4-View Token Analytics Dashboard**: Redesigned `craft-token-analytics` sidecar UI with Pearl borderless KPIs, 4 switchable trend views (`Cost`, `Tokens`, `14-Day Daily Bars`, `26-Week Contribution Grid`), distribution charts, and auto hot-reload.
- **60fps Video Mascot Pet & Custom Creator**: Refined 7 built-in personas + `+` Create Custom Mascot slot with persistent 60fps `<video>` playback, hover `waking` / click `cheer` interactions, and IME-proof keyboard trigger.
- **4-Mode Fullscreen Cinematic Boot Splash**: Added Arcade 6-Hero Select OP, Cyber Hive Matrix, Liquid Prism, and 1080p Cinema Video Mode with custom `.mp4/.webm` upload and Web Audio synth SFX.
- **Zero-CLI `5h / w` Quota Pill & Built-in Browser Free Snip**: Inline `5h / w` quota pill with pace insights alongside live `tok/s` metrics, plus `Alt+Shift+S` free-form browser screenshot & region text extraction.
