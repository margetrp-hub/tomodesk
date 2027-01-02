import React, { useMemo, useState } from 'react';
import {
  ArrowRight,
  ChevronDown,
  ChevronRight,
  Compass,
  Cpu,
  KeyRound,
  Layers,
  Puzzle,
  Rocket,
  RotateCcw,
  Search,
  ShieldCheck,
  Sparkles,
  X,
} from 'lucide-react';
import { UiButton, UiDialog, UiEmptyState, UiSwitch } from '@ai-design-system/react/core';
import { PlatformLogo } from '@/shared/ui/PlatformLogo';
import type { PlatformInfo } from '@/shared/types';
import './FeatureManualModal.css';

const PLATFORM_GUIDE_STATUS_KEY = 'ohlao_platform_guide_status_v1';
const PLATFORM_AUTO_GUIDE_KEY = 'ohlao_platform_auto_guide_v1';

type GuideStatus = 'unstarted' | 'done' | 'skipped';

interface ManualChapter {
  id: string;
  title: string;
  summary: string;
  icon: React.ReactNode;
  keywords: string[];
  steps: string[];
  actions: Array<{ label: string; run: () => void }>;
}

function readGuideStatuses(): Record<string, GuideStatus> {
  try {
    const raw = window.localStorage.getItem(PLATFORM_GUIDE_STATUS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as Record<string, GuideStatus>;
    return parsed && typeof parsed === 'object' ? parsed : {};
  } catch {
    return {};
  }
}

function saveGuideStatuses(map: Record<string, GuideStatus>) {
  try {
    window.localStorage.setItem(PLATFORM_GUIDE_STATUS_KEY, JSON.stringify(map));
  } catch {
    // ignore storage errors
  }
}

function readAutoGuide(): boolean {
  try {
    const raw = window.localStorage.getItem(PLATFORM_AUTO_GUIDE_KEY);
    return raw == null ? true : raw === '1';
  } catch {
    return true;
  }
}

export interface FeatureManualModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  platforms: PlatformInfo[];
  onStartPlatformGuide: (platformId: string) => void;
  onNavigateHome: () => void;
  onNavigateProviders: () => void;
  onNavigateQuota: () => void;
  onNavigateMcp: () => void;
  onNavigateSkills: () => void;
  onNavigateGuard: () => void;
  onNavigateAppearance: () => void;
  onOpenOfficialModal: (platformId: string) => void;
  onOpenSettings: () => void;
  onDismissBanner: () => void;
}

const PRIORITY_GUIDE_PLATFORMS = [
  'antigravity',
  'codex',
  'claude',
  'gemini',
  'opencode',
  'grok',
  'cursor',
  'vscode',
  'windsurf',
  'dsh',
  'nisoo',
];

export function FeatureManualModal({
  open,
  onOpenChange,
  platforms,
  onStartPlatformGuide,
  onNavigateHome,
  onNavigateProviders,
  onNavigateQuota,
  onNavigateMcp,
  onNavigateSkills,
  onNavigateGuard,
  onNavigateAppearance,
  onOpenOfficialModal,
  onOpenSettings,
  onDismissBanner,
}: FeatureManualModalProps) {
  const [query, setQuery] = useState('');
  const [showAllPlats, setShowAllPlats] = useState(false);
  const [statuses, setStatuses] = useState<Record<string, GuideStatus>>(readGuideStatuses);
  const [autoGuide, setAutoGuide] = useState<boolean>(readAutoGuide);
  const [openChapters, setOpenChapters] = useState<Record<string, boolean>>({});

  const orderedPlatforms = useMemo(() => {
    const rank = (id: string) => {
      const idx = PRIORITY_GUIDE_PLATFORMS.indexOf(id.toLowerCase());
      return idx >= 0 ? idx : 100;
    };
    return [...platforms].sort((a, b) => {
      const aInst = a.installed || a.configured ? 0 : 1;
      const bInst = b.installed || b.configured ? 0 : 1;
      if (aInst !== bInst) return aInst - bInst;
      const ra = rank(a.id);
      const rb = rank(b.id);
      if (ra !== rb) return ra - rb;
      return a.name.localeCompare(b.name, 'zh-CN');
    });
  }, [platforms]);

  const visiblePlatforms = showAllPlats ? orderedPlatforms : orderedPlatforms.slice(0, 8);

  const updatePlatStatus = (platId: string, next: GuideStatus) => {
    setStatuses((prev) => {
      const updated = { ...prev, [platId]: next };
      saveGuideStatuses(updated);
      return updated;
    });
  };

  const handleResetAllGuides = () => {
    setStatuses({});
    saveGuideStatuses({});
  };

  const handleToggleAutoGuide = (checked: boolean) => {
    setAutoGuide(checked);
    try {
      window.localStorage.setItem(PLATFORM_AUTO_GUIDE_KEY, checked ? '1' : '0');
    } catch {
      // ignore
    }
  };

  const chapters: ManualChapter[] = useMemo(
    () => [
      {
        id: 'dashboard',
        title: '应用总览与实时配额环',
        summary: '查看各平台正在使用的账号、5h / 7d 发光双弧配额环、今日预估花费与安全护栏态势。',
        icon: <Compass size={15} />,
        keywords: ['工作台', '总览', '配额', '双弧', '余额', '缓存', '费用', 'dashboard', 'quota'],
        steps: [
          '顶部态势条实时汇总账号池最低余量、今日预估费用、缓存命中率、网关与护栏状态，点击任意卡片直达对应视图。',
          '「实时配额」区域以发光双弧环展示主平台 5 小时 / 周限剩余额度，点击卡片直接进入该客户端专区。',
          '「已安装应用」按本机探测结果排序，可直接一键启动或进入专区切换账号。',
        ],
        actions: [
          {
            label: '回到总览',
            run: () => {
              onOpenChange(false);
              onNavigateHome();
            },
          },
          {
            label: '配额全景与重置日历',
            run: () => {
              onOpenChange(false);
              onNavigateQuota();
            },
          },
        ],
      },
      {
        id: 'official-switch',
        title: '官方账号管理、出口 IP 与切号选端',
        summary: '管理 Antigravity / Codex / Claude / Gemini 官方账号，支持隐私出口 IP 探测、仅切号与切换并启动。',
        icon: <KeyRound size={15} />,
        keywords: ['官方账号', 'oauth', '切号', '出口ip', 'ip', '启动路径', '仅切号', '切换并启动', 'antigravity', 'claude', 'codex', 'gemini'],
        steps: [
          '点击「添加官方账号」支持浏览器 OAuth、Token / JSON 批量导入及本机登录捕获三通道入库。',
          '登录或导入前可点击「查看出口 IP」隐私查询 Cloudflare 出口节点（不发送账号、Cookie 或 Token）。',
          '在客户端专区点击官方账号卡片「切换」会弹出「选择客户端」，支持自定义可执行文件路径，自由选择「仅切号」或「切换并启动」。',
        ],
        actions: [
          {
            label: '添加官方账号',
            run: () => {
              onOpenChange(false);
              onOpenOfficialModal('antigravity');
            },
          },
          {
            label: '查看全部供应商',
            run: () => {
              onOpenChange(false);
              onNavigateProviders();
            },
          },
        ],
      },
      {
        id: 'launch-preview',
        title: 'API Key、第三方中转与 Codex 启动预览',
        summary: '按客户端严格隔离 API Key，支持一键余额查询、实扣核验，并通过启动预览精细调节协议、上下文与默认模型。',
        icon: <Cpu size={15} />,
        keywords: ['api key', '中转', 'codex', '启动预览', '上下文', 'context', 'model_context_window', '模型', '协议', 'responses', 'chat'],
        steps: [
          '每个客户端仅展示归属自身的 API Key，避免跨平台混用；支持官方站点与任意 OpenAI / Anthropic / Gemini 兼容中转站。',
          '点击 API Key 卡片上的「启动预览」按钮（或更多菜单）可统一配置接入协议、查看 OAuth 绑定状态，并实时拉取与切换默认模型。',
          'Codex 专区支持在启动预览中一键覆盖 config.toml 的 model_context_window（跟随官方 / 128K / 200K / 400K / 1M / 自定义）。',
        ],
        actions: [
          {
            label: '前往 Codex 专区',
            run: () => {
              onOpenChange(false);
              onStartPlatformGuide('codex');
            },
          },
          {
            label: '前往 Claude Code 专区',
            run: () => {
              onOpenChange(false);
              onStartPlatformGuide('claude');
            },
          },
        ],
      },
      {
        id: 'mcp-skills',
        title: 'MCP 跨端矩阵与技能三通道市场',
        summary: '跨 8 大 AI 客户端集中开关 MCP 服务与 Skills，自动标注跨端差异并支持 skills.sh 实时搜索安装。',
        icon: <Puzzle size={15} />,
        keywords: ['mcp', '技能', 'skills', 'skills.sh', '差异', '漂移', '同步', 'github', '本地导入', '矩阵'],
        steps: [
          '在「扩展中心 → MCP 服务」矩阵中，可按平台列一键开关服务；当同一服务在多端配置不一致时，单元格右上角显示橙点，点击「对齐」即可统一。',
          '在「扩展中心 → 技能」矩阵中，自动识别各客户端独立技能（✓）与跨端共享目录 ~/.agents/skills，点击 + 一键同步到目标客户端。',
          '点击「+ 添加技能」支持本地文件夹/SKILL.md 导入、实时检索 skills.sh 技能市场（带安装量）以及 GitHub 仓库一键安装。',
        ],
        actions: [
          {
            label: '打开 MCP 矩阵',
            run: () => {
              onOpenChange(false);
              onNavigateMcp();
            },
          },
          {
            label: '打开技能矩阵',
            run: () => {
              onOpenChange(false);
              onNavigateSkills();
            },
          },
        ],
      },
      {
        id: 'pet-workshop',
        title: '轻量托盘、略缩屏与外观桌宠工坊',
        summary: '关窗自动驻留系统托盘与桌宠，支持略缩屏单手切号；外观与工坊按 4 大分类管理皮肤与桌宠。',
        icon: <Sparkles size={15} />,
        keywords: ['桌宠', '皮肤', '外观', '主题', '工坊', '略缩屏', '托盘', '液态玻璃', '钛金属', 'pet', 'workshop'],
        steps: [
          '关闭主窗口会自动回收 WebView2 内存，仅保留原生托盘与桌宠常驻；右键托盘或双击桌宠随时切号唤回。',
          '顶部工具栏支持一键切换「略缩屏」模式，单手查看当前平台双弧额度环、切换账号与本地网关开关。',
          '「外观与工坊」将主端主题、桌宠角色、各客户端皮肤与社区创意工坊清晰分离，按需下载安装不臃肿。',
        ],
        actions: [
          {
            label: '前往外观与工坊',
            run: () => {
              onOpenChange(false);
              onNavigateAppearance();
            },
          },
        ],
      },
      {
        id: 'guard-migrate',
        title: '安全护栏、自动备份与旧工具迁移',
        summary: '修改任意客户端配置前自动留 .bak 备份；跨端拦截高危终端命令，并无损导入历史账号。',
        icon: <ShieldCheck size={15} />,
        keywords: ['安全', '护栏', '备份', '迁移', '导入', 'cockpit', 'cc-switch', '设置', 'guard', 'bak'],
        steps: [
          '每次向客户端写入配置前均会执行原子写入与首次 .bak 备份，可在「切回官方」时无损恢复。',
          '在「记忆与规则 → 安全护栏」可一键为各 AI 客户端开启高危命令防线，防止误删目录或凭据外泄。',
          '首次接入支持一键扫描并导入 Cockpit Tools / CC-Switch / Antigravity Tools 历史配置，且支持「不再提醒」持久静默。',
        ],
        actions: [
          {
            label: '管理安全护栏',
            run: () => {
              onOpenChange(false);
              onNavigateGuard();
            },
          },
          {
            label: '打开系统设置',
            run: () => {
              onOpenChange(false);
              onOpenSettings();
            },
          },
        ],
      },
    ],
    [
      onOpenChange,
      onNavigateHome,
      onNavigateQuota,
      onOpenOfficialModal,
      onNavigateProviders,
      onStartPlatformGuide,
      onNavigateMcp,
      onNavigateSkills,
      onNavigateAppearance,
      onNavigateGuard,
      onOpenSettings,
    ],
  );

  const normalizedQ = query.trim().toLowerCase();
  const filteredChapters = useMemo(() => {
    if (!normalizedQ) return chapters;
    return chapters.filter((ch) => {
      const hay = [ch.title, ch.summary, ...ch.keywords, ...ch.steps].join(' ').toLowerCase();
      return hay.includes(normalizedQ);
    });
  }, [chapters, normalizedQ]);

  const toggleChapter = (id: string) => {
    setOpenChapters((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  return (
    <UiDialog
      open={open}
      onOpenChange={onOpenChange}
      title="功能使用手册"
      className="fm-dialog"
      footer={
        <div className="fm-foot">
          <button
            type="button"
            className="fm-foot-dismiss"
            onClick={() => {
              onDismissBanner();
              onOpenChange(false);
            }}
          >
            不再在首页自动提示
          </button>
          <UiButton variant="primary" size="sm" onClick={() => onOpenChange(false)}>
            关闭
          </UiButton>
        </div>
      }
    >
      <div className="fm-root">
        <p className="fm-subtitle">
          选择平台开始新手引导，或搜索添加账号、切号选端、启动预览、MCP 与技能同步等操作。
        </p>

        {/* Search + Utility Bar */}
        <div className="fm-search-bar">
          <div className="fm-search-wrap">
            <Search size={14} className="fm-search-ico" aria-hidden="true" />
            <input
              type="text"
              className="fm-search-input"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索功能、场景或关键词（如：切号、出口 IP、上下文、MCP、技能、桌宠）"
              aria-label="搜索功能使用手册"
            />
            {query && (
              <button
                type="button"
                className="fm-search-clear"
                aria-label="清空搜索"
                onClick={() => setQuery('')}
              >
                <X size={13} />
              </button>
            )}
          </div>
          <UiButton
            variant="outline"
            size="sm"
            title="重置所有平台新手引导为未开始"
            onClick={handleResetAllGuides}
          >
            <RotateCcw size={13} />
            <span>重看引导</span>
          </UiButton>
          <span className="fm-chapter-cnt">共 {filteredChapters.length} 个章节</span>
        </div>

        {/* Per-Platform Onboarding Matrix Card (hidden while searching specific chapter keywords unless query matches '引导') */}
        {(!normalizedQ || normalizedQ.includes('引导') || normalizedQ.includes('新手')) && (
          <section className="fm-guide-card" aria-label="按平台新手引导">
            <div className="fm-guide-card-head">
              <div className="fm-guide-card-title-wrap">
                <span className="fm-guide-ico" aria-hidden="true">
                  <Rocket size={15} />
                </span>
                <div>
                  <h3 className="fm-guide-card-title">新手引导</h3>
                  <p className="fm-guide-card-sub">
                    选择平台，跟着高亮提示添加账号，再切换或启动客户端。已有账号也可只看操作位置。
                  </p>
                </div>
              </div>
              <div className="fm-auto-toggle">
                <UiSwitch
                  label="各平台首次自动引导"
                  checked={autoGuide}
                  onCheckedChange={handleToggleAutoGuide}
                />
              </div>
            </div>

            <div className="fm-plat-grid">
              {visiblePlatforms.map((p) => {
                const st: GuideStatus = statuses[p.id] ?? 'unstarted';
                const statusText =
                  st === 'done' ? '已完成' : st === 'skipped' ? '已跳过' : '未开始';
                return (
                  <div key={p.id} className={`fm-plat-item is-${st}`}>
                    <div className="fm-plat-info">
                      <PlatformLogo id={p.id} size={20} />
                      <div className="fm-plat-meta">
                        <span className="fm-plat-name" title={p.name}>
                          {p.name}
                        </span>
                        <span className={`fm-plat-st is-${st}`}>{statusText}</span>
                      </div>
                    </div>
                    <div className="fm-plat-acts">
                      {st === 'unstarted' && (
                        <button
                          type="button"
                          className="fm-plat-skip"
                          title="跳过该平台引导"
                          onClick={() => updatePlatStatus(p.id, 'skipped')}
                        >
                          跳过
                        </button>
                      )}
                      <button
                        type="button"
                        className="fm-plat-go"
                        onClick={() => {
                          updatePlatStatus(p.id, 'done');
                          onOpenChange(false);
                          onStartPlatformGuide(p.id);
                        }}
                      >
                        {st === 'unstarted' ? (
                          <>
                            <span>开始</span>
                            <ArrowRight size={12} />
                          </>
                        ) : (
                          <>
                            <span>重看</span>
                            <RotateCcw size={11.5} />
                          </>
                        )}
                      </button>
                    </div>
                  </div>
                );
              })}
            </div>

            {orderedPlatforms.length > 8 && (
              <button
                type="button"
                className="fm-show-all-btn"
                onClick={() => setShowAllPlats((v) => !v)}
              >
                {showAllPlats ? '收起平台列表' : `全部 (${orderedPlatforms.length})`}
              </button>
            )}

            <p className="fm-guide-tip">
              第一次上手建议只操作一个平台，先跑通添加与切号流程再批量导入。如果某平台启动路径缺失，可在「选择客户端」弹窗里手动补路径。
            </p>

            <div className="fm-quick-links">
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  onOpenChange(false);
                  onNavigateHome();
                }}
              >
                工作台
              </UiButton>
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  onOpenChange(false);
                  onNavigateProviders();
                }}
              >
                供应商与账号
              </UiButton>
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  onOpenChange(false);
                  onNavigateMcp();
                }}
              >
                MCP 与技能
              </UiButton>
              <UiButton
                variant="outline"
                size="sm"
                onClick={() => {
                  onOpenChange(false);
                  onOpenSettings();
                }}
              >
                前往设置
              </UiButton>
            </div>
          </section>
        )}

        {/* Searchable Expandable Feature Chapters */}
        <section className="fm-chapters" aria-label="功能说明章节">
          {filteredChapters.length === 0 ? (
            <UiEmptyState
              title={`未找到与「${query}」相关的手册内容`}
              description="试试搜索：切号、出口 IP、上下文、MCP、技能、桌宠、护栏"
            >
              <UiButton variant="outline" size="sm" onClick={() => setQuery('')}>
                清空搜索
              </UiButton>
            </UiEmptyState>
          ) : (
            filteredChapters.map((ch) => {
              const expanded = Boolean(normalizedQ) || Boolean(openChapters[ch.id]);
              return (
                <div key={ch.id} className={`fm-chapter${expanded ? ' is-open' : ''}`}>
                  <button
                    type="button"
                    className="fm-chapter-head"
                    aria-expanded={expanded}
                    onClick={() => toggleChapter(ch.id)}
                  >
                    <span className="fm-chapter-ico" aria-hidden="true">
                      {ch.icon}
                    </span>
                    <div className="fm-chapter-copy">
                      <span className="fm-chapter-title">{ch.title}</span>
                      <span className="fm-chapter-summary">{ch.summary}</span>
                    </div>
                    <span className="fm-chapter-chev" aria-hidden="true">
                      {expanded ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                    </span>
                  </button>

                  {expanded && (
                    <div className="fm-chapter-body">
                      <ol className="fm-chapter-steps">
                        {ch.steps.map((s, idx) => (
                          <li key={idx}>{s}</li>
                        ))}
                      </ol>
                      {ch.actions.length > 0 && (
                        <div className="fm-chapter-actions">
                          {ch.actions.map((act) => (
                            <UiButton
                              key={act.label}
                              variant="outline"
                              size="sm"
                              onClick={act.run}
                            >
                              <Layers size={12.5} />
                              <span>{act.label}</span>
                            </UiButton>
                          ))}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })
          )}
        </section>
      </div>
    </UiDialog>
  );
}
