import React, { useCallback, useEffect, useMemo, useState } from 'react';
import {
  FileText,
  FolderOpen,
  Network,
  RefreshCw,
  Save,
  Sparkles,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  MemoryRuleTargetReadResponse,
  NativeMemoryFileItem,
  NativeMemoryListResponse,
  NativeMemoryReadResponse,
  PlatformInfo,
} from '@/shared/types';

interface HooksStateResp {
  ok?: boolean;
  rehydrate?: Record<string, unknown>;
}

export function ClientZoneMemoryTab({
  platform,
  memoryClientId,
}: {
  platform: PlatformInfo;
  memoryClientId: string;
}) {
  const { openMemorySection, pushToast, appendLog } = useApp();

  const [ruleData, setRuleData] = useState<MemoryRuleTargetReadResponse | null>(null);
  const [ruleDraft, setRuleDraft] = useState('');
  const [ruleLoading, setRuleLoading] = useState(false);
  const [ruleSaving, setRuleSaving] = useState(false);

  const [rehydrateOn, setRehydrateOn] = useState(false);
  const [rehydrateBusy, setRehydrateBusy] = useState(false);

  const [nativeItems, setNativeItems] = useState<NativeMemoryFileItem[]>([]);
  const [nativeLoading, setNativeLoading] = useState(false);
  const [selectedPath, setSelectedPath] = useState('');
  const [previewText, setPreviewText] = useState('');
  const [previewLoading, setPreviewLoading] = useState(false);

  const loadAll = useCallback(async () => {
    setRuleLoading(true);
    setNativeLoading(true);
    try {
      const [ruleRes, hookRes, nativeRes] = await Promise.all([
        apiGet<MemoryRuleTargetReadResponse>(`/api/memory/rules/read?target=${encodeURIComponent(memoryClientId)}`).catch(() => null),
        apiGet<HooksStateResp>('/api/hooks/state').catch(() => null),
        apiGet<NativeMemoryListResponse>('/api/memory/native').catch(() => null),
      ]);
      if (ruleRes && ruleRes.ok !== false) {
        setRuleData(ruleRes);
        setRuleDraft(ruleRes.rawContent ?? '');
      }
      if (hookRes?.rehydrate) {
        setRehydrateOn(Boolean(hookRes.rehydrate[memoryClientId]));
      }
      if (nativeRes?.items) {
        const filtered = nativeRes.items.filter(
          (it) => String(it.clientId || '').toLowerCase() === memoryClientId.toLowerCase(),
        );
        setNativeItems(filtered);
        setSelectedPath((prev) =>
          prev && filtered.some((x) => x.path === prev) ? prev : (filtered[0]?.path ?? ''),
        );
      }
    } finally {
      setRuleLoading(false);
      setNativeLoading(false);
    }
  }, [memoryClientId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (!selectedPath) {
      setPreviewText('');
      return;
    }
    let cancelled = false;
    setPreviewLoading(true);
    apiGet<NativeMemoryReadResponse>(`/api/memory/native/read?path=${encodeURIComponent(selectedPath)}`)
      .then((res) => {
        if (!cancelled) setPreviewText(res?.content ?? '');
      })
      .catch(() => {
        if (!cancelled) setPreviewText('');
      })
      .finally(() => {
        if (!cancelled) setPreviewLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedPath]);

  const handleSaveRule = async () => {
    setRuleSaving(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/rules/write-target', {
        target: memoryClientId,
        content: ruleDraft,
      });
      if (res && res.ok === false) throw new Error(res.error || '保存失败');
      appendLog(`已保存 ${platform.name} 规则文件`, 'ok');
      pushToast({ text: `已保存 ${platform.name} 原生规则文件`, tone: 'ok' });
      await loadAll();
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setRuleSaving(false);
    }
  };

  const handleToggleRehydrate = async () => {
    setRehydrateBusy(true);
    const next = !rehydrateOn;
    setRehydrateOn(next);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/hooks/toggle', {
        kind: 'rehydrate',
        target: memoryClientId,
        enable: next,
        enabled: next,
      });
      if (res && res.ok === false) throw new Error(res.error || '切换失败');
      pushToast({ text: `${platform.name} 压缩后记忆回灌${next ? '已启用' : '已关闭'}`, tone: 'ok' });
    } catch (err) {
      setRehydrateOn(!next);
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setRehydrateBusy(false);
    }
  };

  const dirty = ruleDraft !== (ruleData?.rawContent ?? '');
  const selectedItem = useMemo(
    () => nativeItems.find((x) => x.path === selectedPath) ?? null,
    [nativeItems, selectedPath],
  );

  return (
    <div className="cz-stack">
      {/* Rehydrate hook & Cross-client Graph bridge */}
      <div className="cz-card-bar">
        <div className="cz-card-bar-meta">
          <div className="cz-card-bar-title">
            <Sparkles size={15} strokeWidth={1.9} />
            <span>{platform.name} 记忆回灌钩子</span>
            <UiBadge variant="dot" tone={rehydrateOn ? 'success' : 'neutral'}>
              {rehydrateOn ? '已启用' : '未启用'}
            </UiBadge>
          </div>
          <div className="cz-card-bar-sub">长对话压缩后自动回灌上下文要点，避免失忆</div>
        </div>
        <div className="cz-btn-row">
          <UiButton
            variant={rehydrateOn ? 'outline' : 'primary'}
            size="sm"
            loading={rehydrateBusy}
            onClick={() => void handleToggleRehydrate()}
          >
            {rehydrateOn ? '停用回灌' : '一键启用'}
          </UiButton>
          <UiButton variant="outline" size="sm" onClick={() => openMemorySection('graph')}>
            <Network size={13} />
            <span>跨端知识图谱</span>
          </UiButton>
        </div>
      </div>

      {/* Native Rule Editor for this Client */}
      <section className="cz-section">
        <div className="cz-section-head">
          <div className="cz-section-title">
            <FileText size={14} strokeWidth={1.9} />
            <span>{ruleData?.name || `${platform.name} 规则文件`}</span>
            {ruleData?.path && <span className="cz-mono-sm">{ruleData.path}</span>}
          </div>
          <div className="cz-btn-row">
            <UiButton
              variant="outline"
              size="sm"
              onClick={() => void apiPost('/api/memory/rules/open', { target: memoryClientId })}
            >
              <FolderOpen size={13} />
              <span>打开目录</span>
            </UiButton>
            <UiButton variant="outline" size="sm" onClick={() => openMemorySection('rules')}>
              多端群发
            </UiButton>
            <UiButton
              variant="primary"
              size="sm"
              disabled={!dirty}
              loading={ruleSaving}
              onClick={() => void handleSaveRule()}
            >
              <Save size={13} />
              <span>保存规则</span>
            </UiButton>
          </div>
        </div>

        <textarea
          className="cz-rule-editor"
          value={ruleDraft}
          onChange={(e) => setRuleDraft(e.target.value)}
          placeholder={ruleLoading ? '正在加载规则文件…' : `编辑 ${platform.name} 的全局规则内容…`}
          spellCheck={false}
        />
      </section>

      {/* Local Persistent Memory for this Client */}
      <section className="cz-section">
        <div className="cz-section-head">
          <div className="cz-section-title">
            <span>{platform.name} 本地持久记忆</span>
            <UiBadge variant="quiet" tone="neutral">{nativeItems.length} 条</UiBadge>
          </div>
          <div className="cz-btn-row">
            <UiButton
              variant="outline"
              size="sm"
              onClick={() => void apiPost('/api/memory/native/open', { clientId: memoryClientId })}
            >
              <FolderOpen size={13} />
              <span>打开记忆目录</span>
            </UiButton>
            <UiButton variant="ghost" size="sm" loading={nativeLoading} onClick={() => void loadAll()}>
              {!nativeLoading && <RefreshCw size={13} />}
            </UiButton>
          </div>
        </div>

        {nativeItems.length === 0 && !nativeLoading ? (
          <UiEmptyState title={`暂未扫描到 ${platform.name} 本地持久记忆`} />
        ) : (
          <div className="cz-mem-split">
            <div className="cz-mem-list">
              {nativeItems.map((it) => (
                <button
                  key={it.path}
                  type="button"
                  className={`cz-mem-row${it.path === selectedPath ? ' active' : ''}`}
                  onClick={() => setSelectedPath(it.path)}
                >
                  <span className="cz-mem-name">{it.title || it.name}</span>
                  <span className="cz-mem-rel">{it.relPath}</span>
                </button>
              ))}
            </div>
            <div className="cz-mem-preview">
              {selectedItem && (
                <div className="cz-mem-preview-head">
                  <span className="cz-mem-preview-title">{selectedItem.title || selectedItem.name}</span>
                  <UiButton
                    variant="ghost"
                    size="sm"
                    onClick={() => void apiPost('/api/memory/native/open', { path: selectedItem.path })}
                  >
                    <FolderOpen size={12} />
                    <span>定位</span>
                  </UiButton>
                </div>
              )}
              <pre className="cz-mem-preview-body">
                {previewLoading ? '读取中…' : (previewText || '无文本内容')}
              </pre>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
