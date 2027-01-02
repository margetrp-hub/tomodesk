import React, { useEffect, useMemo, useState } from 'react';
import { Eye, EyeOff, X } from 'lucide-react';
import { UiButton } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import { apiPost, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { ClaudeSlots, KeyEntry } from '@/shared/types';
import '@/shared/styles/CredentialModals.css';

const MODEL_SUPPORTED = new Set([
  'codex',
  'claude',
  'gemini',
  'opencode',
  'pi',
  'openclaw',
  'droid',
  'qwen',
  'codebuddy',
  'kimi',
  'aider',
  'zed',
  'roo-code',
  'cherry',
  'nisoo',
]);

const PROTO_OPTIONS = [
  { id: 'all', label: '全协议分流' },
  { id: 'openai', label: 'OpenAI Chat' },
  { id: 'responses', label: 'Responses' },
  { id: 'anthropic', label: 'Anthropic' },
  { id: 'gemini', label: 'Gemini' },
];

function norm(v?: string): string {
  return String(v ?? '').trim().replace(/\/+$/, '').toLowerCase();
}

export function CcsKeyModal() {
  const {
    state,
    ccsKeyModal,
    closeCcsKeyModal,
    openCloudAccountModal,
    refreshState,
    pushToast,
  } = useApp();

  const existing: KeyEntry | null = useMemo(() => {
    if (ccsKeyModal.mode !== 'edit' || !ccsKeyModal.keyId) return null;
    return (state?.keys ?? []).find((k) => k.id === ccsKeyModal.keyId) ?? null;
  }, [ccsKeyModal.mode, ccsKeyModal.keyId, state?.keys]);

  const platform = useMemo(() => {
    if (!ccsKeyModal.platformId) return null;
    return (state?.platforms ?? []).find((p) => p.id === ccsKeyModal.platformId) ?? null;
  }, [ccsKeyModal.platformId, state?.platforms]);

  const groupOptions = useMemo(() => {
    const out: Array<{ value: string; label: string }> = [];
    const seen = new Set<string>();
    const add = (val?: string, lbl?: string) => {
      const k = String(val ?? '').trim().toLowerCase();
      if (!k || k === 'multi' || seen.has(k)) return;
      seen.add(k);
      out.push({ value: k, label: lbl || `${k} 分组` });
    };
    for (const g of state?.accountGroups ?? []) {
      const plat = g.platform || g.groupPlatform;
      const mult = typeof g.rateMultiplier === 'number' ? ` (${g.rateMultiplier}×)` : '';
      add(plat, `${g.name || plat}${mult}`);
    }
    for (const p of state?.platforms ?? []) {
      if (p.requiredGroup && p.requiredGroup !== 'multi') {
        add(p.requiredGroup, p.requiredGroupLabel || `${p.requiredGroup} 分组`);
      }
    }
    for (const k of state?.keys ?? []) {
      if (k.groupPlatform) add(k.groupPlatform, k.groupName || `${k.groupPlatform} 分组`);
    }
    return out;
  }, [state?.accountGroups, state?.platforms, state?.keys]);

  const [preset, setPreset] = useState<string>('official');
  const [customUrl, setCustomUrl] = useState<string>('');
  const [label, setLabel] = useState<string>('');
  const [secret, setSecret] = useState<string>('');
  const [showSecret, setShowSecret] = useState<boolean>(false);
  const [model, setModel] = useState<string>('');
  const [modelsList, setModelsList] = useState<string[]>([]);
  const [protocol, setProtocol] = useState<string>('all');
  const [slots, setSlots] = useState<ClaudeSlots>({});
  const [groupPlatform, setGroupPlatform] = useState<string>('');
  const [ownerPlatform, setOwnerPlatform] = useState<string>('');
  const [note, setNote] = useState<string>('');
  const [nominalMult, setNominalMult] = useState<string>('');
  const [quotaCnyRate, setQuotaCnyRate] = useState<string>('');
  const [fetchingModels, setFetchingModels] = useState<boolean>(false);
  const [saving, setSaving] = useState<'none' | 'save' | 'apply'>('none');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  // Initialize form whenever modal opens
  useEffect(() => {
    if (!ccsKeyModal.open) return;
    setFeedback(null);
    setShowSecret(false);
    setModelsList([]);
    setSecret('');

    const customSites = state?.customSites ?? [];
    const officialNorms = new Set([...(state?.officialSites ?? []), ...(state?.endpoints ?? [])].map(norm));
    const initBase = (existing?.baseUrl ?? '').trim();

    if (!initBase || (officialNorms.has(norm(initBase)) && !customSites.some((u) => norm(u) === norm(initBase)))) {
      setPreset('official');
      setCustomUrl('');
    } else if (customSites.some((u) => norm(u) === norm(initBase))) {
      setPreset(initBase);
      setCustomUrl(initBase);
    } else {
      setPreset('custom');
      setCustomUrl(initBase);
    }

    setLabel(existing ? existing.label || '' : platform ? `${platform.name} 主力` : '');
    setModel(existing?.model ?? '');
    setProtocol(existing?.protocol || platform?.protocol || 'all');
    setSlots(existing?.claudeSlots ?? {});
    setNote(existing?.note ?? '');
    setNominalMult(existing?.nominalMultiplier ? String(existing.nominalMultiplier) : '');
    setQuotaCnyRate(existing?.quotaCnyRate ? String(existing.quotaCnyRate) : '');

    const initGrp = existing
      ? String(existing.groupPlatform ?? '').trim().toLowerCase()
      : platform?.requiredGroup && platform.requiredGroup !== 'multi'
        ? platform.requiredGroup.toLowerCase()
        : '';
    setGroupPlatform(initGrp);
    setOwnerPlatform(
      (platform?.id || existing?.ownerPlatform || '').trim().toLowerCase(),
    );
  }, [ccsKeyModal.open, ccsKeyModal.mode, ccsKeyModal.keyId, ccsKeyModal.platformId, existing, platform, state]);

  if (!ccsKeyModal.open) return null;

  const isEdit = ccsKeyModal.mode === 'edit' && Boolean(existing);
  const customSites = state?.customSites ?? [];
  const officialPreview = cleanHost(state?.endpoint || state?.officialSites?.[0]);
  const showModelField = !platform || MODEL_SUPPORTED.has(platform.id);
  const showProtoField = Boolean(platform?.supportsProto) || Boolean(existing?.protocol);
  const showClaudeSlots =
    platform?.id === 'claude' || Boolean(existing?.claudeSlots && Object.keys(existing.claudeSlots).length > 0);

  const effectiveBaseUrl =
    preset === 'official' ? '' : preset === 'custom' ? customUrl.trim() : preset;

  const groupBadgeText = platform?.requiredGroupLabel
    ? platform.requiredGroupLabel.replace(/分组$/, '组')
    : existing?.groupName || '';

  const selectedGroupName =
    groupOptions.find((o) => o.value === groupPlatform)?.label || (groupPlatform ? `${groupPlatform} 分组` : '');

  const handleFetchModels = async () => {
    const payload: Record<string, unknown> = {
      platform: platform?.id || 'codex',
    };
    if (secret.trim()) payload.key = secret.trim();
    else if (isEdit && existing) payload.keyId = existing.id;
    if (effectiveBaseUrl) payload.baseUrl = effectiveBaseUrl;

    if (!payload.key && !payload.keyId) {
      setFeedback({ text: '请先粘贴 API Key 后再拉取可用模型', tone: 'err' });
      return;
    }

    setFetchingModels(true);
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; models?: string[]; error?: string }>(
        '/api/platform/models',
        payload,
      );
      const list = Array.isArray(res.models) ? res.models : [];
      setModelsList(list);
      if (!model.trim() && list.length > 0) setModel(list[0]);
      setFeedback({ text: `已实时拉取 ${list.length} 个可用模型`, tone: 'ok' });
    } catch (err) {
      setFeedback({
        text: `拉取模型失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setFetchingModels(false);
    }
  };

  const handleFillSlots = (e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    const m = model.trim();
    if (!m) {
      setFeedback({ text: '请先输入或拉取默认模型', tone: 'err' });
      return;
    }
    setSlots({ opus: m, sonnet: m, haiku: m, smallFast: m });
    setFeedback({ text: `已将 ${m} 同步填入 4 个槽位`, tone: 'ok' });
  };

  const handleSubmit = async (applyNow: boolean) => {
    if (!isEdit && !secret.trim()) {
      setFeedback({ text: '请粘贴 API Key（sk-...）', tone: 'err' });
      return;
    }
    if (preset === 'custom' && !effectiveBaseUrl) {
      setFeedback({ text: '请输入自定义站点的公网 HTTPS 地址', tone: 'err' });
      return;
    }

    setSaving(applyNow ? 'apply' : 'save');
    setFeedback(null);

    try {
      const cleanSlots: ClaudeSlots | undefined =
        showClaudeSlots && (slots.opus || slots.sonnet || slots.haiku || slots.smallFast)
          ? {
              opus: slots.opus?.trim() || '',
              sonnet: slots.sonnet?.trim() || '',
              haiku: slots.haiku?.trim() || '',
              smallFast: slots.smallFast?.trim() || '',
            }
          : undefined;

      let savedId = existing?.id ?? '';

      const parsedNominal = Number(nominalMult);
      const parsedCnyRate = Number(quotaCnyRate);
      const nominalMultiplier = Number.isFinite(parsedNominal) && parsedNominal > 0 ? parsedNominal : 0;
      const quotaRate = Number.isFinite(parsedCnyRate) && parsedCnyRate > 0 ? parsedCnyRate : 0;

      const resolvedOwner = (ownerPlatform || platform?.id || '').trim().toLowerCase();

      if (isEdit && existing) {
        const payload: Record<string, unknown> = {
          id: existing.id,
          label: label.trim(),
          ownerPlatform: resolvedOwner,
          groupPlatform,
          groupName: selectedGroupName,
          baseUrl: effectiveBaseUrl,
          model: model.trim(),
          protocol: showProtoField ? protocol : '',
          note: note.trim(),
          nominalMultiplier,
          quotaCnyRate: quotaRate,
        };
        if (secret.trim()) payload.key = secret.trim();
        if (cleanSlots) payload.claudeSlots = cleanSlots;
        await apiPost('/api/key/update', payload);
      } else {
        const payload: Record<string, unknown> = {
          key: secret.trim(),
          label: label.trim(),
          ownerPlatform: resolvedOwner,
          groupPlatform,
          groupName: selectedGroupName,
          baseUrl: effectiveBaseUrl,
          model: model.trim(),
          protocol: showProtoField ? protocol : '',
          note: note.trim(),
          nominalMultiplier,
          quotaCnyRate: quotaRate,
        };
        if (cleanSlots) payload.claudeSlots = cleanSlots;
        // CRITICAL: Only bindPlatform when applyNow is true ("保存并启用"), NEVER on "仅保存"
        if (applyNow && platform) {
          payload.bindPlatform = platform.id;
        }
        const added = await apiPost<{ id?: string }>('/api/key/add', payload);
        savedId = added.id ?? '';
      }

      if (applyNow && platform && savedId) {
        if (platform.id === 'antigravity') {
          await apiPost('/api/mode', { mode: 'gateway' });
          await apiPost('/api/platform/bind-key', { platform: 'antigravity', keyId: savedId });
        } else {
          const appPayload: Record<string, unknown> = { platform: platform.id, keyId: savedId };
          if (platform.id === 'magpie') {
            appPayload.magpieMode = 'deeplink';
            appPayload.includeKey = true;
          }
          await apiPost('/api/platform/apply', appPayload);
        }
      }

      await refreshState();
      closeCcsKeyModal();
      pushToast({
        text: applyNow && platform
          ? `已保存并为 ${platform.name} 启用「${label.trim() || '新凭证'}」`
          : `已保存凭证「${label.trim() || '新凭证'}」`,
        tone: 'ok',
      });
    } catch (err) {
      setFeedback({
        text: `保存失败：${err instanceof Error ? err.message : String(err)}`,
        tone: 'err',
      });
    } finally {
      setSaving('none');
    }
  };

  return (
    <div
      className="ohlao-modal-backdrop is-top-anchored"
      role="dialog"
      aria-modal="true"
      aria-label={isEdit ? '编辑 API Key' : '添加 API Key'}
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) closeCcsKeyModal();
      }}
    >
      <div className="ohlao-modal-card">
        <div className="ohlao-modal-head">
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0, flexWrap: 'wrap' }}>
            {platform && <PlatformLogo id={platform.id} size={18} />}
            <div className="ohlao-modal-title">
              {isEdit
                ? `编辑 API Key · ${existing?.label || existing?.mask || ''}`
                : platform
                  ? `添加 ${platform.name} API Key`
                  : '添加 API Key'}
            </div>
            {groupBadgeText && (
              <span className="ohlao-side-count">{groupBadgeText}</span>
            )}
          </div>
          <button type="button" className="ohlao-icon-btn" aria-label="关闭" onClick={closeCcsKeyModal}>
            <X size={15} />
          </button>
        </div>

        <div className="ohlao-modal-body">
          {/* Supplier Preset Pills */}
          <div className="cm-field">
            <div className="cm-field-head">
              <span className="cm-label">中转站点预设</span>
              <span className="cm-hint">
                {preset === 'official'
                  ? officialPreview
                    ? `默认优选 ${officialPreview}`
                    : '默认走自动优选节点'
                  : preset === 'custom'
                    ? '填写公网 HTTPS 根地址'
                    : preset}
              </span>
            </div>
            <div className="cm-pills" role="radiogroup" aria-label="中转 API 站点">
              <button
                type="button"
                role="radio"
                aria-checked={preset === 'official'}
                className={`cm-pill-btn${preset === 'official' ? ' active' : ''}`}
                onClick={() => setPreset('official')}
              >
                默认中转站点
              </button>
              {customSites.map((u) => (
                <button
                  key={u}
                  type="button"
                  role="radio"
                  aria-checked={preset === u}
                  className={`cm-pill-btn${preset === u ? ' active' : ''}`}
                  onClick={() => setPreset(u)}
                >
                  {cleanHost(u) || u}
                </button>
              ))}
              <button
                type="button"
                role="radio"
                aria-checked={preset === 'custom'}
                className={`cm-pill-btn${preset === 'custom' ? ' active' : ''}`}
                onClick={() => setPreset('custom')}
              >
                自定义站点
              </button>
            </div>
          </div>

          {preset === 'custom' && (
            <div className="cm-field">
              <label className="cm-label" htmlFor="ccs-base-url">
                API 地址 (HTTPS)
              </label>
              <input
                id="ccs-base-url"
                type="url"
                className="cm-input mono"
                value={customUrl}
                onChange={(e) => setCustomUrl(e.target.value)}
                placeholder="https://your-sub2api.example.com"
                autoComplete="off"
                spellCheck={false}
              />
            </div>
          )}

          {/* Config Name */}
          <div className="cm-field">
            <label className="cm-label" htmlFor="ccs-label">
              配置名称
            </label>
            <input
              id="ccs-label"
              type="text"
              className="cm-input"
              value={label}
              onChange={(e) => setLabel(e.target.value)}
              placeholder="如 主力分组 / 团队编程组"
              autoComplete="off"
              spellCheck={false}
            />
          </div>

          {/* API Key */}
          <div className="cm-field">
            <div className="cm-field-head">
              <label className="cm-label" htmlFor="ccs-secret">
                API Key
              </label>
              <button
                type="button"
                className="wb-link-btn"
                style={{ height: 22, padding: '0 6px', fontSize: 12 }}
                onClick={() => {
                  closeCcsKeyModal();
                  openCloudAccountModal('cloud');
                }}
              >
                去云端账号新建
              </button>
            </div>
            <div className="cm-input-wrap">
              <input
                id="ccs-secret"
                type={showSecret ? 'text' : 'password'}
                className="cm-input mono with-eye"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                placeholder={isEdit ? '留空保持原密钥不变，输入新 sk-... 可替换' : '粘贴 sk-...（本地加密保存）'}
                autoComplete="off"
                spellCheck={false}
              />
              <button
                type="button"
                className="cm-eye-btn"
                aria-label={showSecret ? '隐藏密钥' : '显示密钥'}
                onClick={() => setShowSecret((v) => !v)}
              >
                {showSecret ? <EyeOff size={14} /> : <Eye size={14} />}
              </button>
            </div>
          </div>

          {/* Conditional Multi-Protocol Pills */}
          {showProtoField && (
            <div className="cm-field">
              <span className="cm-label">接口协议</span>
              <div className="cm-pills">
                {PROTO_OPTIONS.map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    className={`cm-pill-btn${protocol === opt.id ? ' active' : ''}`}
                    onClick={() => setProtocol(opt.id)}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>
          )}

          {/* Conditional Claude Code 4-Slot Models */}
          {showClaudeSlots && (
            <details
              className="cm-details"
              open={Boolean(slots.opus || slots.sonnet || slots.haiku || slots.smallFast)}
            >
              <summary>
                <span>4 槽位模型配置（Opus / Sonnet / Haiku / SmallFast）</span>
                <UiButton variant="outline" size="sm" onClick={handleFillSlots}>
                  填全槽位
                </UiButton>
              </summary>
              <div className="cm-details-body">
                <div className="cm-slots-grid">
                  {(['opus', 'sonnet', 'haiku', 'smallFast'] as const).map((slotKey) => (
                    <label key={slotKey} className="cm-slot-item">
                      <span>{slotKey === 'smallFast' ? 'SmallFast' : slotKey.charAt(0).toUpperCase() + slotKey.slice(1)}</span>
                      <input
                        type="text"
                        list="ccs-react-model-list"
                        className="cm-input mono"
                        value={slots[slotKey] ?? ''}
                        onChange={(e) => setSlots((prev) => ({ ...prev, [slotKey]: e.target.value }))}
                        placeholder="留空沿用默认"
                        spellCheck={false}
                      />
                    </label>
                  ))}
                </div>
              </div>
            </details>
          )}

          {/* Discreet Group, Optional Model Override, Cost Baseline & Note Disclosure */}
          <details className="cm-details" open={!platform && !isEdit}>
            <summary>
              <span>分组、高级选项与备注</span>
              <span className="cm-hint">{selectedGroupName || '选填'}</span>
            </summary>
            <div className="cm-details-body">
              {showModelField && (
                <div className="cm-field">
                  <div className="cm-field-head">
                    <label className="cm-label" htmlFor="ccs-model">
                      默认模型（选填，留空由客户端自行选择）
                    </label>
                  </div>
                  <div className="cm-inline-row">
                    <input
                      id="ccs-model"
                      type="text"
                      list="ccs-react-model-list"
                      className="cm-input mono"
                      style={{ flex: 1 }}
                      value={model}
                      onChange={(e) => setModel(e.target.value)}
                      placeholder="留空不锁定模型"
                      autoComplete="off"
                      spellCheck={false}
                    />
                    <datalist id="ccs-react-model-list">
                      {modelsList.map((m) => (
                        <option key={m} value={m} />
                      ))}
                    </datalist>
                    <UiButton
                      variant="outline"
                      size="sm"
                      loading={fetchingModels}
                      onClick={() => void handleFetchModels()}
                    >
                      拉取模型
                    </UiButton>
                  </div>
                </div>
              )}
              {(!platform || isEdit) && (
                <div className="cm-field">
                  <label className="cm-label" htmlFor="ccs-owner-plat">
                    所属客户端（按端隔离，不跨端混用）
                  </label>
                  <select
                    id="ccs-owner-plat"
                    className="cm-select"
                    value={ownerPlatform}
                    onChange={(e) => setOwnerPlatform(e.target.value)}
                  >
                    {(state?.platforms ?? []).map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.name}
                      </option>
                    ))}
                    <option value="">暂未归属（仅在供应商库显示）</option>
                  </select>
                </div>
              )}
              <div className="cm-field">
                <label className="cm-label" htmlFor="ccs-group">
                  sub2api 分组
                </label>
                <select
                  id="ccs-group"
                  className="cm-select"
                  value={groupPlatform}
                  onChange={(e) => setGroupPlatform(e.target.value)}
                >
                  {groupOptions.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.label}
                    </option>
                  ))}
                  <option value="">未指定分组</option>
                </select>
              </div>
              <div className="cm-slots-grid">
                <label className="cm-slot-item">
                  <span>标称倍率（默认 1.0x）</span>
                  <input
                    type="number"
                    step="0.05"
                    min="0"
                    className="cm-input mono"
                    value={nominalMult}
                    onChange={(e) => setNominalMult(e.target.value)}
                    placeholder="1.0"
                  />
                </label>
                <label className="cm-slot-item">
                  <span>购入汇率（¥ / $1 额度）</span>
                  <input
                    type="number"
                    step="0.05"
                    min="0"
                    className="cm-input mono"
                    value={quotaCnyRate}
                    onChange={(e) => setQuotaCnyRate(e.target.value)}
                    placeholder="如 1.5（选填）"
                  />
                </label>
              </div>
              <div className="cm-field">
                <label className="cm-label" htmlFor="ccs-note">
                  补充备注（选填）
                </label>
                <input
                  id="ccs-note"
                  type="text"
                  className="cm-input"
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  placeholder="如：仅用于重构任务 / 备用额度"
                  autoComplete="off"
                />
              </div>
            </div>
          </details>

          {feedback && (
            <div className={`cm-feedback ${feedback.tone}`} role="status">
              {feedback.text}
            </div>
          )}
        </div>

        <div className="ohlao-modal-foot">
          <UiButton variant="ghost" size="sm" onClick={closeCcsKeyModal}>
            取消
          </UiButton>
          {platform && (
            <UiButton
              variant="outline"
              size="sm"
              loading={saving === 'save'}
              disabled={saving !== 'none'}
              onClick={() => void handleSubmit(false)}
            >
              仅保存
            </UiButton>
          )}
          <UiButton
            variant="primary"
            size="sm"
            loading={saving === 'apply'}
            disabled={saving !== 'none'}
            onClick={() => void handleSubmit(Boolean(platform))}
          >
            {platform ? (isEdit ? '保存并写入生效' : '保存并启用') : isEdit ? '保存修改' : '保存凭证'}
          </UiButton>
        </div>
      </div>
    </div>
  );
}
