import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  BarChart3,
  Bell,
  Blocks,
  BookOpen,
  Brain,
  Cloud,
  Database,
  Download,
  Gauge,
  Github,
  HeartPulse,
  Image,
  KeyRound,
  Layers,
  Moon,
  Network,
  Palette,
  Play,
  Plug,
  RefreshCw,
  Search,
  Server,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Sparkles,
  Sun,
  Terminal,
  Type,
  UserCheck,
  X,
} from 'lucide-react';
import {
  formatCompactTierLabel,
  formatPlatformName,
  resolveOfficialTierInfo,
} from '@/shared/ui/AccountCards';
import { apiPost, cleanHost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/ModalsCommon.css';

interface CommandEntry {
  id: string;
  group: string;
  label: string;
  keywords: string;
  shortcut?: string;
  badge?: string;
  badgeTone?: 'ok' | 'accent' | 'warn' | 'muted';
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
  run: () => void;
}

function renderHighlighted(text: string, query: string): React.ReactNode {
  const q = query.trim();
  if (!q) return text;
  const idx = text.toLowerCase().indexOf(q.toLowerCase());
  if (idx < 0) return text;
  return (
    <>
      {text.slice(0, idx)}
      <mark className="cm-cmd-mark">{text.slice(idx, idx + q.length)}</mark>
      {text.slice(idx + q.length)}
    </>
  );
}

const DIY_COMMANDS: Array<{
  id: string;
  label: string;
  keywords: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}> = [
  { id: 'wallpapers', label: '外观 · 壁纸', keywords: 'wallpaper bg 背景 壁纸', Icon: Image },
  { id: 'palettes', label: '外观 · 配色', keywords: 'palette color 配色 色板', Icon: Palette },
  { id: 'splash', label: '外观 · 开屏与音效', keywords: 'splash 开屏 启动动画 音效', Icon: Play },
  { id: 'editor', label: '外观 · 字体与光标', keywords: 'font cursor 字体 光标 连字', Icon: Type },
  { id: 'pet', label: '外观 · 桌宠', keywords: 'mascot pet 桌宠 精灵 AI天团', Icon: Sparkles },
  { id: 'ag-sidebar', label: '外观 · Antigravity 侧栏', keywords: 'agtheme sidebar 侧栏 装饰 导出', Icon: Layers },
  { id: 'cli-hud', label: '外观 · 终端状态栏', keywords: 'statusline sound 状态栏 提示音', Icon: Bell },
];

export function CommandPaletteModal() {
  const {
    state,
    refreshState,
    commandPaletteOpen,
    setCommandPaletteOpen,
    setActiveTab,
    openAgentHome,
    openUsageTab,
    openClientZone,
    openDiyItem,
    openMemorySection,
    setPluginSection,
    openMcpModal,
    openCcsKeyModal,
    openCloudAccountModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    openSettingsModal,
    resolvedMode,
    setAppearance,
    pushToast,
  } = useApp();

  const [query, setQuery] = useState('');
  const [selectedIdx, setSelectedIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!commandPaletteOpen) return;
    setQuery('');
    setSelectedIdx(0);
    requestAnimationFrame(() => inputRef.current?.focus());
  }, [commandPaletteOpen]);

  const commands = useMemo<CommandEntry[]>(() => {
    const close = () => setCommandPaletteOpen(false);
    const list: CommandEntry[] = [
      // 主导航
      {
        id: 'nav-main',
        group: '导航',
        label: '前往 · 全部应用',
        keywords: 'apps home workbench main 应用 工具 首页',
        shortcut: 'Ctrl+1',
        Icon: Plug,
        run: () => {
          close();
          openAgentHome();
        },
      },
      {
        id: 'nav-providers',
        group: '导航',
        label: '前往 · 供应商与账号',
        keywords: 'providers accounts keys 供应商 账号 官方订阅 api key',
        shortcut: 'Ctrl+2',
        Icon: KeyRound,
        run: () => {
          close();
          setActiveTab('providers');
        },
      },
      {
        id: 'nav-quota',
        group: '导航',
        label: '前往 · 用量 / 本地会话',
        keywords: 'usage insights session 用量 费用 会话 回放',
        shortcut: 'Ctrl+3',
        Icon: Gauge,
        run: () => {
          close();
          openUsageTab('insights');
        },
      },
      {
        id: 'nav-audit',
        group: '导航',
        label: '前往 · 用量 / 费用核验',
        keywords: 'audit cost cache 实扣 费用 核验 缓存 巡检',
        Icon: ShieldCheck,
        run: () => {
          close();
          openUsageTab('audit');
        },
      },
      {
        id: 'nav-plugins',
        group: '导航',
        label: '前往 · MCP',
        keywords: 'plugins mcp 插件 服务器',
        shortcut: 'Ctrl+4',
        Icon: Blocks,
        run: () => {
          close();
          setActiveTab('plugins');
          setPluginSection('mcp');
        },
      },
      {
        id: 'nav-memory',
        group: '导航',
        label: '前往 · 记忆库',
        keywords: 'memory vault obsidian 记忆 笔记',
        shortcut: 'Ctrl+5',
        Icon: Brain,
        run: () => {
          close();
          openMemorySection('vault');
        },
      },
      {
        id: 'nav-insights',
        group: '导航',
        label: '前往 · 用量 / 中转用量',
        keywords: 'relay usage balance 中转 余额 用量',
        Icon: BarChart3,
        run: () => {
          close();
          openUsageTab('relay');
        },
      },
      {
        id: 'nav-enhance',
        group: '导航',
        label: '前往 · 外观与桌宠',
        keywords: 'appearance theme workshop pet 桌宠 主题 工坊',
        Icon: Palette,
        run: () => {
          close();
          openDiyItem('themes');
        },
      },
      {
        id: 'nav-diy',
        group: '导航',
        label: '前往 · 高级外观',
        keywords: 'diy studio 高级外观 壁纸 字体 音效 侧栏 hud',
        Icon: SlidersHorizontal,
        run: () => {
          close();
          openDiyItem('wallpapers');
        },
      },
      ...(state?.brand?.localProxyEnabled
        ? [
            {
              id: 'act-local-proxy',
              group: '快捷操作',
              label: `本地网关 (:${state?.brand?.localProxyDefaultPort || 8317})`,
              keywords: 'proxy local gateway akproxy 代理 网关 号池 反代',
              Icon: Network,
              run: () => {
                close();
                openUsageTab('insights');
                setLocalProxyDrawerOpen(true);
              },
            },
          ]
        : []),

      // 常用操作
      {
        id: 'act-add-key',
        group: '快捷操作',
        label: '添加 API Key',
        keywords: 'add key 添加 密钥 api key',
        Icon: KeyRound,
        run: () => {
          close();
          openCcsKeyModal({ mode: 'add' });
        },
      },
      {
        id: 'act-add-mcp',
        group: '快捷操作',
        label: '添加 MCP',
        keywords: 'add mcp server 添加 插件',
        Icon: Server,
        run: () => {
          close();
          setActiveTab('plugins');
          setPluginSection('mcp');
          openMcpModal({ mode: 'add' });
        },
      },
      {
        id: 'act-install-github-skill',
        group: '快捷操作',
        label: '前往 · Skills',
        keywords: 'github skill install 安装 技能',
        Icon: Github,
        run: () => {
          close();
          setActiveTab('plugins');
          setPluginSection('skills');
        },
      },
      {
        id: 'act-safety-guard',
        group: '快捷操作',
        label: '前往 · 安全护栏',
        keywords: 'guard safety net 防误删 安全 护栏 rm force drop',
        Icon: ShieldCheck,
        run: () => {
          close();
          openMemorySection('guard');
        },
      },
      {
        id: 'act-refresh-quota',
        group: '快捷操作',
        label: '刷新全部官方账号额度',
        keywords: 'refresh quota 刷新 额度',
        Icon: RefreshCw,
        run: () => {
          close();
          void apiPost('/api/official-accounts/quota', {})
            .then(async () => {
              await refreshState();
              pushToast({ text: '已刷新全部官方账号额度', tone: 'ok' });
            })
            .catch((err) => {
              pushToast({
                text: `刷新额度失败：${err instanceof Error ? err.message : String(err)}`,
                tone: 'err',
              });
            });
        },
      },
      {
        id: 'act-install-apps',
        group: '快捷操作',
        label: '安装工具',
        keywords: 'install apps bootstrap 安装 软件 工具 客户端',
        Icon: Download,
        run: () => {
          close();
          setInstallAppsOpen(true);
        },
      },
      {
        id: 'act-cloud-account',
        group: '快捷操作',
        label: '打开云端账号',
        keywords: 'cloud account login 云端 账号 登录',
        Icon: Cloud,
        run: () => {
          close();
          openCloudAccountModal('cloud');
        },
      },
      {
        id: 'act-settings',
        group: '快捷操作',
        label: '打开设置',
        keywords: 'settings 设置 偏好 线路 体检 快照',
        Icon: Settings,
        run: () => {
          close();
          openSettingsModal('general');
        },
      },
      {
        id: 'act-toggle-dark',
        group: '快捷操作',
        label: resolvedMode === 'dark' ? '切换至浅色模式' : '切换至深色模式',
        keywords: 'dark light mode theme 暗色 深色 浅色 模式',
        Icon: resolvedMode === 'dark' ? Sun : Moon,
        run: () => {
          close();
          setAppearance({ mode: resolvedMode === 'dark' ? 'light' : 'dark' });
        },
      },
      {
        id: 'mem-graph',
        group: '记忆与规则',
        label: '知识图谱',
        keywords: 'graph obsidian vault wiki 知识图谱 双向链接',
        Icon: Network,
        run: () => {
          close();
          openMemorySection('graph');
        },
      },
      {
        id: 'mem-rules',
        group: '我的数据',
        label: '前往 · 规则',
        keywords: 'memory rules claude.md agents.md gemini.md 全局规则 同步',
        Icon: BookOpen,
        run: () => {
          close();
          openMemorySection('rules');
        },
      },
      {
        id: 'mem-shared-mcp',
        group: '记忆与规则',
        label: '共享记忆 MCP',
        keywords: 'memory mcp knowledge graph 跨端 记忆',
        Icon: Database,
        run: () => {
          close();
          openMemorySection('shared-mcp');
        },
      },
      {
        id: 'mem-rehydrate',
        group: '记忆与规则',
        label: '规则 · 自动回灌',
        keywords: 'memory rehydrate compact 压缩 记忆 回灌 防失忆',
        Icon: Brain,
        run: () => {
          close();
          openMemorySection('rehydrate');
        },
      },
      {
        id: 'mem-health',
        group: '设置',
        label: '设置 · 环境体检',
        keywords: 'memory health clean 瘦身 清理 体检 缓存 诊断',
        Icon: HeartPulse,
        run: () => {
          close();
          openSettingsModal('env');
        },
      },
    ];

    // 外观单项
    for (const d of DIY_COMMANDS) {
      list.push({
        id: `diy-${d.id}`,
        group: '外观',
        label: d.label,
        keywords: d.keywords,
        Icon: d.Icon,
        run: () => {
          close();
          openDiyItem(d.id);
        },
      });
    }

    // 已安装工具（直达专区 + 快速启动）
    const installed = (state?.platforms ?? []).filter((p) => p.installed || p.configured);
    for (const p of installed) {
      list.push({
        id: `plat-${p.id}`,
        group: '已安装工具',
        label: `进入 · ${p.name}`,
        keywords: `${p.id} ${p.name} ${p.group} ${p.defaultModel || ''}`,
        badge: p.mode === 'official' ? '官方模式' : p.configured ? p.defaultModel || '已配置' : '未配置',
        badgeTone: p.mode === 'official' ? 'accent' : p.configured ? 'ok' : 'muted',
        Icon: Terminal,
        run: () => {
          close();
          openClientZone(p.id);
        },
      });
      if (p.id === 'antigravity' || p.executablePath) {
        list.push({
          id: `launch-${p.id}`,
          group: '已安装工具',
          label: `启动 · ${p.name}`,
          keywords: `launch open run 启动 打开 ${p.id} ${p.name}`,
          badge: '启动',
          badgeTone: 'muted',
          Icon: Play,
          run: () => {
            close();
            const ep = p.id === 'antigravity' ? '/api/go' : '/api/platform/relaunch';
            const body = p.id === 'antigravity' ? {} : { platform: p.id, preferDesktop: true };
            void apiPost(ep, body)
              .then(() => pushToast({ text: `正在启动 ${p.name}`, tone: 'ok' }))
              .catch((err) =>
                pushToast({ text: `启动失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' }),
              );
          },
        });
      }
    }

    // 一键切号（全部官方订阅账号）
    const activeMap = state?.activeOfficialAccounts ?? {};
    for (const acc of state?.officialAccounts ?? []) {
      const pName = formatPlatformName(acc.platform);
      const isAct = activeMap[acc.platform] ? activeMap[acc.platform] === acc.id : Boolean(acc.active);
      const { tier } = resolveOfficialTierInfo(acc);
      let minPct: number | null = null;
      for (const b of acc.quota?.buckets ?? []) {
        if (typeof b.remainingPct === 'number') {
          minPct = minPct == null ? b.remainingPct : Math.min(minPct, b.remainingPct);
        }
      }
      const badgeParts = [
        isAct ? '使用中' : '',
        tier ? formatCompactTierLabel(tier) : '',
        minPct !== null ? `${Math.round(minPct)}%` : '',
      ].filter(Boolean);
      list.push({
        id: `sw-off-${acc.id}`,
        group: '一键切号',
        label: `${pName} · ${acc.email || acc.label || '官方账号'}`,
        keywords: `switch 切号 账号 ${acc.platform} ${pName} ${acc.email || ''} ${acc.label || ''} ${tier}`,
        badge: badgeParts.join(' · ') || '官方',
        badgeTone: isAct ? 'ok' : minPct !== null && minPct < 20 ? 'warn' : 'accent',
        Icon: UserCheck,
        run: () => {
          close();
          if (isAct) {
            openClientZone(acc.platform);
            return;
          }
          void apiPost('/api/official-accounts/switch', { id: acc.id, platform: acc.platform })
            .then(async () => {
              await refreshState();
              pushToast({
                text: `已将 ${pName} 切至 ${acc.email || acc.label || '官方账号'}`,
                tone: 'ok',
              });
            })
            .catch((err) =>
              pushToast({ text: `切换失败：${err instanceof Error ? err.message : String(err)}`, tone: 'err' }),
            );
        },
      });
    }

    // API Key 快速检索
    for (const k of state?.keys ?? []) {
      const host = cleanHost(k.baseUrl || state?.endpoint);
      list.push({
        id: `key-${k.id}`,
        group: 'API Key',
        label: k.label || k.groupName || host || k.mask || 'API Key',
        keywords: `key api 中转 ${k.label || ''} ${k.mask || ''} ${k.baseUrl || ''} ${k.model || ''} ${k.groupName || ''}`,
        badge: host || k.mask || 'API Key',
        badgeTone: 'muted',
        Icon: KeyRound,
        run: () => {
          close();
          openCcsKeyModal({ mode: 'edit', keyId: k.id });
        },
      });
    }

    return list;
  }, [
    state?.platforms,
    state?.officialAccounts,
    state?.activeOfficialAccounts,
    state?.keys,
    state?.endpoint,
    state?.brand?.localProxyEnabled,
    state?.brand?.localProxyDefaultPort,
    resolvedMode,
    setCommandPaletteOpen,
    setActiveTab,
    openAgentHome,
    openUsageTab,
    openClientZone,
    openDiyItem,
    openMemorySection,
    setPluginSection,
    openMcpModal,
    openCcsKeyModal,
    openCloudAccountModal,
    setInstallAppsOpen,
    setLocalProxyDrawerOpen,
    openSettingsModal,
    setAppearance,
    refreshState,
    pushToast,
  ]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    return commands.filter(
      (c) =>
        c.label.toLowerCase().includes(q) ||
        c.keywords.toLowerCase().includes(q) ||
        c.group.toLowerCase().includes(q),
    );
  }, [commands, query]);

  useEffect(() => {
    setSelectedIdx(0);
  }, [query]);

  if (!commandPaletteOpen) return null;

  const safeIdx = filtered.length > 0 ? Math.min(selectedIdx, filtered.length - 1) : 0;

  const handleKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setSelectedIdx((i) => (filtered.length > 0 ? (i + 1) % filtered.length : 0));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setSelectedIdx((i) => (filtered.length > 0 ? (i - 1 + filtered.length) % filtered.length : 0));
    } else if (e.key === 'Enter') {
      e.preventDefault();
      filtered[safeIdx]?.run();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      setCommandPaletteOpen(false);
    }
  };

  let lastGroup = '';

  return (
    <div
      className="ohlao-modal-backdrop is-top-anchored"
      role="dialog"
      aria-modal="true"
      aria-label="命令面板"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) setCommandPaletteOpen(false);
      }}
    >
      <div className="ohlao-modal-card cmd-palette">
        <div className="cm-cmd-search">
          <Search size={16} strokeWidth={1.9} style={{ color: 'var(--ui-muted)', flexShrink: 0 }} />
          <input
            ref={inputRef}
            type="text"
            className="cm-cmd-input"
            placeholder="搜索页面、客户端、一键切号或 API Key..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleKeyDown}
          />
          <button
            type="button"
            className="ohlao-icon-btn"
            aria-label="关闭"
            onClick={() => setCommandPaletteOpen(false)}
          >
            <X size={15} />
          </button>
        </div>

        <div className="cm-cmd-list" role="listbox" aria-label="快捷指令列表">
          {filtered.length === 0 ? (
            <div style={{ padding: '24px 12px', textAlign: 'center', color: 'var(--ui-muted)', fontSize: 13 }}>
              未找到匹配指令
            </div>
          ) : (
            filtered.map((cmd, idx) => {
              const showGroup = cmd.group !== lastGroup;
              lastGroup = cmd.group;
              const Icon = cmd.Icon;
              return (
                <React.Fragment key={cmd.id}>
                  {showGroup && <div className="cm-cmd-group">{cmd.group}</div>}
                  <button
                    type="button"
                    role="option"
                    aria-selected={idx === safeIdx}
                    className={`cm-cmd-item${idx === safeIdx ? ' selected' : ''}`}
                    onMouseEnter={() => setSelectedIdx(idx)}
                    onClick={() => cmd.run()}
                  >
                    <span className="cm-cmd-left">
                      <Icon size={15} strokeWidth={1.85} />
                      <span className="cm-cmd-label">{renderHighlighted(cmd.label, query)}</span>
                    </span>
                    <span className="cm-cmd-right">
                      {cmd.badge && (
                        <span className={`cm-cmd-badge is-${cmd.badgeTone || 'muted'}`}>
                          {cmd.badge}
                        </span>
                      )}
                      {cmd.shortcut && <span className="cm-kbd">{cmd.shortcut}</span>}
                    </span>
                  </button>
                </React.Fragment>
              );
            })
          )}
        </div>

        <div className="cm-cmd-foot">
          <span>↑ ↓ 选择 · Enter 执行</span>
          <span className="cm-kbd">Esc</span>
        </div>
      </div>
    </div>
  );
}
