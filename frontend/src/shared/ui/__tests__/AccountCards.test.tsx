import { describe, expect, it } from 'vitest';
import type React from 'react';
import type { KeyEntry, OfficialAccount } from '@/shared/types';
import {
  clearTitaniumSpotlight,
  formatCompactTierLabel,
  resolveOfficialTierInfo,
  resolveProtocolLabel,
  updateTitaniumSpotlight,
} from '../AccountCards';

describe('AccountCards tier & protocol formatting helpers', () => {
  it('compacts verbose Google subscription tier names cleanly', () => {
    expect(formatCompactTierLabel('Google One AI Ultra')).toBe('AI ULTRA');
    expect(formatCompactTierLabel('Google One AI Pro')).toBe('AI PRO');
    expect(formatCompactTierLabel('Gemini Code Assist Enterprise')).toBe('ENTERPRISE');
    expect(formatCompactTierLabel('Max 20x')).toBe('MAX 20X');
  });

  it('classifies subscription tones and ignores generic vendor names', () => {
    const ultraAcc = {
      id: '1',
      platform: 'antigravity',
      plan: 'Google One AI Ultra',
    } as OfficialAccount;
    expect(resolveOfficialTierInfo(ultraAcc)).toEqual({
      tier: 'Google One AI Ultra',
      tone: 'ultra',
      provider: 'Google',
    });

    const maxAcc = {
      id: '2',
      platform: 'claude',
      quota: { tier: 'Max 5x' },
    } as OfficialAccount;
    expect(resolveOfficialTierInfo(maxAcc).tone).toBe('max');

    const genericAcc = {
      id: '3',
      platform: 'codex',
      plan: 'chatgpt',
    } as OfficialAccount;
    expect(resolveOfficialTierInfo(genericAcc)).toEqual({
      tier: '',
      tone: 'unknown',
      provider: 'OpenAI',
    });
  });

  it('resolves human-friendly protocol badges for API keys', () => {
    expect(resolveProtocolLabel({ id: 'k1', protocol: 'responses' } as KeyEntry)).toBe('Responses 原生');
    expect(resolveProtocolLabel({ id: 'k2', protocol: 'anthropic' } as KeyEntry)).toBe('Anthropic 原生');
    expect(resolveProtocolLabel({ id: 'k3', groupPlatform: 'gemini' } as KeyEntry)).toBe('Gemini 协议');
  });

  it('activates pointer spotlight on move and clears it cleanly on leave or window blur', () => {
    const card = document.createElement('article');
    card.getBoundingClientRect = () =>
      ({ left: 100, top: 50, width: 300, height: 200, right: 400, bottom: 250, x: 100, y: 50, toJSON: () => ({}) }) as DOMRect;
    document.body.appendChild(card);

    updateTitaniumSpotlight({
      pointerType: 'mouse',
      clientX: 220,
      clientY: 110,
      currentTarget: card,
    } as unknown as React.PointerEvent<HTMLElement>);

    expect(card.dataset.tiHover).toBe('1');
    expect(card.style.getPropertyValue('--ti-mx')).toBe('120.0px');
    expect(card.style.getPropertyValue('--ti-my')).toBe('60.0px');

    clearTitaniumSpotlight({ currentTarget: card } as unknown as React.PointerEvent<HTMLElement>);
    expect(card.dataset.tiHover).toBeUndefined();

    // Window blur fallback also clears any active spotlight
    updateTitaniumSpotlight({
      pointerType: 'mouse',
      clientX: 150,
      clientY: 80,
      currentTarget: card,
    } as unknown as React.PointerEvent<HTMLElement>);
    expect(card.dataset.tiHover).toBe('1');
    window.dispatchEvent(new Event('blur'));
    expect(card.dataset.tiHover).toBeUndefined();

    card.remove();
  });
});
