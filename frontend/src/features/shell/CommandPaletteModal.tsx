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
  X,
} from 'lucide-react';
import { apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import '@/shared/styles/ModalsCommon.css';

interface CommandEntry {
  id: string;
  group: string;
  label: string;
  keywords: string;
  shortcut?: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
  run: () => void;
}

const DIY_COMMANDS: Array<{
  id: string;
  label: string;
  keywords: string;
  Icon: React.ComponentType<{ size?: number; strokeWidth?: number }>;
}> = [
  { id: 'wallpapers', label: 'DIY · 壁纸与背景', keywords: 'wallpaper bg 背景 壁纸', Icon: Image },
  { id: 'palettes', label: 'DIY · 配色与色板', keywords: 'palette color 配色 色板', Icon: Palette },
  { id: 'splash', label: 'DIY · 启动动画', keywords: 'splash 开屏 启动动画', Icon: Play },
  { id: 'editor', label: 'DIY · 字体与光标', keywords: 'font cursor 字体 光标 连字', Icon: Type },
  { id: 'mascot', label: 'DIY · 全端看板娘', keywords: 'mascot pet 看板娘 桌宠', Icon: Sparkles },
  { id: 'agtheme', label: 'DIY · 侧栏装饰与导出', keywords: 'agtheme sidebar 侧栏 装饰 导出', Icon: Layers },
  { id: 'statusline', label: 'DIY · 状态栏与提示音', keywords: 'statusline sound 状态栏 提示音', Icon: Bell },
];

export function CommandPaletteModal() {
  const {
    state,
    refreshState,
    commandPaletteOpen,
    setCommandPaletteOpen,
    setActiveTab,
    openUsageTab,
    selectPlatform,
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
      // 7 主页
      {
        id: 'nav-main',
        group: '导航',
        label: '前往 · 工作台',
        keywords: 'workbench main 工作台 key',
        shortcut: 'Ctrl+1',
        Icon: Plug,
        run: () => {
          close();
          setActiveTab('main');
        },
      },
      {
        id: 'nav-quota',
        group: '导航',
        label: state?.brand?.localProxyEnabled ? '前往 · 额度与代理 / 官方号池' : '前往 · 额度与验真 / 官方号池',
        keywords: 'quota proxy 额度 号池 官方账号 代理',
        shortcut: 'Ctrl+2',
        Icon: Gauge,
        run: () => {
          close();
          openUsageTab('quota');
        },
      },
      {
        id: 'nav-audit',
        group: '导航',
        label: '前往 · 额度与验真 / 实扣与验真',
        keywords: 'audit cost cache 实扣 缓存 巡检 智商',
        Icon: ShieldCheck,
        run: () => {
          close();
          openUsageTab('audit');
        },
      },
      {
        id: 'nav-plugins',
        group: '导航',
        label: '前往 · 扩展与规则',
        keywords: 'plugins mcp skills rules guard 插件 技能 规则 护栏',
        shortcut: 'Ctrl+3',
        Icon: Blocks,
        run: () => {
          close();
          setActiveTab('plugins');
        },
      },
      {
        id: 'nav-memory',
        group: '导航',
        label: '前往 · 记忆与图谱',
        keywords: 'memory insights graph obsidian 记忆 会话 用量 知识图谱',
        shortcut: 'Ctrl+4',
        Icon: Brain,
        run: () => {
          close();
          openMemorySection('graph');
        },
      },
      {
        id: 'nav-insights',
        group: '导航',
        label: '前往 · 记忆与图谱 / 会话与用量',
        keywords: 'insights usage session 用量 费用 会话 回放',
        Icon: BarChart3,
        run: () => {
          close();
          openMemorySection('insights');
        },
      },
      {
        id: 'nav-enhance',
        group: '导航',
        label: '工具箱 · 桌宠与主题',
        keywords: 'appearance theme workshop pet 桌宠 主题 工坊 工具箱',
        shortcut: 'Ctrl+5',
        Icon: Palette,
        run: () => {
          close();
          openDiyItem('pet');
        },
      },
      {
        id: 'nav-diy',
        group: '导航',
        label: '工具箱 · 高级外观微调',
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
              label: `工具箱 · 本地订阅代理池 (:${state?.brand?.localProxyDefaultPort || 8317})`,
              keywords: 'proxy local akproxy 代理 号池 反代',
              Icon: Network,
              run: () => {
                close();
                openUsageTab('quota');
                setLocalProxyDrawerOpen(true);
              },
            },
          ]
        : []),

      // 常用操作
      {
        id: 'act-add-key',
        group: '快捷操作',
        label: '添加 API KEY',
        keywords: 'add key 添加 密钥 凭证',
        Icon: KeyRound,
        run: () => {
          close();
          openCcsKeyModal({ mode: 'add' });
        },
      },
      {
        id: 'act-add-mcp',
        group: '快捷操作',
        label: '添加 MCP 服务器',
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
        label: '安装 GitHub 技能 (SKILL.md)',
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
        label: '安全护栏 (Safety Net)',
        keywords: 'guard safety net 防误删 安全 护栏 rm force drop',
        Icon: ShieldCheck,
        run: () => {
          close();
          setActiveTab('plugins');
          setPluginSection('guard');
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
          openUsageTab('quota');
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
        label: '安装更多 AI 软件',
        keywords: 'install apps bootstrap 安装 软件 客户端',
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
        group: '记忆与图谱',
        label: '记忆与图谱 · 知识图谱 (Obsidian 画布)',
        keywords: 'graph obsidian vault wiki 知识图谱 双向链接',
        Icon: Network,
        run: () => {
          close();
          openMemorySection('graph');
        },
      },
      {
        id: 'mem-rules',
        group: '记忆与图谱',
        label: '记忆与图谱 · 全局规则同步',
        keywords: 'memory rules claude.md agents.md gemini.md 全局规则 同步',
        Icon: BookOpen,
        run: () => {
          close();
          openMemorySection('rules');
        },
      },
      {
        id: 'mem-shared-mcp',
        group: '记忆与图谱',
        label: '记忆与图谱 · 跨端持久记忆',
        keywords: 'memory mcp knowledge graph 跨端 持久记忆',
        Icon: Database,
        run: () => {
          close();
          openMemorySection('shared-mcp');
        },
      },
      {
        id: 'mem-rehydrate',
        group: '记忆与图谱',
        label: '记忆与图谱 · 压缩后记忆回灌',
        keywords: 'memory rehydrate compact 压缩 记忆 回灌 防失忆',
        Icon: Brain,
        run: () => {
          close();
          openMemorySection('rehydrate');
        },
      },
      {
        id: 'mem-health',
        group: '环境与维护',
        label: '环境与维护 · 全端缓存与备份清理',
        keywords: 'memory health clean 瘦身 清理 体检 缓存',
        Icon: HeartPulse,
        run: () => {
          close();
          openSettingsModal('env');
        },
      },
    ];

    // 7 个 DIY 单项
    for (const d of DIY_COMMANDS) {
      list.push({
        id: `diy-${d.id}`,
        group: 'DIY 改造单项',
        label: d.label,
        keywords: d.keywords,
        Icon: d.Icon,
        run: () => {
          close();
          openDiyItem(d.id);
        },
      });
    }

    // 已安装客户端
    const installed = (state?.platforms ?? []).filter((p) => p.installed || p.configured);
    for (const p of installed) {
      list.push({
        id: `plat-${p.id}`,
        group: '已安装客户端',
        label: p.name,
        keywords: `${p.id} ${p.name} ${p.group}`,
        Icon: Terminal,
        run: () => {
          close();
          setActiveTab('main');
          void selectPlatform(p.id);
        },
      });
    }

    return list;
  }, [
    state?.platforms,
    resolvedMode,
    setCommandPaletteOpen,
    setActiveTab,
    openUsageTab,
    selectPlatform,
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
      className="ohlao-modal-backdrop"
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
            placeholder="输入页面、DIY 单项、客户端或操作..."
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
                      <span>{cmd.label}</span>
                    </span>
                    {cmd.shortcut && <span className="cm-kbd">{cmd.shortcut}</span>}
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
