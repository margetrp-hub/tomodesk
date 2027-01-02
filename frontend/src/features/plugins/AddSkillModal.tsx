import React, { useState } from 'react';
import { Check, ExternalLink, FolderOpen, Github, Search, Store } from 'lucide-react';
import { UiButton, UiDialog } from '@ai-design-system/react/core';
import { apiGet, apiPost, openExternalUrl } from '@/lib/api';
import type { CustomSkillItem, SkillMatrixClient, SkillsShItem } from '@/shared/types';

type AddSkillTab = 'local' | 'market' | 'repo';

export interface AddSkillModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  clients: SkillMatrixClient[];
  onInstalled: () => void;
  onToast: (t: { text: string; tone?: 'ok' | 'warn' | 'err' }) => void;
}

function fmtInstalls(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return '';
  if (n >= 10000) return `${(n / 10000).toFixed(1)}万 安装`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k 安装`;
  return `${n} 安装`;
}

export function AddSkillModal({
  open,
  onOpenChange,
  clients,
  onInstalled,
  onToast,
}: AddSkillModalProps) {
  const [tab, setTab] = useState<AddSkillTab>('market');
  const [localPath, setLocalPath] = useState('');
  const [selectedClients, setSelectedClients] = useState<string[]>([]);
  const [marketQuery, setMarketQuery] = useState('');
  const [marketItems, setMarketItems] = useState<SkillsShItem[]>([]);
  const [marketLoading, setMarketLoading] = useState(false);
  const [marketSearched, setMarketSearched] = useState(false);
  const [repoUrl, setRepoUrl] = useState('');
  const [busyKey, setBusyKey] = useState('');
  const [feedback, setFeedback] = useState<{ text: string; tone: 'ok' | 'err' } | null>(null);

  const toggleClient = (cid: string) => {
    setSelectedClients((prev) =>
      prev.includes(cid) ? prev.filter((x) => x !== cid) : [...prev, cid],
    );
  };

  const handleSearchMarket = async (overrideQ?: string) => {
    const q = (overrideQ ?? marketQuery).trim();
    if (!q || marketLoading) return;
    if (overrideQ !== undefined) setMarketQuery(overrideQ);
    setMarketLoading(true);
    setFeedback(null);
    setMarketSearched(true);
    try {
      const res = await apiGet<{ ok?: boolean; items?: SkillsShItem[]; error?: string }>(
        `/api/skills/market-search?q=${encodeURIComponent(q)}`,
      );
      if (res.ok === false && res.error) {
        setFeedback({ text: res.error, tone: 'err' });
      }
      setMarketItems(res.items ?? []);
    } catch (err) {
      setFeedback({ text: err instanceof Error ? err.message : '搜索失败', tone: 'err' });
    } finally {
      setMarketLoading(false);
    }
  };

  const handleInstallMarketItem = async (item: SkillsShItem) => {
    if (!item.installUrl) {
      if (item.repoUrl) openExternalUrl(item.repoUrl);
      return;
    }
    setBusyKey(`mkt:${item.id}`);
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; skill?: CustomSkillItem; error?: string }>(
        '/api/addon/install-github',
        { url: item.installUrl },
      );
      if (res.ok === false) throw new Error(res.error || '安装失败');
      setMarketItems((prev) =>
        prev.map((x) => (x.id === item.id ? { ...x, installed: true } : x)),
      );
      onInstalled();
      onToast({
        text: `已安装技能「${res.skill?.title || item.name}」`,
        tone: 'ok',
      });
    } catch (err) {
      setFeedback({ text: err instanceof Error ? err.message : '安装失败', tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleInstallLocal = async () => {
    const p = localPath.trim();
    if (!p || busyKey) return;
    setBusyKey('local');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; skill?: CustomSkillItem; error?: string }>(
        '/api/addon/install-local',
        { path: p, clients: selectedClients },
      );
      if (res.ok === false) throw new Error(res.error || '导入失败');
      setLocalPath('');
      onInstalled();
      const cnt = res.skill?.syncedClients?.length ?? 0;
      const msg = `已导入本机技能「${res.skill?.title || res.skill?.name || 'SKILL'}」${cnt > 0 ? `并同步至 ${cnt} 端` : ''}`;
      setFeedback({ text: msg, tone: 'ok' });
      onToast({ text: msg, tone: 'ok' });
    } catch (err) {
      setFeedback({ text: err instanceof Error ? err.message : '导入失败', tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  const handleInstallRepo = async () => {
    const raw = repoUrl.trim();
    if (!raw || busyKey) return;
    setBusyKey('repo');
    setFeedback(null);
    try {
      const res = await apiPost<{ ok?: boolean; skill?: CustomSkillItem; error?: string }>(
        '/api/addon/install-github',
        { url: raw },
      );
      if (res.ok === false) throw new Error(res.error || '安装失败');
      setRepoUrl('');
      onInstalled();
      const cnt = res.skill?.syncedClients?.length ?? 0;
      const msg = `已安装 GitHub 技能「${res.skill?.title || res.skill?.name || 'SKILL'}」${cnt > 0 ? `并同步至 ${cnt} 端` : ''}`;
      setFeedback({ text: msg, tone: 'ok' });
      onToast({ text: msg, tone: 'ok' });
    } catch (err) {
      setFeedback({ text: err instanceof Error ? err.message : '安装失败', tone: 'err' });
    } finally {
      setBusyKey('');
    }
  };

  return (
    <UiDialog
      open={open}
      onOpenChange={onOpenChange}
      title="添加技能"
      footer={
        <div style={{ display: 'flex', justifyContent: 'flex-end', width: '100%' }}>
          <UiButton variant="outline" size="sm" onClick={() => onOpenChange(false)}>
            关闭
          </UiButton>
        </div>
      }
    >
      <div className="plg-add-skill-body">
        <div className="plg-add-skill-tabs" role="tablist" aria-label="添加技能来源">
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'local'}
            className={`plg-add-skill-tab${tab === 'local' ? ' is-active' : ''}`}
            onClick={() => {
              setTab('local');
              setFeedback(null);
            }}
          >
            <FolderOpen size={13} />
            <span>本地导入</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'market'}
            className={`plg-add-skill-tab${tab === 'market' ? ' is-active' : ''}`}
            onClick={() => {
              setTab('market');
              setFeedback(null);
            }}
          >
            <Store size={13} />
            <span>技能市场</span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === 'repo'}
            className={`plg-add-skill-tab${tab === 'repo' ? ' is-active' : ''}`}
            onClick={() => {
              setTab('repo');
              setFeedback(null);
            }}
          >
            <Github size={13} />
            <span>仓库</span>
          </button>
        </div>

        {tab === 'market' && (
          <div className="plg-add-skill-panel">
            <div className="plg-add-skill-search-row">
              <input
                type="search"
                className="plg-add-skill-inp"
                value={marketQuery}
                onChange={(e) => setMarketQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void handleSearchMarket();
                }}
                placeholder="搜索 · skills.sh（如 react、pdf、playwright、ui）"
                aria-label="搜索 skills.sh 技能市场"
              />
              <UiButton
                variant="primary"
                size="sm"
                loading={marketLoading}
                disabled={!marketQuery.trim()}
                onClick={() => void handleSearchMarket()}
              >
                {!marketLoading && <Search size={13} />}
                <span>搜索</span>
              </UiButton>
            </div>

            {!marketSearched ? (
              <div className="plg-add-skill-quick">
                <div className="plg-add-skill-note">
                  搜索词会发送到 skills.sh。浏览和导入公开仓库会访问 GitHub。
                </div>
                <div className="plg-add-skill-note">
                  保存后，可在技能矩阵中按需勾选要同步的客户端。
                </div>
                <div className="plg-add-skill-chips">
                  {['react', 'frontend', 'playwright', 'typescript', 'security', 'git'].map((kw) => (
                    <button
                      key={kw}
                      type="button"
                      className="plg-source-pill"
                      onClick={() => void handleSearchMarket(kw)}
                    >
                      {kw}
                    </button>
                  ))}
                </div>
              </div>
            ) : marketLoading && marketItems.length === 0 ? (
              <div className="plg-empty-box">正在查询 skills.sh 技能市场…</div>
            ) : marketItems.length === 0 ? (
              <div className="plg-empty-box">未在 skills.sh 找到匹配技能，可换个英文关键词或直接粘贴 GitHub 仓库</div>
            ) : (
              <div className="plg-skill-sh-list">
                {marketItems.map((item) => {
                  const isBusy = busyKey === `mkt:${item.id}`;
                  return (
                    <div key={item.id} className="plg-skill-sh-row">
                      <div className="plg-skill-sh-meta">
                        <div className="plg-skill-sh-title-row">
                          <span className="plg-skill-sh-name">{item.name}</span>
                          {item.installs > 0 && (
                            <span className="plg-badge plg-mono">{fmtInstalls(item.installs)}</span>
                          )}
                        </div>
                        <div className="plg-skill-sh-src plg-mono">{item.source}</div>
                      </div>
                      <div className="plg-skill-sh-acts">
                        {item.repoUrl && (
                          <button
                            type="button"
                            className="plg-ico-btn"
                            title="打开 GitHub 仓库"
                            onClick={() => openExternalUrl(item.repoUrl)}
                          >
                            <ExternalLink size={12.5} />
                          </button>
                        )}
                        {item.installed ? (
                          <span className="plg-badge ok">
                            <Check size={11} />
                            <span>已安装</span>
                          </span>
                        ) : (
                          <UiButton
                            variant="outline"
                            size="sm"
                            loading={isBusy}
                            disabled={Boolean(busyKey)}
                            onClick={() => void handleInstallMarketItem(item)}
                          >
                            {item.installUrl ? '安装' : '查看'}
                          </UiButton>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}

        {tab === 'local' && (
          <div className="plg-add-skill-panel">
            <div className="plg-add-skill-search-row">
              <input
                type="text"
                className="plg-add-skill-inp plg-mono"
                value={localPath}
                onChange={(e) => setLocalPath(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void handleInstallLocal();
                }}
                placeholder="粘贴本机技能文件夹路径或 SKILL.md 绝对路径"
                aria-label="本机技能目录路径"
              />
              <UiButton
                variant="primary"
                size="sm"
                loading={busyKey === 'local'}
                disabled={!localPath.trim() || Boolean(busyKey)}
                onClick={() => void handleInstallLocal()}
              >
                导入
              </UiButton>
            </div>
            <div className="plg-add-skill-note">
              同步目标（留空默认同步至全部已安装客户端）：
            </div>
            <div className="plg-add-skill-chips">
              {clients.map((c) => {
                const picked = selectedClients.includes(c.id);
                return (
                  <button
                    key={c.id}
                    type="button"
                    className={`plg-source-pill${picked ? ' is-active' : ''}`}
                    onClick={() => toggleClient(c.id)}
                  >
                    {picked && <Check size={11} />}
                    <span>{c.shortName || c.name}</span>
                  </button>
                );
              })}
            </div>
          </div>
        )}

        {tab === 'repo' && (
          <div className="plg-add-skill-panel">
            <div className="plg-add-skill-search-row">
              <input
                type="url"
                className="plg-add-skill-inp plg-mono"
                value={repoUrl}
                onChange={(e) => setRepoUrl(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void handleInstallRepo();
                }}
                placeholder="https://github.com/owner/repo/tree/main/skills/my-skill"
                aria-label="GitHub 技能仓库链接"
              />
              <UiButton
                variant="primary"
                size="sm"
                loading={busyKey === 'repo'}
                disabled={!repoUrl.trim() || Boolean(busyKey)}
                onClick={() => void handleInstallRepo()}
              >
                安装
              </UiButton>
            </div>
            <div className="plg-add-skill-note">
              支持 GitHub 公开仓库根目录、子目录 `tree/main/...` 或 `raw.githubusercontent.com/.../SKILL.md` 链接。
            </div>
          </div>
        )}

        {feedback && (
          <div className={`plg-feedback ${feedback.tone}`} role="status">
            {feedback.text}
          </div>
        )}
      </div>
    </UiDialog>
  );
}
