import { beforeEach, describe, expect, it, vi } from 'vitest';

const apiGetMock = vi.fn();
const apiPostMock = vi.fn();

vi.mock('@/lib/api', () => ({
  apiGet: (...args: unknown[]) => apiGetMock(...args),
  apiPost: (...args: unknown[]) => apiPostMock(...args),
}));

import {
  hydrateUIPrefsFromDisk,
  installUIPrefsDiskBridge,
  readJsonPref,
  writeJsonPref,
} from '../uiPrefsSync';

describe('uiPrefsSync', () => {
  beforeEach(() => {
    window.localStorage.clear();
    apiGetMock.mockReset();
    apiPostMock.mockReset();
    apiPostMock.mockResolvedValue({ ok: true });
    vi.useRealTimers();
  });

  it('hydrates ohlao_* preferences from disk without echoing back POST', async () => {
    apiGetMock.mockResolvedValueOnce({
      ok: true,
      prefs: {
        ohlao_nav_state_v1: JSON.stringify({ activeTab: 'providers' }),
        unrelated_secret_key: 'should-be-ignored',
      },
    });

    await hydrateUIPrefsFromDisk(200);

    expect(window.localStorage.getItem('ohlao_nav_state_v1')).toBe(
      JSON.stringify({ activeTab: 'providers' }),
    );
    expect(window.localStorage.getItem('unrelated_secret_key')).toBeNull();
    expect(apiPostMock).not.toHaveBeenCalled();
  });

  it('mirrors ohlao_* localStorage mutations to /api/ui-prefs with debounce and ignores other keys', async () => {
    vi.useFakeTimers();
    installUIPrefsDiskBridge();

    window.localStorage.setItem('ohlao_test_pref', 'v1');
    window.localStorage.setItem('non_ohlao_temp', 'ignore-me');

    expect(apiPostMock).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(300);

    expect(apiPostMock).toHaveBeenCalledTimes(1);
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/ui-prefs',
      { set: { ohlao_test_pref: 'v1' }, delete: [] },
      undefined,
    );

    apiPostMock.mockClear();
    window.localStorage.removeItem('ohlao_test_pref');
    await vi.advanceTimersByTimeAsync(300);

    expect(apiPostMock).toHaveBeenCalledTimes(1);
    expect(apiPostMock).toHaveBeenCalledWith(
      '/api/ui-prefs',
      { set: {}, delete: ['ohlao_test_pref'] },
      undefined,
    );
  });

  it('readJsonPref and writeJsonPref roundtrip safely and handle corrupt JSON', () => {
    writeJsonPref('ohlao_roundtrip_test', { layout: 'list', sort: 'balance' });
    expect(readJsonPref('ohlao_roundtrip_test', { layout: 'grid', sort: 'active' })).toEqual({
      layout: 'list',
      sort: 'balance',
    });

    window.localStorage.setItem('ohlao_corrupt_test', '{broken-json');
    expect(readJsonPref('ohlao_corrupt_test', { ok: true })).toEqual({ ok: true });
  });
});
