# Security Policy

TomoDesk is designed as a **local-first, zero-telemetry** desktop control plane for AI coding tools.

## Built-in Security Controls

1. **Loopback-only HTTP API + Per-Session CSPRNG Token**: The embedded local server binds strictly to `127.0.0.1:0` and requires a random 256-bit `X-AG-Token` header on mutating endpoints with strict `Host` validation.
2. **OS-Level Secret Storage**: Stored API keys and session tokens are encrypted via OS Keychain / Windows DPAPI rather than plaintext world-readable files.
3. **Strict SSRF Protection**: Custom provider sites and custom Workshop feed URLs must use `https://` and are validated against loopback/private-network SSRF vectors.
4. **Zero-Secret Sharing & Guard CLI (`tomo guard`)**: Exporting/publishing themes, profiles, or workshop items scrubs local absolute paths and blocks payloads matching secret/API key patterns.
5. **Consent-First Verified Updates**: Updates never silently overwrite your executable. Every upgrade displays a version & changelog confirmation dialog and verifies SHA-256 checksums before applying.

## Reporting a Vulnerability

If you discover a security vulnerability, please do **not** open a public GitHub Issue with exploit details. Instead, report it privately via GitHub Security Advisories on `https://github.com/margetrp-hub/tomodesk/security/advisories/new`.
