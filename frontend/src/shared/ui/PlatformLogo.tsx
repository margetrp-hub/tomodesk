import React from 'react';
import aiderLogo from '@/assets/brand-logos/aider.png';
import antigravityLogo from '@/assets/brand-logos/antigravity.png';
import chatboxLogo from '@/assets/brand-logos/chatbox.png';
import cherryLogo from '@/assets/brand-logos/cherry.png';
import claudeLogo from '@/assets/brand-logos/claude.svg';
import clineLogo from '@/assets/brand-logos/cline.svg';
import codebuddyLogo from '@/assets/brand-logos/codebuddy.svg';
import codexLogo from '@/assets/brand-logos/codex.svg';
import cursorLogo from '@/assets/brand-logos/cursor.svg';
import droidLogo from '@/assets/brand-logos/droid.svg';
import dshLogo from '@/assets/brand-logos/dsh.png';
import geminiLogo from '@/assets/brand-logos/gemini.svg';
import grokBuildLogo from '@/assets/brand-logos/grok-build.svg';
import kimiLogo from '@/assets/brand-logos/kimi.svg';
import magpieLogo from '@/assets/brand-logos/magpie.svg';
import nisooLogo from '@/assets/brand-logos/nisoo.png';
import openclawLogo from '@/assets/brand-logos/openclaw.svg';
import opencodeLogo from '@/assets/brand-logos/opencode.png';
import piLogo from '@/assets/brand-logos/pi.svg';
import qwenLogo from '@/assets/brand-logos/qwen.svg';
import rooCodeLogo from '@/assets/brand-logos/roo-code.svg';
import vscodeLogo from '@/assets/brand-logos/vscode.svg';
import windowsTerminalLogo from '@/assets/brand-logos/windows-terminal.svg';
import zedLogo from '@/assets/brand-logos/zed.svg';

export interface PlatformLogoProps {
  id: string;
  size?: number;
  plain?: boolean;
  className?: string;
  title?: string;
}

interface OfficialBrandAsset {
  src: string;
  /** True when the official icon already fills a rounded square background (no inner padding needed) */
  fullBleed?: boolean;
  /** Light neutral backdrop ensures dark monochrome official SVGs stay crisp in both light & dark modes */
  lightPlate?: boolean;
}

const OFFICIAL_LOGOS: Record<string, OfficialBrandAsset> = {
  antigravity: { src: antigravityLogo, lightPlate: true },
  codex: { src: codexLogo, lightPlate: true },
  openai: { src: codexLogo, lightPlate: true },
  claude: { src: claudeLogo, lightPlate: true },
  gemini: { src: geminiLogo, lightPlate: true },
  opencode: { src: opencodeLogo, fullBleed: true },
  nisoo: { src: nisooLogo, lightPlate: true },
  'roo-code': { src: rooCodeLogo, lightPlate: true },
  cline: { src: clineLogo, lightPlate: true },
  openclaw: { src: openclawLogo, lightPlate: true },
  qwen: { src: qwenLogo, lightPlate: true },
  codebuddy: { src: codebuddyLogo, lightPlate: true },
  magpie: { src: magpieLogo, lightPlate: true },
  pi: { src: piLogo, lightPlate: true },
  cursor: { src: cursorLogo, lightPlate: true },
  vscode: { src: vscodeLogo, lightPlate: true },
  zed: { src: zedLogo, lightPlate: true },
  cherry: { src: cherryLogo, fullBleed: true },
  chatbox: { src: chatboxLogo, fullBleed: true },
  kimi: { src: kimiLogo, lightPlate: true },
  aider: { src: aiderLogo, fullBleed: true },
  dsh: { src: dshLogo, fullBleed: true },
  'grok-build': { src: grokBuildLogo, fullBleed: true },
  droid: { src: droidLogo, fullBleed: true },
  'windows-terminal': { src: windowsTerminalLogo, lightPlate: true },
};

function normalizeClientId(raw: string): string {
  const s = String(raw || '').trim().toLowerCase();
  if (s === 'claude-code' || s === 'claudecode') return 'claude';
  if (s === 'gemini-cli' || s === 'geminicli') return 'gemini';
  if (s === 'codex-cli' || s === 'codex-desktop' || s === 'codex-electron') return 'codex';
  if (s === 'opencode-desktop' || s === 'opencode-electron') return 'opencode';
  if (s === 'cherry-studio' || s === 'cherrystudio') return 'cherry';
  if (s === 'roo' || s === 'roocode') return 'roo-code';
  if (s === 'qwen-code') return 'qwen';
  if (s === 'codebuddy-cli') return 'codebuddy';
  if (s === 'dsh-next' || s === 'dsh_next') return 'dsh';
  if (s === 'grok' || s === 'grokbuild' || s === 'grok_build') return 'grok-build';
  if (s === 'factory-droid' || s === 'factory') return 'droid';
  if (s === 'vs-code') return 'vscode';
  return s;
}

export function PlatformLogo({ id, size = 24, plain = false, className, title }: PlatformLogoProps) {
  const norm = normalizeClientId(id);
  const asset = OFFICIAL_LOGOS[norm];
  const radius = Math.max(5, Math.round(size * 0.27));

  if (!asset) {
    const abbr = (norm || 'AI').replace(/[^a-z0-9]/gi, '').slice(0, 2).toUpperCase() || 'AI';
    return (
      <span
        className={className ? `pl-logo pl-logo-fallback ${className}` : 'pl-logo pl-logo-fallback'}
        title={title}
        aria-hidden={title ? undefined : true}
        style={{
          width: size,
          height: size,
          borderRadius: radius,
          background: 'var(--ui-soft)',
          color: 'var(--ui-text)',
          border: '1px solid var(--ui-border)',
          display: 'inline-flex',
          alignItems: 'center',
          justifyContent: 'center',
          fontSize: Math.max(9, Math.round(size * 0.4)),
          fontWeight: 620,
          letterSpacing: '-0.02em',
          flexShrink: 0,
        }}
      >
        {abbr}
      </span>
    );
  }

  const pad = asset.fullBleed || plain ? 0 : Math.max(2, Math.round(size * 0.14));
  const plateClass = plain
    ? 'pl-logo-plain'
    : asset.fullBleed
      ? 'pl-logo-bleed'
      : asset.lightPlate
        ? 'pl-logo-plate'
        : '';
  const combinedClass = ['pl-logo', plateClass, className].filter(Boolean).join(' ');

  return (
    <span
      className={combinedClass}
      title={title}
      aria-hidden={title ? undefined : true}
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        padding: pad,
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        overflow: 'hidden',
        flexShrink: 0,
      }}
    >
      <img
        src={asset.src}
        alt={title || norm}
        draggable={false}
        style={{
          width: '100%',
          height: '100%',
          objectFit: asset.fullBleed ? 'cover' : 'contain',
          display: 'block',
        }}
      />
    </span>
  );
}
