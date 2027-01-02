import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { BarChart3, MessageCircle, Monitor, SlidersHorizontal, Sparkles, X } from 'lucide-react';
import { apiGet, authedUrl } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type { CodexPetItem, CodexPetsResponse } from '@/shared/types';
import {
  useCustomMascots,
  useMascotMedia,
  useMascotPack,
  useSkinsStudio,
} from './diy/diyStore';
import './FloatingMascot.css';

interface OverlayRegionShape {
  kind: 'ellipse' | 'roundrect';
  left: number;
  top: number;
  right: number;
  bottom: number;
  rx: number;
}

interface OverlayRegionPayload {
  vw: number;
  vh: number;
  shapes: OverlayRegionShape[];
}

declare global {
  interface Window {
    ohlaoPetDragWindow?: () => void;
    ohlaoPetSetDragging?: (active: boolean) => void;
    ohlaoPetSetRegions?: (payload: OverlayRegionPayload) => void;
    ohlaoPetCloseOverlay?: () => void;
    ohlaoPetFocusMain?: () => void;
    ohlaoPetOnCursor?: (cb: ((dx: number, dy: number, dist: number) => void) | null) => void;
  }
}

type CodexActionState = 'idle' | 'gaze' | 'follow' | 'wave' | 'jump' | 'working' | 'cheer';

function angleToSector16(dx: number, dy: number): number {
  const deg = ((Math.atan2(dy, dx) * 180) / Math.PI + 360) % 360;
  return Math.round(deg / 22.5) % 16;
}

const MASCOT_POS_STORAGE = 'ohlao_mascot_pos';
const MASCOT_COLLAPSED_STORAGE = 'ohlao_mascot_collapsed';

export interface AiSquadPersona {
  id: string;
  name: string;
  roleTitle: string;
  accent: string;
  idle: string[];
  cheer: string[];
  working: string[];
}

export const AI_SQUAD_PERSONAS: AiSquadPersona[] = [
  {
    id: 'hajimi',
    name: '哈吉米',
    roleTitle: '电子猫娘 · 算力甜心',
    accent: '#FF70A6',
    idle: [
      '哼哼，今天线路全绿超丝滑喵！快夸夸哈吉米和我的四色星发夹~',
      '全速待命中！想查 Bug 还是重构，尽管交给咱们喵！',
      '偷偷帮你瞄了一眼上下文，状态稳稳的，冲呀喵~',
    ],
    cheer: ['搞定啦喵！快验收一下刚刚出炉的新成果吧~'],
    working: ['哈吉米正踩着键盘疯狂推理中，马上出结果喵！'],
  },
  {
    id: 'cmei',
    name: 'C 妹',
    roleTitle: '高冷理工大小姐 · 架构洁癖',
    accent: '#C97B63',
    idle: [
      '红茶刚泡好，环境校验完毕。别拿凑合的设计敷衍我。',
      '代码结构越干净，深夜排障就越体面。继续吧。',
      '所有上下文井井有条，可以安心交付生产代码了。',
    ],
    cheer: ['改动与验证已收口，符合工程规范。请过目。'],
    working: ['正在核验类型边界与异常分支，半成品我不会放行。'],
  },
  {
    id: 'gmei',
    name: 'G 妹',
    roleTitle: '银发白龙御姐 · 硬核靠山',
    accent: '#5B8DEF',
    idle: [
      '这点复杂需求还不值得姐放下手里的拿铁，放心大胆冲。',
      '你只管专心出架构思路，脏活累活交给引擎兜底。',
      '节奏稳得很，今天把核心里程碑一口气拿下吧。',
    ],
    cheer: ['漂亮，干净利落收工！下一个任务随时发令。'],
    working: ['白龙引擎全速运转中，喝口水等几秒就出活。'],
  },
  {
    id: 'dafeiyu',
    name: '大肥鱼',
    roleTitle: '干饭鲸鱼娘 · 省 Token 战神',
    accent: '#38BDF8',
    idle: [
      '强调一下这不是胖，是流体力学黄金流线型！今天也要省着用 Token~',
      '缓存命中就是多赚两份卤蛋，冲呀！',
      '记得多看用量与额度，口粮够不够一眼就知道！',
    ],
    cheer: ['出餐啦！香喷喷的代码已经端上桌，快尝尝~'],
    working: ['咕噜咕噜，正在高效吞吐代码白米饭，马上出餐！'],
  },
  {
    id: 'luna-lab',
    name: '红后',
    roleTitle: '蜂巢主控 AI · 冷静观察者',
    accent: '#EF4444',
    idle: [
      '推眼镜。工作区状态正常，依赖清晰，无须人工干预。',
      '冰美式还剩半杯，代码链路健康度处于高水位。',
      '保持聚焦：定位根因、最小改动、实测验证。',
    ],
    cheer: ['任务闭环完成。三句话总结：改好了、测过了、可验收。'],
    working: ['蜂巢主控正在扫描调用链与符号依赖，请稍候。'],
  },
  {
    id: 'doubao',
    name: '豆包',
    roleTitle: '邻家元气妹妹 · 秒回热场王',
    accent: '#22C55E',
    idle: [
      '来咯来咯！今天写代码写文档都顺顺当当，包在我身上！',
      '趁手感好赶紧一口气把需求做完，然后开心收工！',
      '有啥灵感随时丢进输入框，豆包随时元气陪跑~',
    ],
    cheer: ['叮咚！新鲜出炉的代码做好啦，快来看看满不满意~'],
    working: ['收到收到！豆包正在飞快翻文件敲代码，马上就好！'],
  },
  {
    id: 'kmei',
    name: 'K 妹',
    roleTitle: '超长记忆学霸甜妹 · 越之安',
    accent: '#9B6B9E',
    idle: [
      '怎么又甩这么大仓库过来……好啦好啦，两秒帮你划完重点！',
      '银色弯月发夹信号满格，超长上下文随便喂，稳！',
      '复杂重构记得拆步验证，小本本已经帮你记好啦~',
    ],
    cheer: ['重点全划好、改动全落盘啦！快去验收吧哼~'],
    working: ['荧光笔高速划重点中……正在整合上下文与代码改动~'],
  },
];

interface MascotPos {
  right: number;
  bottom: number;
}

function loadSavedPos(): MascotPos {
  try {
    const raw = localStorage.getItem(MASCOT_POS_STORAGE);
    if (raw) {
      const p = JSON.parse(raw) as Partial<MascotPos>;
      if (typeof p.right === 'number' && typeof p.bottom === 'number') {
        return {
          right: Math.max(12, Math.min(window.innerWidth - 110, p.right)),
          bottom: Math.max(38, Math.min(window.innerHeight - 120, p.bottom)),
        };
      }
    }
  } catch {
    // ignore
  }
  return { right: 20, bottom: 44 };
}

function loadCollapsed(): boolean {
  try {
    return localStorage.getItem(MASCOT_COLLAPSED_STORAGE) === '1';
  } catch {
    return false;
  }
}

export function FloatingMascot({ overlayMode = false }: { overlayMode?: boolean }) {
  const { state, updateInfo, openDiyItem, openClientZone } = useApp();
  const { skinsState, diy, patchDiyDraft, saveDiyScopes, refreshSkins } = useSkinsStudio();
  const portraitPack = useMascotPack();
  const customMascots = useCustomMascots();
  const { videos: videoPack } = useMascotMedia();

  const installedMascotSet = useMemo(() => {
    const base = new Set<string>(
      skinsState?.coreMascotIds?.length ? skinsState.coreMascotIds : ['hajimi', 'gmei'],
    );
    for (const id of skinsState?.installedMascotIds ?? []) if (id) base.add(id);
    if (diy.mascotMember) base.add(diy.mascotMember);
    return base;
  }, [skinsState?.coreMascotIds, skinsState?.installedMascotIds, diy.mascotMember]);

  const allPersonas = useMemo<AiSquadPersona[]>(() => {
    const visibleSquad = AI_SQUAD_PERSONAS.filter((p) => installedMascotSet.has(p.id));
    const customMapped: AiSquadPersona[] = customMascots.map((cm) => ({
      id: cm.id,
      name: cm.name,
      roleTitle: cm.roleTitle || '自定义桌宠',
      accent: cm.accent || '#38BDF8',
      idle: [
        cm.greeting || `你好呀，我是 ${cm.name}，正在陪你高效编码~`,
        `${cm.name} 全绿值班中，有新任务随时呼唤我！`,
      ],
      cheer: [`${cm.name} 报道：刚刚的操作顺利搞定啦~`],
      working: [`${cm.name} 正在紧盯任务进度，请稍候…`],
    }));
    return [...visibleSquad, ...customMapped];
  }, [installedMascotSet, customMascots]);

  const petModeOff = diy.petType === 'pixel' || diy.petType === 'off';
  const enabled = Boolean(diy.mascotEnabled) && !petModeOff;
  const hiddenByDesktopOverlay =
    !overlayMode && Boolean(diy.desktopOverlay) && (state?.os === 'windows' || !state);
  const activePersona = useMemo(
    () => allPersonas.find((p) => p.id === diy.mascotMember) ?? allPersonas[0],
    [allPersonas, diy.mascotMember],
  );

  const [pos, setPos] = useState<MascotPos>(loadSavedPos);
  const [collapsed, setCollapsed] = useState<boolean>(loadCollapsed);
  const [pickerOpen, setPickerOpen] = useState(false);
  const [pickerTab, setPickerTab] = useState<'squad' | 'codex'>(() =>
    diy.petType === 'codex' ? 'codex' : 'squad',
  );
  const [codexPets, setCodexPets] = useState<CodexPetItem[]>([]);
  const [spriteFrame, setSpriteFrame] = useState(0);
  const [cursorSector, setCursorSector] = useState(0);
  const [facingLeft, setFacingLeft] = useState(false);
  const [leanVec, setLeanVec] = useState<{ x: number; y: number; tilt: number }>({ x: 0, y: 0, tilt: 0 });
  const [codexAction, setCodexAction] = useState<CodexActionState>('idle');
  const [dragging, setDragging] = useState(false);
  const [bouncing, setBouncing] = useState(false);
  const [burstTick, setBurstTick] = useState(0);
  const [videoReady, setVideoReady] = useState(false);
  const [overlayReady, setOverlayReady] = useState(!overlayMode);
  const [mood, setMood] = useState<'idle' | 'working' | 'cheer'>('idle');
  const [lineIdx, setLineIdx] = useState(0);
  const [bubbleAwake, setBubbleAwake] = useState(false);
  const [hasPendingAlert, setHasPendingAlert] = useState(false);
  const bubbleTimerRef = useRef<number | null>(null);
  const wakeBubble = useCallback((ms = 7000) => {
    setBubbleAwake(true);
    if (bubbleTimerRef.current) window.clearTimeout(bubbleTimerRef.current);
    bubbleTimerRef.current = window.setTimeout(() => setBubbleAwake(false), ms);
  }, []);
  const closeBubble = useCallback(() => {
    if (bubbleTimerRef.current) {
      window.clearTimeout(bubbleTimerRef.current);
      bubbleTimerRef.current = null;
    }
    setBubbleAwake(false);
  }, []);
  const [customBubble, setCustomBubble] = useState<{
    status: string;
    line: string;
    ctaLabel?: string;
    onCta?: () => void;
  } | null>(null);

  const lowQuotaAlert = useMemo(() => {
    const accs = state?.officialAccounts ?? [];
    for (const acc of accs) {
      const buckets = acc.quota?.buckets ?? [];
      for (const b of buckets) {
        if (typeof b.remainingPct === 'number' && b.remainingPct >= 0 && b.remainingPct < 20) {
          const bLabel = b.label || b.key || '主模型';
          return {
            key: `${acc.id}:${bLabel}:${Math.floor(b.remainingPct / 5)}`,
            platform: acc.platform || 'antigravity',
            accountLabel: acc.label || acc.email || acc.platform,
            bucketLabel: bLabel,
            pct: Math.round(b.remainingPct),
          };
        }
      }
    }
    return null;
  }, [state?.officialAccounts]);

  const alertedLowQuotaRef = useRef<string>('');
  const alertedUpdateRef = useRef<string>('');
  const dockRef = useRef<HTMLDivElement | null>(null);
  const idleDecayTimerRef = useRef<number | null>(null);
  const jumpTimerRef = useRef<number | null>(null);
  const lastCursorTsRef = useRef<number>(0);

  const loadCodexPets = useCallback(() => {
    void apiGet<CodexPetsResponse>('/api/codex/pets')
      .then((res) => {
        if (Array.isArray(res?.installed)) {
          setCodexPets(res.installed);
        }
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    loadCodexPets();
  }, [loadCodexPets]);

  useEffect(() => {
    if (pickerOpen) {
      loadCodexPets();
    }
  }, [pickerOpen, loadCodexPets]);

  // Picker & bubble dismiss: Esc or pointer down outside the dock.
  useEffect(() => {
    if (!pickerOpen && !bubbleAwake) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setPickerOpen(false);
        closeBubble();
      }
    };
    const onDown = (e: PointerEvent) => {
      if (dockRef.current && !dockRef.current.contains(e.target as Node)) {
        setPickerOpen(false);
        closeBubble();
      }
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('pointerdown', onDown, true);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('pointerdown', onDown, true);
    };
  }, [pickerOpen, bubbleAwake, closeBubble]);

  const activeCodexPet = useMemo<CodexPetItem | null>(() => {
    if (diy.petType !== 'codex' || codexPets.length === 0) return null;
    if (diy.codexPetId) {
      const hit = codexPets.find((p) => p.id === diy.codexPetId || p.dirName === diy.codexPetId);
      if (hit) return hit;
    }
    return codexPets[0] ?? null;
  }, [codexPets, diy.codexPetId, diy.petType]);

  const isCodexSpriteMode = Boolean(activeCodexPet);
  const activePetName = activeCodexPet ? activeCodexPet.displayName : activePersona.name;

  const reportOverlayHitRects = useCallback(() => {
    if (!overlayMode || typeof window.ohlaoPetSetRegions !== 'function') return;
    const root = dockRef.current;
    if (!root) return;
    const shapes: OverlayRegionShape[] = [];
    const addEl = (sel: string, kind: 'ellipse' | 'roundrect', rxOverride?: number) => {
      const el = root.querySelector<HTMLElement>(sel);
      if (!el) return;
      const r = el.getBoundingClientRect();
      if (r.width < 2 || r.height < 2) return;
      const rx = rxOverride ?? Math.min(r.width, r.height) / 2;
      shapes.push({
        kind,
        left: r.left,
        top: r.top,
        right: r.right,
        bottom: r.bottom,
        rx,
      });
    };

    if (collapsed) {
      addEl('.ohlao-pet-collapsed-pill', 'roundrect');
    } else {
      if (isCodexSpriteMode) {
        addEl('.ohlao-pet-codex-box', 'roundrect', 22);
      } else {
        addEl('.ohlao-pet-avatar-orb', 'ellipse');
      }
      addEl('.ohlao-pet-hover-pill', 'roundrect');
      if (diy.mascotBubble !== false && bubbleAwake) {
        addEl('.ohlao-pet-cloud-body', 'roundrect', 22);
        addEl('.ohlao-pet-name-sticker', 'roundrect');
        addEl('.ohlao-pet-tail.tail-lg', 'ellipse');
        addEl('.ohlao-pet-tail.tail-sm', 'ellipse');
      }
      if (pickerOpen) {
        addEl('.ohlao-pet-picker', 'roundrect', 16);
      }
    }

    if (shapes.length > 0) {
      window.ohlaoPetSetRegions({
        vw: window.innerWidth,
        vh: window.innerHeight,
        shapes,
      });
    }
  }, [overlayMode, collapsed, pickerOpen, bubbleAwake, diy.mascotBubble, isCodexSpriteMode]);

  useEffect(() => {
    if (!overlayMode) return;
    if (!skinsState || !enabled) return;
    let raf2 = 0;
    const raf1 = window.requestAnimationFrame(() => {
      raf2 = window.requestAnimationFrame(() => {
        setOverlayReady(true);
        reportOverlayHitRects();
      });
    });
    const t1 = window.setTimeout(reportOverlayHitRects, 220);
    const t2 = window.setTimeout(reportOverlayHitRects, 520);
    let ro: ResizeObserver | null = null;
    if (typeof ResizeObserver !== 'undefined' && dockRef.current) {
      ro = new ResizeObserver(() => reportOverlayHitRects());
      ro.observe(dockRef.current);
    }
    window.addEventListener('resize', reportOverlayHitRects);
    return () => {
      window.cancelAnimationFrame(raf1);
      window.cancelAnimationFrame(raf2);
      window.clearTimeout(t1);
      window.clearTimeout(t2);
      ro?.disconnect();
      window.removeEventListener('resize', reportOverlayHitRects);
    };
  }, [overlayMode, skinsState, reportOverlayHitRects, collapsed, pickerOpen, bubbleAwake, diy.mascotBubble, diy.mascotSize, customBubble, lineIdx, enabled]);

  const moodTimerRef = useRef<number | null>(null);
  const dragRef = useRef<{
    startX: number;
    startY: number;
    startRight: number;
    startBottom: number;
    moved: boolean;
  } | null>(null);

  const triggerMood = (
    nextMood: 'working' | 'cheer',
    status?: string,
    line?: string,
    ms = 4800,
    cta?: { label: string; onClick: () => void },
    openBubble = false,
  ) => {
    setMood(nextMood);
    if (openBubble) {
      wakeBubble(Math.max(ms, 4000));
    } else if (line) {
      setHasPendingAlert(true);
    }
    if (line) {
      setCustomBubble({
        status: status || `${activePetName} · 值班中`,
        line,
        ctaLabel: cta?.label,
        onCta: cta?.onClick,
      });
    }
    if (moodTimerRef.current) window.clearTimeout(moodTimerRef.current);
    if (openBubble) {
      moodTimerRef.current = window.setTimeout(() => {
        setMood('idle');
        setCustomBubble(null);
      }, ms);
    }
  };

  // Appearance <-> mascot linkage: theme/workshop actions update pet mood quietly
  // without auto-popping the 296px bubble over bottom-right charts/calendars.
  useEffect(() => {
    const onSay = (e: Event) => {
      const d = (e as CustomEvent<{ line?: string; status?: string }>).detail;
      if (d?.line) triggerMood('cheer', d.status || `${activePetName} · 换装完成`, d.line, 5200, undefined, false);
    };
    window.addEventListener('ohlao:mascot-say', onSay);
    return () => window.removeEventListener('ohlao:mascot-say', onSay);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activePetName]);

  useEffect(() => {
    const onResize = () => {
      setPos((prev) => ({
        right: Math.max(12, Math.min(window.innerWidth - 110, prev.right)),
        bottom: Math.max(38, Math.min(window.innerHeight - 120, prev.bottom)),
      }));
    };
    window.addEventListener('resize', onResize);
    return () => {
      window.removeEventListener('resize', onResize);
      if (moodTimerRef.current) window.clearTimeout(moodTimerRef.current);
    };
  }, []);

  // Watch live official account quota — queue subtle dot alert without blocking charts/calendars
  useEffect(() => {
    if (!enabled || !lowQuotaAlert) return;
    if (alertedLowQuotaRef.current !== lowQuotaAlert.key) {
      alertedLowQuotaRef.current = lowQuotaAlert.key;
      triggerMood(
        'working',
        `${activePetName} · 额度预警`,
        `${lowQuotaAlert.accountLabel} 的 ${lowQuotaAlert.bucketLabel} 剩余仅 ${lowQuotaAlert.pct}%，注意切换账号或走中转~`,
        9000,
        { label: '去切号', onClick: () => openClientZone(lowQuotaAlert.platform) },
        false,
      );
    }
  }, [enabled, lowQuotaAlert, activePetName, openClientZone]);

  // Watch auto-update availability — queue gentle alert without auto-popping bubble
  useEffect(() => {
    if (!enabled) return;
    const latest = updateInfo?.latestVersion;
    if ((updateInfo?.updateAvailable || updateInfo?.hasUpdate) && latest && alertedUpdateRef.current !== latest) {
      alertedUpdateRef.current = latest;
      const appTitle = state?.brand?.displayName || state?.brand?.appName || 'TomoDesk';
      triggerMood(
        'cheer',
        `${activePetName} · 发现新版`,
        `${appTitle} v${latest} 已发布，点右上角「升级」即可一键同步更新~`,
        8000,
        undefined,
        false,
      );
    }
  }, [enabled, updateInfo?.updateAvailable, updateInfo?.hasUpdate, updateInfo?.latestVersion, activePetName]);

  // Overlay process stays live-synced with main window DIY changes
  useEffect(() => {
    if (!overlayMode) return;
    const sync = () => {
      void refreshSkins();
    };
    const timer = window.setInterval(sync, 4000);
    window.addEventListener('focus', sync);
    return () => {
      window.clearInterval(timer);
      window.removeEventListener('focus', sync);
    };
  }, [overlayMode, refreshSkins]);

  // Subscribe to live /api/pet/events SSE stream
  useEffect(() => {
    if (!enabled || hiddenByDesktopOverlay) return;
    let es: EventSource | null = null;
    try {
      es = new EventSource(authedUrl('/api/pet/events?replay=0'));
      es.onmessage = (e) => {
        try {
          const ev = JSON.parse(e.data) as { kind?: string; title?: string; message?: string };
          if (overlayMode) {
            void refreshSkins();
          }
          if (ev.title || ev.message) {
            const nextMood = ev.kind === 'cache_drop' || ev.kind === 'low_balance' ? 'working' : 'cheer';
            triggerMood(
              nextMood,
              `${activePetName} · ${ev.title || '事件播报'}`,
              ev.message || activePersona.cheer[0],
              5600,
              undefined,
              false,
            );
          }
        } catch {
          // ignore malformed event
        }
      };
    } catch {
      // ignore SSE errors
    }
    return () => {
      es?.close();
    };
  }, [enabled, hiddenByDesktopOverlay, overlayMode, refreshSkins, activePersona.name, activePersona.cheer]);

  const videoState =
    mood === 'cheer' ? 'cheer' : mood === 'working' ? 'working' : 'idle';
  const memberVideos = videoPack[activePersona.id];
  const rawVideoRoute = memberVideos?.[videoState] || memberVideos?.idle || '';
  const videoSrc = rawVideoRoute ? authedUrl(rawVideoRoute) : '';

  useEffect(() => {
    setVideoReady(false);
  }, [videoSrc]);

  // Wait for persisted DIY config before painting overlay so it never flashes default bubble/size on startup.
  // NOTE: no early return here — hooks below must run unconditionally (React #310 white-screen fix).
  const mascotHidden = (overlayMode && !skinsState) || !enabled || hiddenByDesktopOverlay;

  const portraits = portraitPack[activePersona.id] ?? portraitPack.hajimi;
  const imgSrc =
    (mood === 'cheer' && portraits?.cheer) ||
    (mood === 'working' && portraits?.working) ||
    portraits?.avatar ||
    '';

  const statusText =
    customBubble?.status ||
    `${activePetName} · ${
      mood === 'working' ? '编码护航中' : mood === 'cheer' ? '开心雀跃' : '值班中'
    }`;

  const bubbleLine =
    customBubble?.line ||
    (mood === 'cheer'
      ? activePersona.cheer[0]
      : mood === 'working'
        ? activePersona.working[0]
        : activePersona.idle[lineIdx % activePersona.idle.length]);

  const sizeClass =
    diy.mascotSize === 'compact'
      ? ' is-size-compact'
      : diy.mascotSize === 'large'
        ? ' is-size-large'
        : '';

  // 16-direction global cursor follow (Rust desktop stream in overlayMode + window pointermove in main window)
  useEffect(() => {
    if (!enabled || hiddenByDesktopOverlay || collapsed) return;
    const handleVector = (dx: number, dy: number, dist: number) => {
      if (dragging) return;
      const now = Date.now();
      const sector = angleToSector16(dx, dy);
      setCursorSector(sector);
      if (dx < -16) setFacingLeft(true);
      else if (dx > 16) setFacingLeft(false);

      const rad = (sector * 22.5 * Math.PI) / 180;
      const strength = Math.min(1, dist / 260);
      setLeanVec({
        x: Math.cos(rad) * 3.5 * strength,
        y: Math.sin(rad) * 2.5 * strength,
        tilt: Math.cos(rad) * 3.2 * strength,
      });

      const dt = now - lastCursorTsRef.current;
      lastCursorTsRef.current = now;
      setCodexAction((cur) => {
        if (cur === 'jump' || cur === 'cheer' || cur === 'working') return cur;
        if (dist < 105) return 'wave';
        if (activeCodexPet && activeCodexPet.rows >= 11) {
          return dt < 85 && dist > 180 ? 'follow' : 'gaze';
        }
        return 'follow';
      });

      if (idleDecayTimerRef.current) window.clearTimeout(idleDecayTimerRef.current);
      idleDecayTimerRef.current = window.setTimeout(() => {
        setCodexAction((cur) => (cur === 'jump' || cur === 'cheer' || cur === 'working' ? cur : 'idle'));
        setLeanVec({ x: 0, y: 0, tilt: 0 });
      }, 2200);
    };

    if (overlayMode && typeof window.ohlaoPetOnCursor === 'function') {
      window.ohlaoPetOnCursor(handleVector);
      return () => {
        window.ohlaoPetOnCursor?.(null);
        if (idleDecayTimerRef.current) window.clearTimeout(idleDecayTimerRef.current);
      };
    }

    const onPointerMove = (e: PointerEvent) => {
      const stage = dockRef.current?.querySelector<HTMLElement>('.ohlao-pet-stage');
      if (!stage) return;
      const r = stage.getBoundingClientRect();
      const dx = e.clientX - (r.left + r.width / 2);
      const dy = e.clientY - (r.top + r.height / 2);
      handleVector(dx, dy, Math.hypot(dx, dy));
    };
    window.addEventListener('pointermove', onPointerMove, { passive: true });
    return () => {
      window.removeEventListener('pointermove', onPointerMove);
      if (idleDecayTimerRef.current) window.clearTimeout(idleDecayTimerRef.current);
    };
  }, [enabled, hiddenByDesktopOverlay, collapsed, overlayMode, dragging, activeCodexPet]);

  // Sync mood -> Codex sprite action
  useEffect(() => {
    if (mood === 'cheer') {
      setCodexAction('cheer');
    } else if (mood === 'working') {
      setCodexAction('working');
    } else {
      setCodexAction((cur) => (cur === 'cheer' || cur === 'working' ? 'idle' : cur));
    }
  }, [mood]);

  // Animate Codex spritesheet frames
  const codexSpriteMeta = useMemo(() => {
    if (!activeCodexPet) return null;
    const cols = Math.max(1, activeCodexPet.cols || 8);
    const rows = Math.max(1, activeCodexPet.rows || 9);
    if (codexAction === 'gaze' && rows >= 11) {
      const row = cursorSector < 8 ? 9 : 10;
      const col = cursorSector % 8;
      return { cols, rows, row, colFixed: col, frames: 1, ms: 200, flip: false };
    }
    switch (codexAction) {
      case 'follow':
        return { cols, rows, row: Math.min(rows - 1, 1), colFixed: -1, frames: Math.min(cols, 8), ms: 120, flip: facingLeft };
      case 'wave':
        return { cols, rows, row: Math.min(rows - 1, 3), colFixed: -1, frames: Math.min(cols, 4), ms: 170, flip: facingLeft };
      case 'jump':
        return { cols, rows, row: Math.min(rows - 1, 4), colFixed: -1, frames: Math.min(cols, 5), ms: 130, flip: facingLeft };
      case 'working':
        return { cols, rows, row: Math.min(rows - 1, 6), colFixed: -1, frames: Math.min(cols, 6), ms: 180, flip: facingLeft };
      case 'cheer':
        return { cols, rows, row: Math.min(rows - 1, 8), colFixed: -1, frames: Math.min(cols, 6), ms: 140, flip: false };
      default:
        return { cols, rows, row: 0, colFixed: -1, frames: Math.min(cols, 6), ms: 190, flip: facingLeft };
    }
  }, [activeCodexPet, codexAction, cursorSector, facingLeft]);

  useEffect(() => {
    if (!codexSpriteMeta || codexSpriteMeta.colFixed >= 0) return;
    setSpriteFrame(0);
    const total = Math.max(1, codexSpriteMeta.frames);
    const id = window.setInterval(() => {
      setSpriteFrame((f) => (f + 1) % total);
    }, codexSpriteMeta.ms);
    return () => window.clearInterval(id);
  }, [codexSpriteMeta?.row, codexSpriteMeta?.frames, codexSpriteMeta?.ms, codexSpriteMeta?.colFixed]);

  // Clear drag lock on window blur so native drag never sticks
  useEffect(() => {
    if (!overlayMode) return;
    const release = () => {
      dragRef.current = null;
      setDragging(false);
      window.ohlaoPetSetDragging?.(false);
    };
    window.addEventListener('blur', release);
    window.addEventListener('pointerup', release);
    return () => {
      window.removeEventListener('blur', release);
      window.removeEventListener('pointerup', release);
    };
  }, [overlayMode]);

  if (mascotHidden) return null;

  const startDrag = (e: React.PointerEvent<HTMLElement>) => {
    if (e.button !== 0) return;
    const hitBtn = (e.target as HTMLElement).closest('button');
    if (hitBtn && hitBtn !== e.currentTarget) return;
    if (overlayMode) {
      // Lock click-through OFF immediately at pointerdown before OS native drag kicks in
      window.ohlaoPetSetDragging?.(true);
    } else {
      try {
        e.currentTarget.setPointerCapture(e.pointerId);
      } catch {
        // ignore capture errors
      }
    }
    dragRef.current = {
      startX: e.clientX,
      startY: e.clientY,
      startRight: pos.right,
      startBottom: pos.bottom,
      moved: false,
    };
    setDragging(true);
  };

  const cancelDrag = (e: React.PointerEvent<HTMLElement>) => {
    if (!dragRef.current) return;
    dragRef.current = null;
    setDragging(false);
    if (overlayMode) {
      window.ohlaoPetSetDragging?.(false);
    } else {
      try {
        e.currentTarget.releasePointerCapture(e.pointerId);
      } catch {
        // ignore
      }
    }
  };

  const moveDrag = (e: React.PointerEvent<HTMLElement>) => {
    if (!dragRef.current) return;
    if (e.buttons === 0) {
      cancelDrag(e);
      return;
    }
    const dx = e.clientX - dragRef.current.startX;
    const dy = e.clientY - dragRef.current.startY;
    if (Math.abs(dx) > 3 || Math.abs(dy) > 3) {
      dragRef.current.moved = true;
      if (overlayMode && typeof window.ohlaoPetDragWindow === 'function') {
        dragRef.current = null;
        window.ohlaoPetDragWindow();
        return;
      }
    }
    if (!overlayMode) {
      const nextRight = Math.max(12, Math.min(window.innerWidth - 104, dragRef.current.startRight - dx));
      const nextBottom = Math.max(36, Math.min(window.innerHeight - 110, dragRef.current.startBottom - dy));
      setPos({ right: nextRight, bottom: nextBottom });
    }
  };

  const endDrag = (e: React.PointerEvent<HTMLElement>, onClick: () => void) => {
    if (!dragRef.current) {
      if (overlayMode) {
        setDragging(false);
        window.ohlaoPetSetDragging?.(false);
      }
      return;
    }
    const moved = dragRef.current.moved;
    const finalPos = {
      right: Math.max(12, Math.min(window.innerWidth - 104, dragRef.current.startRight - (e.clientX - dragRef.current.startX))),
      bottom: Math.max(36, Math.min(window.innerHeight - 110, dragRef.current.startBottom - (e.clientY - dragRef.current.startY))),
    };
    dragRef.current = null;
    setDragging(false);
    if (overlayMode) {
      window.ohlaoPetSetDragging?.(false);
    } else {
      try {
        e.currentTarget.releasePointerCapture(e.pointerId);
      } catch {
        // ignore
      }
    }
    if (moved) {
      if (!overlayMode) {
        try {
          localStorage.setItem(MASCOT_POS_STORAGE, JSON.stringify(finalPos));
        } catch {
          // ignore
        }
      }
    } else {
      onClick();
    }
  };

  const handlePoke = () => {
    setBouncing(true);
    setBurstTick((t) => t + 1);
    setCodexAction('jump');
    if (jumpTimerRef.current) window.clearTimeout(jumpTimerRef.current);
    jumpTimerRef.current = window.setTimeout(() => {
      setCodexAction((cur) => (cur === 'jump' ? 'idle' : cur));
    }, 850);
    window.setTimeout(() => setBouncing(false), 340);
    setHasPendingAlert(false);
    if (!bubbleAwake && customBubble) {
      wakeBubble(customBubble.ctaLabel ? 9000 : 5600);
      return;
    }
    setLineIdx((n) => n + 1);
    if (customBubble?.ctaLabel) {
      wakeBubble(9000);
      return;
    }
    setCustomBubble(null);
    triggerMood(
      'cheer',
      `${activePetName} · 开心雀跃`,
      activePersona.idle[(lineIdx + 1) % activePersona.idle.length],
      4800,
      undefined,
      true,
    );
  };

  const handleSelectPersona = async (memberId: string) => {
    const next = allPersonas.find((p) => p.id === memberId) ?? allPersonas[0];
    setPickerOpen(false);
    setLineIdx(0);
    setCustomBubble({ status: `${next.name} · 值班中`, line: next.idle[0] });
    patchDiyDraft({ mascotMember: next.id, mascotEnabled: true, petType: '3d', composerPetDisabled: true });
    try {
      await saveDiyScopes({
        diyPatch: { mascotMember: next.id, mascotEnabled: true, petType: '3d', composerPetDisabled: true },
        scopes: ['mascot'],
        applyNow: false,
      });
    } catch {
      // keep optimistic switch
    }
  };

  const handleSelectCodexPet = async (pet: CodexPetItem) => {
    setPickerOpen(false);
    setCodexAction('wave');
    setCustomBubble({ status: `${pet.displayName} · 16 向跟随中`, line: `${pet.displayName} 已上岗，移动鼠标看看我的视线跟随~` });
    patchDiyDraft({ petType: 'codex', codexPetId: pet.id, mascotEnabled: true, composerPetDisabled: true });
    try {
      await saveDiyScopes({
        diyPatch: { petType: 'codex', codexPetId: pet.id, mascotEnabled: true, composerPetDisabled: true },
        scopes: ['mascot'],
        applyNow: false,
      });
    } catch {
      // keep optimistic switch
    }
  };

  const handleToggleBubble = async () => {
    if (bubbleAwake) {
      closeBubble();
      return;
    }
    if (diy.mascotBubble === false) {
      patchDiyDraft({ mascotBubble: true });
      try {
        await saveDiyScopes({ diyPatch: { mascotBubble: true }, scopes: ['mascot'], applyNow: false });
      } catch {
        // ignore
      }
    }
    setHasPendingAlert(false);
    wakeBubble(7000);
  };

  const toggleCollapsed = (next: boolean) => {
    setPickerOpen(false);
    setCollapsed(next);
    try {
      localStorage.setItem(MASCOT_COLLAPSED_STORAGE, next ? '1' : '0');
    } catch {
      // ignore
    }
  };

  const handleDetachToDesktop = async () => {
    patchDiyDraft({ desktopOverlay: true, petType: '3d', mascotEnabled: true, composerPetDisabled: true });
    try {
      await saveDiyScopes({
        diyPatch: { desktopOverlay: true, petType: '3d', mascotEnabled: true, composerPetDisabled: true },
        scopes: ['mascot'],
        applyNow: false,
      });
    } catch {
      // ignore
    }
  };

  return (
    <div
      ref={dockRef}
      className={`ohlao-pet-dock${sizeClass}${overlayMode ? ' is-overlay-mode' : ''}${overlayMode && !overlayReady ? ' is-booting' : ''}${dragging ? ' is-dragging' : ''}${pickerOpen ? ' is-picker-open' : ''}`}
      style={{
        right: overlayMode ? 24 : pos.right,
        bottom: overlayMode ? 22 : pos.bottom,
        ['--pet-accent' as string]: activePersona.accent,
      }}
      aria-label="桌宠"
    >
      {collapsed ? (
        <button
          type="button"
          className="ohlao-pet-collapsed-pill"
          title={`点击呼出 ${activePersona.name} · 按住拖动位置`}
          onPointerDown={startDrag}
          onPointerMove={moveDrag}
          onPointerUp={(e) => endDrag(e, () => toggleCollapsed(false))}
          onPointerCancel={cancelDrag}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              toggleCollapsed(false);
            }
          }}
        >
          {imgSrc && <img className="ohlao-pet-collapsed-avatar" src={imgSrc} alt={activePersona.name} draggable={false} />}
          <span
            className={`ohlao-pet-status-dot${lowQuotaAlert ? ' is-alert' : mood === 'working' ? ' is-working' : ''}`}
          />
          <span>呼出 {activePersona.name}</span>
        </button>
      ) : (
        <div className="ohlao-pet-expanded">
          {/* Cloud speech bubble — strictly opens on explicit user click */}
          <div
            className={`ohlao-pet-cloud-wrap${diy.mascotBubble === false || !bubbleAwake ? ' is-hidden' : ''}`}
            onPointerEnter={() => {
              if (bubbleAwake) wakeBubble(7000);
            }}
            onPointerDown={startDrag}
            onPointerMove={moveDrag}
            onPointerUp={(e) => endDrag(e, handlePoke)}
            onPointerCancel={cancelDrag}
          >
            <div className="ohlao-pet-name-sticker">
              <span className={`ohlao-pet-status-dot${mood === 'working' ? ' is-working' : ''}`} />
              <span>{statusText}</span>
            </div>
            <span className="ohlao-pet-sparkle sparkle-a" aria-hidden="true">✧</span>
            <span className="ohlao-pet-sparkle sparkle-b" aria-hidden="true">✧</span>
            <div className="ohlao-pet-cloud-body">
              <svg className="ohlao-pet-cloud-svg" viewBox="0 0 320 160" preserveAspectRatio="none" aria-hidden="true">
                <path
                  className="ohlao-pet-cloud-path"
                  d="M52 134 C22 136 8 118 10 92 C11 72 20 56 35 47 C36 22 62 12 92 18 C103 20 112 24 119 28 C134 10 176 8 198 24 C204 28 208 29 213 27 C232 14 268 18 282 40 C285 45 288 47 292 49 C308 58 314 78 310 100 C306 122 288 136 262 134 C246 146 216 148 194 138 C174 148 144 148 124 138 C102 148 72 146 52 134 Z"
                />
              </svg>
              <p className="ohlao-pet-cloud-text" aria-live="polite">{bubbleLine}</p>
              {customBubble?.ctaLabel && customBubble.onCta && (
                <button
                  type="button"
                  className="ohlao-pet-cloud-cta"
                  onPointerDown={(e) => e.stopPropagation()}
                  onClick={(e) => {
                    e.stopPropagation();
                    customBubble.onCta?.();
                  }}
                >
                  {customBubble.ctaLabel}
                </button>
              )}
            </div>
            <span className="ohlao-pet-tail tail-lg" aria-hidden="true" />
            <span className="ohlao-pet-tail tail-sm" aria-hidden="true" />
          </div>

          {/* Real 60fps 3D video + anime portrait orb OR frameless Codex 16-dir sprite pet */}
          <div
            className={`ohlao-pet-stage${isCodexSpriteMode ? ' is-codex-sprite' : ''}`}
            title={
              lowQuotaAlert
                ? `额度预警：${lowQuotaAlert.accountLabel} (${lowQuotaAlert.pct}%) · 点击查看`
                : `点击展开 ${activePetName} 对话 · 按住拖动位置`
            }
            onPointerDown={startDrag}
            onPointerMove={moveDrag}
            onPointerUp={(e) => endDrag(e, handlePoke)}
            onPointerCancel={cancelDrag}
            onDoubleClick={(e) => {
              if ((e.target as HTMLElement).closest('button')) return;
              if (overlayMode) window.ohlaoPetFocusMain?.();
            }}
          >
            {!bubbleAwake && (Boolean(lowQuotaAlert) || hasPendingAlert) && (
              <span
                className={`ohlao-pet-alert-dot${lowQuotaAlert ? ' is-low-quota' : ''}`}
                aria-label={lowQuotaAlert ? '存在低额度预警' : '有新消息'}
              />
            )}
            {burstTick > 0 && (
              <div key={burstTick} className="ohlao-pet-burst" aria-hidden="true">
                <span className="ohlao-pet-burst-p p1">✧</span>
                <span className="ohlao-pet-burst-p p2">✧</span>
                <span className="ohlao-pet-burst-p p3">⋆</span>
                <span className="ohlao-pet-burst-p p4">⋆</span>
              </div>
            )}
            {isCodexSpriteMode && activeCodexPet && codexSpriteMeta ? (
              <div
                className={`ohlao-pet-codex-box${bouncing ? ' is-bouncing' : ''}`}
                style={{
                  transform: `translate3d(${leanVec.x.toFixed(1)}px, ${leanVec.y.toFixed(1)}px, 0)`,
                }}
              >
                <div
                  className="ohlao-pet-codex-sprite"
                  role="img"
                  aria-label={activeCodexPet.displayName}
                  style={{
                    backgroundImage: `url("${authedUrl(activeCodexPet.spriteUrl)}")`,
                    backgroundSize: `${codexSpriteMeta.cols * 100}% ${codexSpriteMeta.rows * 100}%`,
                    backgroundPosition: `${
                      codexSpriteMeta.cols > 1
                        ? ((codexSpriteMeta.colFixed >= 0 ? codexSpriteMeta.colFixed : spriteFrame) /
                            (codexSpriteMeta.cols - 1)) *
                          100
                        : 0
                    }% ${codexSpriteMeta.rows > 1 ? (codexSpriteMeta.row / (codexSpriteMeta.rows - 1)) * 100 : 0}%`,
                    transform: codexSpriteMeta.flip ? 'scaleX(-1)' : undefined,
                  }}
                />
                <span className="ohlao-pet-codex-shadow" aria-hidden="true" />
              </div>
            ) : (
              <div
                className={`ohlao-pet-avatar-orb${bouncing ? ' is-bouncing' : ''}`}
                style={
                  bouncing
                    ? undefined
                    : {
                        transform: `translate3d(${(leanVec.x * 0.7).toFixed(1)}px, ${(leanVec.y * 0.7).toFixed(1)}px, 0) rotate(${leanVec.tilt.toFixed(1)}deg)`,
                      }
                }
              >
                {imgSrc && (
                  <img
                    className="ohlao-pet-avatar-img"
                    src={imgSrc}
                    alt={activePersona.name}
                    width={90}
                    height={90}
                    draggable={false}
                  />
                )}
                {videoSrc && (
                  <video
                    key={videoSrc}
                    className={`ohlao-pet-avatar-video${videoReady ? ' is-ready' : ''}`}
                    src={videoSrc}
                    width={90}
                    height={90}
                    autoPlay
                    loop
                    muted
                    playsInline
                    onCanPlay={() => setVideoReady(true)}
                    onError={() => setVideoReady(false)}
                  />
                )}
              </div>
            )}

            {diy.mascotHoverBar !== false && (
              <div className="ohlao-pet-hover-pill" onPointerDown={(e) => e.stopPropagation()}>
                {diy.mascotQuickSwitch !== false && (
                  <>
                    <button
                      type="button"
                      className="ohlao-pet-pill-btn"
                      onClick={() => setPickerOpen((v) => !v)}
                    >
                      AI 天团
                    </button>
                    <span className="ohlao-pet-pill-sep" />
                  </>
                )}
                <button
                  type="button"
                  className="ohlao-pet-pill-icon"
                  title={bubbleAwake ? '收起对话气泡' : '展开对话气泡'}
                  aria-label="切换对话气泡"
                  onClick={() => void handleToggleBubble()}
                >
                  <MessageCircle size={12} strokeWidth={2} />
                </button>
                {!overlayMode && state?.os === 'windows' && (
                  <>
                    <span className="ohlao-pet-pill-sep" />
                    <button
                      type="button"
                      className="ohlao-pet-pill-icon"
                      title="脱离窗口，移到全电脑屏幕悬浮"
                      aria-label="全电脑屏幕悬浮"
                      onClick={() => void handleDetachToDesktop()}
                    >
                      <Monitor size={12} strokeWidth={2} />
                    </button>
                  </>
                )}
                <span className="ohlao-pet-pill-sep" />
                <button
                  type="button"
                  className="ohlao-pet-pill-icon"
                  title="收起桌宠"
                  aria-label="收起桌宠"
                  onClick={() => toggleCollapsed(true)}
                >
                  —
                </button>
              </div>
            )}
          </div>

          {/* Inline Character Picker: AI 天团 (3D) + Codex 精灵 */}
          {pickerOpen && (
            <div className="ohlao-pet-picker" onPointerDown={(e) => e.stopPropagation()}>
              <div className="ohlao-pet-picker-head">
                <div className="ohlao-pet-picker-tabs" role="tablist" aria-label="桌宠类型">
                  <button
                    type="button"
                    role="tab"
                    aria-selected={pickerTab === 'squad'}
                    className={`ohlao-pet-ptab${pickerTab === 'squad' ? ' active' : ''}`}
                    onClick={() => setPickerTab('squad')}
                  >
                    AI 天团
                  </button>
                  <button
                    type="button"
                    role="tab"
                    aria-selected={pickerTab === 'codex'}
                    className={`ohlao-pet-ptab${pickerTab === 'codex' ? ' active' : ''}`}
                    onClick={() => setPickerTab('codex')}
                  >
                    Codex 精灵 ({codexPets.length})
                  </button>
                </div>
                <button
                  type="button"
                  className="ohlao-pet-pill-icon"
                  aria-label="关闭角色选择"
                  onClick={() => setPickerOpen(false)}
                >
                  <X size={13} />
                </button>
              </div>

              {pickerTab === 'squad' ? (
                <div className="ohlao-pet-picker-grid">
                  {allPersonas.map((p) => {
                    const pImg = portraitPack[p.id]?.avatar;
                    const active = !isCodexSpriteMode && p.id === activePersona.id;
                    return (
                      <button
                        key={p.id}
                        type="button"
                        className={`ohlao-pet-member-card${active ? ' is-active' : ''}`}
                        onClick={() => void handleSelectPersona(p.id)}
                      >
                        {pImg ? (
                          <img className="ohlao-pet-member-avatar" src={pImg} alt={p.name} draggable={false} />
                        ) : (
                          <span
                            className="ohlao-pet-member-avatar"
                            style={{
                              background: p.accent,
                              color: 'var(--ui-on-accent)',
                              display: 'inline-flex',
                              alignItems: 'center',
                              justifyContent: 'center',
                              fontWeight: 600,
                              fontSize: 13,
                            }}
                          >
                            {p.name.slice(0, 1)}
                          </span>
                        )}
                        <span className="ohlao-pet-member-name">{p.name}</span>
                      </button>
                    );
                  })}
                </div>
              ) : codexPets.length === 0 ? (
                <div className="ohlao-pet-codex-empty">
                  <span>未安装 Codex 精灵</span>
                  <button
                    type="button"
                    className="ohlao-pet-pill-btn"
                    onClick={() => {
                      setPickerOpen(false);
                      if (overlayMode) {
                        window.ohlaoPetFocusMain?.();
                      } else {
                        openDiyItem('pet');
                      }
                    }}
                  >
                    <Sparkles size={12} />
                    <span>去导入 / 孵化</span>
                  </button>
                </div>
              ) : (
                <div className="ohlao-pet-picker-grid">
                  {codexPets.map((cp) => {
                    const active = isCodexSpriteMode && activeCodexPet?.id === cp.id;
                    const cols = Math.max(1, cp.cols || 8);
                    const rows = Math.max(1, cp.rows || 9);
                    return (
                      <button
                        key={cp.id}
                        type="button"
                        className={`ohlao-pet-member-card${active ? ' is-active' : ''}`}
                        onClick={() => void handleSelectCodexPet(cp)}
                      >
                        <span
                          className="ohlao-pet-member-avatar ohlao-pet-codex-thumb"
                          style={{
                            backgroundImage: `url("${authedUrl(cp.spriteUrl)}")`,
                            backgroundSize: `${cols * 100}% ${rows * 100}%`,
                            backgroundPosition: '0% 0%',
                          }}
                        />
                        <span className="ohlao-pet-member-name">{cp.displayName}</span>
                      </button>
                    );
                  })}
                </div>
              )}

              <div className="ohlao-pet-picker-foot">
                <button
                  type="button"
                  className="ohlao-pet-pill-btn"
                  onClick={() => {
                    setPickerOpen(false);
                    if (overlayMode) {
                      window.ohlaoPetFocusMain?.();
                    } else {
                      openClientZone('antigravity');
                    }
                  }}
                >
                  <BarChart3 size={12} />
                  <span>{overlayMode ? '打开主窗口' : '额度看板'}</span>
                </button>
                <button
                  type="button"
                  className="ohlao-pet-pill-btn"
                  onClick={() => {
                    setPickerOpen(false);
                    if (overlayMode) {
                      window.ohlaoPetFocusMain?.();
                    } else {
                      openDiyItem('pet');
                    }
                  }}
                >
                  <SlidersHorizontal size={12} />
                  <span>桌宠设置</span>
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
