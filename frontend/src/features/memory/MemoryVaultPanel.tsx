import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  BookMarked,
  Check,
  Download,
  FolderOpen,
  Languages,
  Link2,
  Loader2,
  Pin,
  PinOff,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  Send,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState, UiSkeleton } from '@ai-design-system/react/core';
import { ConfirmDeleteButton } from '@/shared/ui/ConfirmDeleteButton';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';

export interface VaultMemoryItem {
  id: string;
  title: string;
  category: string;
  scope: string;
  content: string;
  tags: string[];
  links: string[];
  pinned: boolean;
  source: string;
  path: string;
  estTokens: number;
  updatedAt: number;
}

interface VaultListResponse {
  ok?: boolean;
  vaultDir?: string;
  items?: VaultMemoryItem[];
  count?: number;
  pinnedCount?: number;
  totalTokens?: number;
}

interface TranslatedVaultNote {
  title: string;
  content: string;
  targetLang: 'zh-CN' | 'en';
  model: string;
}

interface VaultTranslateResponse {
  ok?: boolean;
  title?: string;
  content?: string;
  targetLang?: string;
  model?: string;
  error?: string;
}

const CATEGORIES = [
  { id: 'all', label: '全部' },
  { id: 'preference', label: '个人偏好' },
  { id: 'project', label: '项目约定' },
  { id: 'decision', label: '避坑决策' },
  { id: 'workflow', label: '工作流' },
  { id: 'fact', label: '长期事实' },
] as const;

const CATEGORY_LABEL: Record<string, string> = {
  preference: '个人偏好',
  project: '项目约定',
  decision: '避坑决策',
  workflow: '工作流',
  fact: '长期事实',
};

const SCOPE_OPTIONS = [
  { id: 'global', label: '全端通用' },
  { id: 'client:claude', label: '仅 Claude Code' },
  { id: 'client:codex', label: '仅 Codex' },
  { id: 'client:antigravity', label: '仅 Antigravity' },
  { id: 'client:cursor', label: '仅 Cursor' },
  { id: 'client:gemini', label: '仅 Gemini CLI' },
  { id: 'client:opencode', label: '仅 OpenCode' },
] as const;

function formatScope(scope: string): string {
  const hit = SCOPE_OPTIONS.find((s) => s.id === scope);
  if (hit) return hit.label;
  if (scope.startsWith('client:')) return `仅 ${scope.slice(7)}`;
  if (scope.startsWith('project:')) return `项目 ${scope.slice(8)}`;
  return '全端通用';
}

function fmtShortTime(ts?: number): string {
  if (!ts || !Number.isFinite(ts)) return '';
  const d = new Date(ts * 1000);
  if (Number.isNaN(d.getTime())) return '';
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
}

function estimateTokens(text: string): { chars: number; tokens: number } {
  const trimmed = text.trim();
  if (!trimmed) return { chars: 0, tokens: 0 };
  let cjk = 0;
  let other = 0;
  for (const ch of trimmed) {
    const code = ch.codePointAt(0) ?? 0;
    if (code >= 0x4e00 && code <= 0x9fff) cjk++;
    else other++;
  }
  return { chars: trimmed.length, tokens: Math.max(1, Math.round(cjk * 0.65 + other * 0.28)) };
}

function parseTagsInput(raw: string): string[] {
  return Array.from(
    new Set(
      raw
        .split(/[,，\s]+/)
        .map((s) => s.trim().replace(/^#/, ''))
        .filter(Boolean),
    ),
  );
}

const MACHINE_META_LINE_RE =
  /^(?:thread_id|session_id|rollout_id|rollout_path|session_path|file_path|archive_path|conversation_id|trace_id|id|uuid|cwd|workdir|workspace|git_branch|branch|model|provider|source|client|created_at|updated_at|timestamp|tags|scope|category|pinned)\s*:/i;

function humanizeMemoryTitle(rawTitle: string, content: string): string {
  const t = (rawTitle || '').trim();
  const tsSlugMatch = t.match(/^\d{4}-\d{2}-\d{2}T\d{2}-\d{2}-\d{2}-[A-Za-z0-9]{2,10}[-_](.+)$/);
  if (tsSlugMatch) {
    // Prefer an explicit Markdown H1/H2 title inside the note if present
    const lines = content.split(/\r?\n/);
    let inFm = false;
    for (let i = 0; i < lines.length; i++) {
      const s = lines[i].trim();
      if (i === 0 && s === '---') {
        inFm = true;
        continue;
      }
      if (inFm) {
        if (s === '---') inFm = false;
        continue;
      }
      const h = s.match(/^#{1,2}\s+(.+)$/);
      if (h && h[1].trim() && !MACHINE_META_LINE_RE.test(h[1].trim())) {
        return h[1].trim();
      }
      if (s && !MACHINE_META_LINE_RE.test(s)) break;
    }
    return tsSlugMatch[1].replace(/\.md$/i, '').replace(/[_-]+/g, ' ').trim() || t;
  }
  return t.replace(/\.md$/i, '') || '未命名记忆';
}

function firstSnippet(content: string, titleToSkip = ''): string {
  const lines = content.split(/\r?\n/);
  const normTitle = titleToSkip.trim().toLowerCase();
  let inFrontmatter = false;
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i].trim();
    if (i === 0 && raw === '---') {
      inFrontmatter = true;
      continue;
    }
    if (inFrontmatter) {
      if (raw === '---') inFrontmatter = false;
      continue;
    }
    if (!raw || raw === '---' || raw.startsWith('```')) continue;
    const s = raw.replace(/^[#>*\-\s]+/, '').trim();
    if (!s) continue;
    if (MACHINE_META_LINE_RE.test(s)) continue;
    if (normTitle && s.toLowerCase() === normTitle) continue;
    return s.length > 90 ? `${s.slice(0, 90)}…` : s;
  }
  return '';
}

function detectTranslateTarget(title: string, content: string): 'zh-CN' | 'en' {
  const sample = `${title}\n${content}`;
  let cjk = 0;
  let latin = 0;
  for (const ch of sample) {
    const code = ch.codePointAt(0) ?? 0;
    if (code >= 0x4e00 && code <= 0x9fff) cjk++;
    else if ((code >= 0x41 && code <= 0x5a) || (code >= 0x61 && code <= 0x7a)) latin++;
  }
  if (cjk >= 16 && cjk / Math.max(1, cjk + latin) >= 0.35) {
    return 'en';
  }
  return 'zh-CN';
}

export function MemoryVaultPanel() {
  const { pushToast, appendLog } = useApp();

  const [loading, setLoading] = useState(true);
  const [vaultDir, setVaultDir] = useState('');
  const [items, setItems] = useState<VaultMemoryItem[]>([]);
  const [catFilter, setCatFilter] = useState<string>('all');
  const [searchQuery, setSearchQuery] = useState('');

  const [selectedId, setSelectedId] = useState<string>('');
  const [isCreating, setIsCreating] = useState(false);

  const [draftTitle, setDraftTitle] = useState('');
  const [draftCategory, setDraftCategory] = useState('preference');
  const [draftScope, setDraftScope] = useState('global');
  const [draftTagsText, setDraftTagsText] = useState('');
  const [draftPinned, setDraftPinned] = useState(true);
  const [draftContent, setDraftContent] = useState('');

  const [saving, setSaving] = useState(false);
  const [distilling, setDistilling] = useState(false);
  const [syncingPinned, setSyncingPinned] = useState(false);
  const [translating, setTranslating] = useState(false);
  const [showingTranslation, setShowingTranslation] = useState(false);
  const [translationCache, setTranslationCache] = useState<Record<string, TranslatedVaultNote>>({});

  const titleInputRef = useRef<HTMLInputElement | null>(null);

  const applyItemToDraft = useCallback((it: VaultMemoryItem) => {
    setIsCreating(false);
    setSelectedId(it.id);
    setDraftTitle(it.title);
    setDraftCategory(it.category || 'preference');
    setDraftScope(it.scope || 'global');
    setDraftTagsText((it.tags ?? []).join(', '));
    setDraftPinned(Boolean(it.pinned));
    setDraftContent(it.content ?? '');
    setShowingTranslation(false);
  }, []);

  const loadVault = useCallback(
    async (preferId?: string) => {
      setLoading(true);
      try {
        const res = await apiGet<VaultListResponse>('/api/memory/vault');
        const list = Array.isArray(res?.items) ? res.items : [];
        setItems(list);
        if (res?.vaultDir) setVaultDir(res.vaultDir);

        const targetId = preferId ?? selectedId;
        if (targetId) {
          const hit = list.find((x) => x.id === targetId);
          if (hit) {
            applyItemToDraft(hit);
            return;
          }
        }
        if (list.length > 0 && !isCreating) {
          applyItemToDraft(list[0]);
        } else if (list.length === 0) {
          setSelectedId('');
        }
      } catch (e) {
        pushToast({ text: `读取记忆库失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
      } finally {
        setLoading(false);
      }
    },
    [applyItemToDraft, isCreating, pushToast, selectedId],
  );

  useEffect(() => {
    void loadVault();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const pinnedCount = useMemo(() => items.filter((x) => x.pinned).length, [items]);
  const filteredItems = useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return items.filter((it) => {
      if (catFilter !== 'all' && it.category !== catFilter) return false;
      if (!q) return true;
      const hay = `${it.title} ${it.content} ${(it.tags ?? []).join(' ')} ${it.scope}`.toLowerCase();
      return hay.includes(q);
    });
  }, [items, catFilter, searchQuery]);

  const currentItem = useMemo(
    () => (isCreating ? null : items.find((x) => x.id === selectedId) ?? null),
    [isCreating, items, selectedId],
  );

  const targetLang = useMemo(
    () => detectTranslateTarget(draftTitle, draftContent),
    [draftContent, draftTitle],
  );
  const translationCacheKey = useMemo(
    () =>
      `${isCreating ? '__new__' : selectedId}:${targetLang}:${draftTitle.length}:${draftContent.length}:${draftContent.slice(0, 48)}`,
    [draftContent, draftTitle.length, isCreating, selectedId, targetLang],
  );
  const activeTranslation = translationCache[translationCacheKey] ?? null;

  const liveStats = useMemo(
    () => estimateTokens(showingTranslation && activeTranslation ? activeTranslation.content : draftContent),
    [activeTranslation, draftContent, showingTranslation],
  );

  const startNewNote = useCallback(() => {
    setIsCreating(true);
    setSelectedId('');
    setDraftTitle('');
    setDraftCategory(catFilter !== 'all' ? catFilter : 'preference');
    setDraftScope('global');
    setDraftTagsText('');
    setDraftPinned(true);
    setDraftContent('');
    setShowingTranslation(false);
    setTimeout(() => titleInputRef.current?.focus(), 20);
  }, [catFilter]);

  const handleTranslate = useCallback(
    async (force = false) => {
      if (!force && showingTranslation) {
        setShowingTranslation(false);
        return;
      }
      if (!force && activeTranslation) {
        setShowingTranslation(true);
        return;
      }
      if (!draftTitle.trim() && !draftContent.trim()) {
        pushToast({ text: '当前记忆为空，无需翻译', tone: 'warn' });
        return;
      }
      setTranslating(true);
      try {
        const res = await apiPost<VaultTranslateResponse>('/api/memory/vault/translate', {
          title: draftTitle,
          content: draftContent,
          targetLang,
        });
        if (!res?.ok) {
          throw new Error(res?.error || '翻译失败');
        }
        const entry: TranslatedVaultNote = {
          title: res.title ?? draftTitle,
          content: res.content ?? '',
          targetLang: res.targetLang === 'en' ? 'en' : 'zh-CN',
          model: res.model ?? '',
        };
        setTranslationCache((prev) => ({ ...prev, [translationCacheKey]: entry }));
        setShowingTranslation(true);
      } catch (e) {
        pushToast({
          text: e instanceof Error ? e.message : String(e),
          tone: 'err',
          durationMs: 4200,
        });
      } finally {
        setTranslating(false);
      }
    },
    [activeTranslation, draftContent, draftTitle, pushToast, showingTranslation, targetLang, translationCacheKey],
  );

  const handleApplyTranslation = useCallback(() => {
    if (!activeTranslation) return;
    const prevTitle = draftTitle;
    const prevContent = draftContent;
    setDraftTitle(activeTranslation.title);
    setDraftContent(activeTranslation.content);
    setShowingTranslation(false);
    pushToast({
      text: '已将译文填入编辑器，点击「保存记忆」即可落盘',
      tone: 'ok',
      durationMs: 5000,
      undoLabel: '撤回原文',
      onUndo: () => {
        setDraftTitle(prevTitle);
        setDraftContent(prevContent);
      },
    });
  }, [activeTranslation, draftContent, draftTitle, pushToast]);

  const handleSave = useCallback(async () => {
    const title = draftTitle.trim();
    if (!title) {
      pushToast({ text: '请先填写记忆标题', tone: 'warn' });
      titleInputRef.current?.focus();
      return;
    }
    setSaving(true);
    try {
      const res = await apiPost<{ ok?: boolean; item?: VaultMemoryItem; error?: string }>('/api/memory/vault/save', {
        id: isCreating ? '' : selectedId,
        title,
        category: draftCategory,
        scope: draftScope,
        tags: parseTagsInput(draftTagsText),
        pinned: draftPinned,
        content: draftContent,
        source: currentItem?.source || 'manual',
      });
      if (!res?.ok || !res.item) throw new Error(res?.error || '保存记忆失败');
      const saved = res.item;
      setItems((prev) => {
        const rest = prev.filter((x) => x.id !== saved.id);
        return [saved, ...rest].sort((a, b) => {
          if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
          return (b.updatedAt || 0) - (a.updatedAt || 0);
        });
      });
      applyItemToDraft(saved);
      const msg = `已保存记忆「${saved.title}」`;
      appendLog(msg, 'ok');
      pushToast({ text: msg, tone: 'ok' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setSaving(false);
    }
  }, [
    appendLog,
    applyItemToDraft,
    currentItem?.source,
    draftCategory,
    draftContent,
    draftPinned,
    draftScope,
    draftTagsText,
    draftTitle,
    isCreating,
    pushToast,
    selectedId,
  ]);

  const handleTogglePinQuick = useCallback(
    async (it: VaultMemoryItem, e?: React.MouseEvent) => {
      e?.stopPropagation();
      const nextPinned = !it.pinned;
      // Optimistic local update
      setItems((prev) =>
        prev
          .map((x) => (x.id === it.id ? { ...x, pinned: nextPinned } : x))
          .sort((a, b) => {
            if (a.pinned !== b.pinned) return a.pinned ? -1 : 1;
            return (b.updatedAt || 0) - (a.updatedAt || 0);
          }),
      );
      if (selectedId === it.id) {
        setDraftPinned(nextPinned);
      }
      try {
        const res = await apiPost<{ ok?: boolean; item?: VaultMemoryItem; error?: string }>('/api/memory/vault/save', {
          ...it,
          pinned: nextPinned,
        });
        if (!res?.ok) throw new Error(res?.error || '更新置顶失败');
      } catch (err) {
        // Rollback on error
        setItems((prev) => prev.map((x) => (x.id === it.id ? it : x)));
        if (selectedId === it.id) setDraftPinned(it.pinned);
        pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
      }
    },
    [pushToast, selectedId],
  );

  const handleDeleteCurrent = useCallback(async () => {
    if (!currentItem) return;
    const backup = { ...currentItem };
    const nextList = items.filter((x) => x.id !== backup.id);
    setItems(nextList);
    if (nextList.length > 0) {
      applyItemToDraft(nextList[0]);
    } else {
      setSelectedId('');
      setIsCreating(false);
    }

    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/vault/delete', { id: backup.id });
      if (res && res.ok === false) throw new Error(res.error || '删除记忆失败');
      appendLog(`已移除记忆「${backup.title}」`, 'warn');
      pushToast({
        text: `已删除记忆「${backup.title}」`,
        tone: 'default',
        durationMs: 6000,
        undoLabel: '撤销删除',
        onUndo: async () => {
          const restore = await apiPost<{ ok?: boolean; item?: VaultMemoryItem }>('/api/memory/vault/save', backup);
          if (restore?.ok && restore.item) {
            await loadVault(restore.item.id);
            pushToast({ text: `已恢复记忆「${backup.title}」`, tone: 'ok' });
          }
        },
      });
    } catch (e) {
      await loadVault(backup.id);
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    }
  }, [appendLog, applyItemToDraft, currentItem, items, loadVault, pushToast]);

  const handleDistill = useCallback(async () => {
    setDistilling(true);
    try {
      const res = await apiPost<{ ok?: boolean; imported?: number; skipped?: number; items?: VaultMemoryItem[] }>(
        '/api/memory/vault/distill',
        {},
      );
      const list = Array.isArray(res?.items) ? res.items : [];
      setItems(list);
      if (list.length > 0 && !selectedId) {
        applyItemToDraft(list[0]);
      }
      const imported = Number(res?.imported ?? 0);
      const skipped = Number(res?.skipped ?? 0);
      const msg =
        imported > 0
          ? `已从本机 AI 记忆导入 ${imported} 条${skipped > 0 ? `（跳过重复 ${skipped} 条）` : ''}`
          : skipped > 0
            ? `本机记忆均已在库中（跳过 ${skipped} 条）`
            : '未在本机客户端检测到新的可导入记忆文件';
      appendLog(msg, imported > 0 ? 'ok' : 'info');
      pushToast({ text: msg, tone: imported > 0 ? 'ok' : 'default' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setDistilling(false);
    }
  }, [appendLog, applyItemToDraft, pushToast, selectedId]);

  const handleSyncPinned = useCallback(async () => {
    setSyncingPinned(true);
    try {
      const res = await apiPost<{ ok?: boolean; synced?: string[]; pinnedCount?: number; error?: string }>(
        '/api/memory/vault/sync-pinned',
        {},
      );
      if (res && res.ok === false) throw new Error(res.error || '同步置顶记忆失败');
      const synced = Array.isArray(res?.synced) ? res.synced : [];
      const msg =
        synced.length > 0
          ? `已将 ${res?.pinnedCount ?? pinnedCount} 条置顶记忆同步到 ${synced.join(' / ')}`
          : '未找到已安装的客户端规则目标';
      appendLog(msg, synced.length > 0 ? 'ok' : 'warn');
      pushToast({ text: msg, tone: synced.length > 0 ? 'ok' : 'warn' });
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    } finally {
      setSyncingPinned(false);
    }
  }, [appendLog, pinnedCount, pushToast]);

  const handleOpenFolder = useCallback(async () => {
    try {
      await apiPost('/api/memory/vault/open', {});
    } catch (e) {
      pushToast({ text: e instanceof Error ? e.message : String(e), tone: 'err' });
    }
  }, [pushToast]);

  const jumpByLink = useCallback(
    (linkTitle: string) => {
      const low = linkTitle.trim().toLowerCase();
      const hit = items.find((x) => x.title.trim().toLowerCase() === low || x.id.toLowerCase() === low);
      if (hit) {
        applyItemToDraft(hit);
      } else {
        setSearchQuery(linkTitle);
      }
    },
    [applyItemToDraft, items],
  );

  const editorVisible = isCreating || Boolean(currentItem);

  return (
    <div className="mem-vault-wrap">
      <div className="mem-vault-bar">
        <div className="mem-vault-acts">
          <div className="mem-vault-search">
            <Search size={13} className="mem-vault-search-ico" />
            <input
              type="search"
              className="mem-vault-search-inp"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索记忆标题、标签或正文…"
              aria-label="搜索持久记忆"
            />
          </div>

          <select
            className="wb-cat-select"
            aria-label="按分类筛选持久记忆"
            value={catFilter}
            onChange={(e) => setCatFilter(e.target.value)}
          >
            {CATEGORIES.map((c) => {
              const cnt = c.id === 'all' ? items.length : items.filter((x) => x.category === c.id).length;
              return (
                <option key={c.id} value={c.id}>
                  分类：{c.label} ({cnt})
                </option>
              );
            })}
          </select>
        </div>

        <div className="mem-vault-acts">

          <UiButton variant="outline" size="sm" loading={distilling} onClick={() => void handleDistill()}>
            {!distilling && <Download size={13} />}
            <span>导入本机记忆</span>
          </UiButton>

          <UiButton
            variant="outline"
            size="sm"
            loading={syncingPinned}
            onClick={() => void handleSyncPinned()}
            title="将所有标为「置顶」的记忆写入已安装的 Claude / Codex / Antigravity / Cursor / Gemini / OpenCode 规则文件"
          >
            {!syncingPinned && <Send size={13} />}
            <span>同步置顶 ({pinnedCount})</span>
          </UiButton>

          <UiButton
            variant="ghost"
            size="sm"
            onClick={() => void handleOpenFolder()}
            title={vaultDir ? `打开本地 Markdown 目录：${vaultDir}` : '打开本地 Markdown 记忆目录（可用 Obsidian 直接打开）'}
          >
            <FolderOpen size={13} />
            <span>打开目录</span>
          </UiButton>

          <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadVault()}>
            {!loading && <RefreshCw size={13} />}
          </UiButton>

          <UiButton variant="primary" size="sm" onClick={startNewNote}>
            <Plus size={13} />
            <span>新建记忆</span>
          </UiButton>
        </div>
      </div>

      {loading && items.length === 0 ? (
        <UiSkeleton lines={6} />
      ) : items.length === 0 && !isCreating ? (
        <div className="mem-card">
          <UiEmptyState title="还没有跨端持久记忆">
            <div style={{ display: 'inline-flex', gap: 8, flexWrap: 'wrap', justifyContent: 'center' }}>
              <UiButton variant="primary" size="sm" onClick={startNewNote}>
                <Plus size={13} />
                <span>写第一条记忆</span>
              </UiButton>
              <UiButton variant="outline" size="sm" loading={distilling} onClick={() => void handleDistill()}>
                {!distilling && <Download size={13} />}
                <span>从本机 AI 自动导入</span>
              </UiButton>
            </div>
          </UiEmptyState>
        </div>
      ) : (
        <div className="mem-vault-split">
          <div className="mem-vault-list" role="listbox" aria-label="持久记忆列表">
            {filteredItems.length === 0 ? (
              <div style={{ padding: 20 }}>
                <UiEmptyState title="没有匹配的记忆">
                  <UiButton
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setCatFilter('all');
                      setSearchQuery('');
                    }}
                  >
                    清空筛选
                  </UiButton>
                </UiEmptyState>
              </div>
            ) : (
              filteredItems.map((it) => {
                const active = !isCreating && selectedId === it.id;
                const displayTitle = humanizeMemoryTitle(it.title, it.content);
                const snippet = firstSnippet(it.content, displayTitle);
                const scopeClientId = it.scope.startsWith('client:') ? it.scope.slice(7).toLowerCase() : '';
                const dedupTags = (it.tags ?? []).filter((t) => {
                  const low = t.trim().toLowerCase();
                  if (!low) return false;
                  if (scopeClientId && (low === scopeClientId || low === `仅 ${scopeClientId}`)) return false;
                  return true;
                });
                const updatedLabel = fmtShortTime(it.updatedAt);
                return (
                  <div
                    key={it.id}
                    role="option"
                    tabIndex={0}
                    aria-selected={active}
                    className={`mem-vault-item${active ? ' active' : ''}`}
                    onClick={() => applyItemToDraft(it)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault();
                        applyItemToDraft(it);
                      }
                    }}
                  >
                    <div className="mem-vault-item-top">
                      <span
                        className="mem-row-title"
                        style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}
                        title={it.title}
                      >
                        {displayTitle}
                      </span>
                      <button
                        type="button"
                        className={`mem-vault-pin-mini${it.pinned ? ' on' : ''}`}
                        title={it.pinned ? '取消置顶同步' : '置顶并参与多端同步'}
                        aria-label={it.pinned ? '取消置顶' : '置顶记忆'}
                        onClick={(e) => void handleTogglePinQuick(it, e)}
                      >
                        {it.pinned ? <Pin size={12} /> : <PinOff size={12} />}
                      </button>
                    </div>
                    <div className="mem-vault-item-badges">
                      <UiBadge variant="quiet" tone={it.pinned ? 'accent' : 'neutral'}>
                        {CATEGORY_LABEL[it.category] || it.category}
                      </UiBadge>
                      <UiBadge variant="quiet" tone="neutral">
                        {formatScope(it.scope)}
                      </UiBadge>
                      {it.estTokens > 0 && (
                        <span className="mem-token-stat">约 {it.estTokens} tok</span>
                      )}
                    </div>
                    {snippet && <div className="mem-row-sub">{snippet}</div>}
                    <div className="mem-vault-item-foot">
                      <span className="mem-vault-tags-inline">
                        {dedupTags.slice(0, 3).map((t) => (
                          <span key={t} className="mem-vault-tag-chip">
                            #{t}
                          </span>
                        ))}
                      </span>
                      {updatedLabel && <span className="mem-token-stat">{updatedLabel} 更新</span>}
                    </div>
                  </div>
                );
              })
            )}
          </div>

          <div className="mem-vault-editor">
            {editorVisible ? (
              <>
                <div className="mem-editor-meta-row">
                  <div className="mem-vault-form-row">
                    <input
                      ref={titleInputRef}
                      type="text"
                      className="mem-inline-input mem-vault-title-inp"
                      placeholder="记忆标题（如：本机开发约定与踩坑记录）"
                      readOnly={showingTranslation && Boolean(activeTranslation)}
                      value={showingTranslation && activeTranslation ? activeTranslation.title : draftTitle}
                      onChange={(e) => {
                        if (showingTranslation) return;
                        setDraftTitle(e.target.value);
                      }}
                    />
                    <button
                      type="button"
                      className={`mem-client-chip mem-vault-translate-btn${showingTranslation ? ' on' : ''}`}
                      disabled={translating || (!draftTitle.trim() && !draftContent.trim())}
                      onClick={() => void handleTranslate(false)}
                      title={
                        showingTranslation
                          ? '切回原文继续编辑'
                          : targetLang === 'zh-CN'
                            ? '使用已配置的 API Key 一键译为中文'
                            : '使用已配置的 API Key 一键译为英文'
                      }
                    >
                      {translating ? <Loader2 size={12} className="mem-spin" /> : <Languages size={12} />}
                      <span>
                        {translating
                          ? '翻译中…'
                          : showingTranslation
                            ? '查看原文'
                            : targetLang === 'zh-CN'
                              ? '译为中文'
                              : '译为英文'}
                      </span>
                    </button>
                    <select
                      className="mem-inline-input mem-vault-select"
                      aria-label="记忆分类"
                      value={draftCategory}
                      onChange={(e) => setDraftCategory(e.target.value)}
                    >
                      {CATEGORIES.filter((c) => c.id !== 'all').map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.label}
                        </option>
                      ))}
                    </select>
                    <select
                      className="mem-inline-input mem-vault-select"
                      aria-label="适用范围"
                      value={draftScope}
                      onChange={(e) => setDraftScope(e.target.value)}
                    >
                      {SCOPE_OPTIONS.map((s) => (
                        <option key={s.id} value={s.id}>
                          {s.label}
                        </option>
                      ))}
                    </select>
                    <button
                      type="button"
                      className={`mem-client-chip${draftPinned ? ' on' : ''}`}
                      onClick={() => setDraftPinned((v) => !v)}
                      title="置顶的记忆可通过顶部「同步置顶」按钮一键下发给所有已安装 AI 工具"
                    >
                      <Pin size={12} />
                      <span>{draftPinned ? '已置顶同步' : '设为置顶'}</span>
                    </button>
                  </div>
                </div>

                <div className="mem-vault-submeta">
                  <input
                    type="text"
                    className="mem-inline-input mem-vault-tags-inp"
                    placeholder="标签（空格或逗号分隔，如：Windows PowerShell 架构）"
                    value={draftTagsText}
                    onChange={(e) => setDraftTagsText(e.target.value)}
                  />
                  {currentItem && (currentItem.links ?? []).length > 0 && (
                    <div className="mem-vault-links-row">
                      <Link2 size={12} />
                      {currentItem.links.map((lk) => (
                        <button
                          key={lk}
                          type="button"
                          className="mem-vault-link-pill"
                          onClick={() => jumpByLink(lk)}
                        >
                          {lk}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                {showingTranslation && activeTranslation && (
                  <div className="mem-vault-trans-bar">
                    <div className="mem-vault-trans-meta">
                      <UiBadge variant="quiet" tone="accent">
                        {activeTranslation.targetLang === 'en' ? '英文译文' : '中文译文'}
                      </UiBadge>
                      {activeTranslation.model && (
                        <span className="mem-token-stat">{activeTranslation.model}</span>
                      )}
                    </div>
                    <div className="mem-vault-trans-acts">
                      <UiButton variant="outline" size="sm" onClick={handleApplyTranslation}>
                        <Check size={12} />
                        <span>采用译文</span>
                      </UiButton>
                      <UiButton
                        variant="ghost"
                        size="sm"
                        loading={translating}
                        onClick={() => void handleTranslate(true)}
                      >
                        {!translating && <RotateCcw size={12} />}
                        <span>重译</span>
                      </UiButton>
                      <UiButton variant="ghost" size="sm" onClick={() => setShowingTranslation(false)}>
                        <span>返回原文</span>
                      </UiButton>
                    </div>
                  </div>
                )}

                {showingTranslation && activeTranslation ? (
                  <textarea
                    readOnly
                    className="mem-textarea mem-vault-textarea mem-vault-translated-view"
                    aria-label="持久记忆译文预览"
                    value={activeTranslation.content}
                  />
                ) : (
                  <textarea
                    className="mem-textarea mem-vault-textarea"
                    aria-label="持久记忆正文"
                    placeholder={
                      '支持标准 Markdown、[[双向链接]] 与 #标签\n\n示例：\n- 本机为 Windows PowerShell 5.1，不使用 && 串联命令\n- 优先复用现有组件与 token，不做无关重构\n- 关联文档：[[项目架构约定]]'
                    }
                    value={draftContent}
                    onChange={(e) => setDraftContent(e.target.value)}
                    onKeyDown={(e) => {
                      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
                        e.preventDefault();
                        void handleSave();
                      }
                    }}
                  />
                )}

                <div className="mem-editor-foot">
                  <div className="mem-safe-note">
                    <BookMarked size={13} />
                    <span className="mem-stat-slot">
                      <strong>{liveStats.chars.toLocaleString('en-US')}</strong> 字
                    </span>
                    <span className="mem-stat-slot">
                      约 <strong>{liveStats.tokens.toLocaleString('en-US')}</strong> Token
                    </span>
                    <UiBadge variant="quiet" tone="neutral">Markdown</UiBadge>
                  </div>
                  <div className="mem-head-acts">
                    {!isCreating && currentItem && (
                      <ConfirmDeleteButton
                        variant="button"
                        size="sm"
                        label="删除"
                        confirmLabel="确认删除?"
                        title="删除记忆"
                        ariaLabel="删除记忆"
                        onConfirm={() => void handleDeleteCurrent()}
                      />
                    )}
                    <UiButton variant="primary" size="sm" loading={saving} onClick={() => void handleSave()}>
                      {!saving && <Save size={13} />}
                      <span>保存记忆</span>
                    </UiButton>
                  </div>
                </div>
              </>
            ) : (
              <div style={{ padding: 28 }}>
                <UiEmptyState title="在左侧选择一条记忆，或点击「新建记忆」开始记录" />
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
