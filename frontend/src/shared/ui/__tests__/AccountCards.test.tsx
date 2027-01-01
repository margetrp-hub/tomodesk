import { describe, expect, it } from 'vitest';
import type { KeyEntry, OfficialAccount } from '@/shared/types';
import {
  formatCompactTierLabel,
  resolveOfficialTierInfo,
  resolveProtocolLabel,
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
});
