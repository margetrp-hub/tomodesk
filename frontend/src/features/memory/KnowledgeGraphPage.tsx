import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Compass,
  FolderOpen,
  FolderPlus,
  GitBranch,
  Link2,
  Maximize2,
  Network,
  Play,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  X,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { UiBadge, UiButton, UiEmptyState } from '@ai-design-system/react/core';
import { apiGet, apiPost } from '@/lib/api';
import { useApp } from '@/store/AppContext';
import type {
  KnowledgeGraphEdge,
  KnowledgeGraphNode,
  KnowledgeGraphNodeDetailResponse,
  KnowledgeGraphResponse,
  KnowledgeVaultInfo,
} from '@/shared/types';
import './KnowledgeGraphPage.css';

type GroupFilter = 'all' | 'shared' | 'native' | 'rules' | 'vault';

interface SimNode extends KnowledgeGraphNode {
  x: number;
  y: number;
  vx: number;
  vy: number;
  fx: number | null;
  fy: number | null;
  radius: number;
}

interface SimEdge {
  id: string;
  source: SimNode;
  target: SimNode;
  label?: string;
  kind: string;
}

interface ForceSettings {
  showTags: boolean;
  showOrphans: boolean;
  showHubs: boolean;
  showArrows: boolean;
  nodeScale: number; // 0.6 - 1.8
  linkWidth: number; // 0.6 - 2.4
  textFadeZoom: number; // 0.35 - 1.8
  centerForce: number; // 0.01 - 0.12
  repelForce: number; // 120 - 900
  linkForce: number; // 0.02 - 0.25
  linkDistance: number; // 40 - 190
}

const DEFAULT_SETTINGS: ForceSettings = {
  showTags: true,
  showOrphans: true,
  showHubs: true,
  showArrows: false,
  nodeScale: 1,
  linkWidth: 1,
  textFadeZoom: 1.05,
  centerForce: 0.014,
  repelForce: 640,
  linkForce: 0.065,
  linkDistance: 125,
};

const GROUP_META: Record<string, { label: string; cssVar: string }> = {
  shared: { label: '共享图谱', cssVar: '--ui-accent' },
  native: { label: '原生记忆', cssVar: '--ui-success' },
  rules: { label: '全局规则', cssVar: '--ui-warning' },
  vault: { label: '本地知识库', cssVar: '--ui-info' },
  tag: { label: '标签 #tag', cssVar: '--ui-muted' },
  hub: { label: '集群枢纽', cssVar: '--ui-text' },
};

function fmtBytes(bytes?: number): string {
  const b = Math.max(0, Number(bytes) || 0);
  if (b < 1024) return `${b} B`;
  if (b < 1024 * 1024) return `${(b / 1024).toFixed(1)} KB`;
  return `${(b / (1024 * 1024)).toFixed(2)} MB`;
}

function readThemePalette(el: HTMLElement | null) {
  const cs = el ? getComputedStyle(el) : getComputedStyle(document.documentElement);
  const pick = (v: string, fb: string) => cs.getPropertyValue(v).trim() || fb;
  return {
    bg: pick('--ui-bg', '#0f1117'),
    surface: pick('--ui-surface', '#181b22'),
    text: pick('--ui-text', '#e4e4e7'),
    muted: pick('--ui-muted', '#71717a'),
    border: pick('--ui-border', '#27272a'),
    accent: pick('--ui-accent', '#3b82f6'),
    success: pick('--ui-success', '#22c55e'),
    warning: pick('--ui-warning', '#f59e0b'),
    info: pick('--ui-info', '#06b6d4'),
    danger: pick('--ui-danger', '#ef4444'),
  };
}

function colorForGroup(group: string, pal: ReturnType<typeof readThemePalette>): string {
  switch (group) {
    case 'shared':
      return pal.accent;
    case 'native':
      return pal.success;
    case 'rules':
      return pal.warning;
    case 'vault':
      return pal.info;
    case 'tag':
      return pal.muted;
    case 'hub':
      return pal.text;
    default:
      return pal.accent;
  }
}

export function KnowledgeGraphPage() {
  const { pushToast, resolvedMode, appearance } = useApp();

  const stageRef = useRef<HTMLDivElement | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  const [loading, setLoading] = useState(true);
  const [graphResp, setGraphResp] = useState<KnowledgeGraphResponse | null>(null);

  // Filters & Modes
  const [groupFilter, setGroupFilter] = useState<GroupFilter>('all');
  const [searchQuery, setSearchQuery] = useState('');
  const [activeTag, setActiveTag] = useState('');
  const [localDepth, setLocalDepth] = useState<0 | 1 | 2>(0); // 0 = Global Graph, 1/2 = Obsidian Local Graph hops

  // Floating Popovers
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [vaultsOpen, setVaultsOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [settings, setSettings] = useState<ForceSettings>(DEFAULT_SETTINGS);

  // Vault management state
  const [vaultInput, setVaultInput] = useState('');
  const [vaultBusy, setVaultBusy] = useState(false);

  // Create Node / Relation state
  const [newNodeMode, setNewNodeMode] = useState<'entity' | 'relation'>('entity');
  const [entName, setEntName] = useState('');
  const [entType, setEntType] = useState('concept');
  const [entObs, setEntObs] = useState('');
  const [relFrom, setRelFrom] = useState('');
  const [relTo, setRelTo] = useState('');
  const [relType, setRelType] = useState('relates_to');
  const [createBusy, setCreateBusy] = useState(false);

  // Selected Node & Inspector Drawer
  const [selectedId, setSelectedId] = useState<string>('');
  const [detailLoading, setDetailLoading] = useState(false);
  const [nodeDetail, setNodeDetail] = useState<KnowledgeGraphNodeDetailResponse | null>(null);
  const [hoveredIdState, setHoveredIdState] = useState<string>('');

  // Mutable simulation / camera refs for 60fps loop without React re-renders
  const simNodesRef = useRef<SimNode[]>([]);
  const simEdgesRef = useRef<SimEdge[]>([]);
  const neighborMapRef = useRef<Map<string, Set<string>>>(new Map());
  const posCacheRef = useRef<Map<string, { x: number; y: number }>>(new Map());
  const alphaRef = useRef<number>(1);
  const camRef = useRef<{ x: number; y: number; k: number }>({ x: 0, y: 0, k: 1 });
  const hoverIdRef = useRef<string>('');
  const selectedIdRef = useRef<string>('');
  const searchMatchRef = useRef<Set<string>>(new Set());
  const settingsRef = useRef<ForceSettings>(settings);
  const paletteRef = useRef(readThemePalette(null));
  const dragRef = useRef<{
    mode: 'none' | 'pan' | 'node';
    node: SimNode | null;
    startX: number;
    startY: number;
    camStartX: number;
    camStartY: number;
    moved: boolean;
  }>({ mode: 'none', node: null, startX: 0, startY: 0, camStartX: 0, camStartY: 0, moved: false });

  useEffect(() => {
    settingsRef.current = settings;
    alphaRef.current = Math.max(alphaRef.current, 0.55);
  }, [settings]);

  useEffect(() => {
    selectedIdRef.current = selectedId;
  }, [selectedId]);

  useEffect(() => {
    // Refresh live canvas theme colors whenever light/dark or design changes
    const t = setTimeout(() => {
      paletteRef.current = readThemePalette(stageRef.current);
    }, 30);
    return () => clearTimeout(t);
  }, [resolvedMode, appearance.design, appearance.palette]);

  const loadGraph = useCallback(async (quiet = false) => {
    if (!quiet) setLoading(true);
    try {
      const res = await apiGet<KnowledgeGraphResponse>('/api/knowledge/graph');
      if (res && res.ok !== false) {
        setGraphResp(res);
      }
    } catch (e) {
      pushToast({ text: `知识图谱加载失败：${e instanceof Error ? e.message : String(e)}`, tone: 'err' });
    } finally {
      if (!quiet) setLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void loadGraph(false);
  }, [loadGraph]);

  // Fetch right-drawer node detail whenever selectedId changes
  useEffect(() => {
    if (!selectedId) {
      setNodeDetail(null);
      return;
    }
    let cancelled = false;
    setDetailLoading(true);
    void apiGet<KnowledgeGraphNodeDetailResponse>(
      `/api/knowledge/node?id=${encodeURIComponent(selectedId)}`,
    )
      .then((res) => {
        if (!cancelled && res && res.ok !== false) {
          setNodeDetail(res);
        }
      })
      .catch(() => {
        if (!cancelled) setNodeDetail(null);
      })
      .finally(() => {
        if (!cancelled) setDetailLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedId]);

  // Compute visible subgraph according to Obsidian-style filters & Local Graph depth
  const filteredGraph = useMemo(() => {
    const rawNodes: KnowledgeGraphNode[] = graphResp?.nodes ?? [];
    const rawEdges: KnowledgeGraphEdge[] = graphResp?.edges ?? [];

    // 1. Base group / toggle filter
    const keptMap = new Map<string, KnowledgeGraphNode>();
    for (const n of rawNodes) {
      if (!settings.showTags && n.group === 'tag') continue;
      if (!settings.showHubs && n.group === 'hub') continue;
      if (groupFilter !== 'all') {
        if (n.group !== groupFilter && n.group !== 'tag' && n.group !== 'hub') continue;
        if (n.group === 'hub') {
          if (groupFilter === 'shared' && n.subgroup !== 'shared') continue;
          if (groupFilter === 'vault' && n.subgroup !== 'vault' && n.subgroup !== 'folder') continue;
          if ((groupFilter === 'native' || groupFilter === 'rules') && (n.subgroup === 'shared' || n.subgroup === 'vault' || n.subgroup === 'folder')) continue;
        }
      }
      keptMap.set(n.id, n);
    }

    // Tag filter: keep tag node & nodes referencing that tag
    if (activeTag) {
      const wantLow = activeTag.toLowerCase();
      const tagKeep = new Set<string>();
      for (const n of keptMap.values()) {
        if (n.group === 'tag' && n.label.toLowerCase() === `#${wantLow}`) {
          tagKeep.add(n.id);
        } else if ((n.tags ?? []).some((t) => t.toLowerCase() === wantLow)) {
          tagKeep.add(n.id);
        }
      }
      for (const e of rawEdges) {
        if (tagKeep.has(e.source) && keptMap.has(e.target)) tagKeep.add(e.target);
        if (tagKeep.has(e.target) && keptMap.has(e.source)) tagKeep.add(e.source);
      }
      for (const id of Array.from(keptMap.keys())) {
        if (!tagKeep.has(id)) keptMap.delete(id);
      }
    }

    // Build filtered edges
    let edges = rawEdges.filter((e) => keptMap.has(e.source) && keptMap.has(e.target));

    // Drop empty hubs/tags that have 0 remaining edges under groupFilter
    if (groupFilter !== 'all') {
      const deg = new Map<string, number>();
      for (const e of edges) {
        deg.set(e.source, (deg.get(e.source) ?? 0) + 1);
        deg.set(e.target, (deg.get(e.target) ?? 0) + 1);
      }
      for (const [id, n] of Array.from(keptMap.entries())) {
        if ((n.group === 'tag' || n.group === 'hub') && (deg.get(id) ?? 0) === 0) {
          keptMap.delete(id);
        }
      }
      edges = edges.filter((e) => keptMap.has(e.source) && keptMap.has(e.target));
    }

    // Drop orphans if toggled off
    if (!settings.showOrphans) {
      const connected = new Set<string>();
      for (const e of edges) {
        connected.add(e.source);
        connected.add(e.target);
      }
      for (const id of Array.from(keptMap.keys())) {
        if (!connected.has(id)) keptMap.delete(id);
      }
    }

    // Local Graph (1-hop or 2-hop neighborhood around selectedId)
    if (localDepth > 0 && selectedId && keptMap.has(selectedId)) {
      const adj = new Map<string, Set<string>>();
      for (const e of edges) {
        if (!adj.has(e.source)) adj.set(e.source, new Set());
        if (!adj.has(e.target)) adj.set(e.target, new Set());
        adj.get(e.source)!.add(e.target);
        adj.get(e.target)!.add(e.source);
      }
      const reached = new Set<string>([selectedId]);
      let frontier = new Set<string>([selectedId]);
      for (let hop = 0; hop < localDepth; hop++) {
        const next = new Set<string>();
        for (const id of frontier) {
          for (const nb of adj.get(id) ?? []) {
            if (!reached.has(nb)) {
              reached.add(nb);
              next.add(nb);
            }
          }
        }
        frontier = next;
      }
      for (const id of Array.from(keptMap.keys())) {
        if (!reached.has(id)) keptMap.delete(id);
      }
      edges = edges.filter((e) => keptMap.has(e.source) && keptMap.has(e.target));
    }

    return {
      nodes: Array.from(keptMap.values()),
      edges,
    };
  }, [graphResp, groupFilter, activeTag, settings.showTags, settings.showOrphans, settings.showHubs, localDepth, selectedId]);

  // Update search highlight set
  useEffect(() => {
    const q = searchQuery.trim().toLowerCase();
    const set = new Set<string>();
    if (q) {
      for (const n of filteredGraph.nodes) {
        const hay = `${n.label} ${n.relPath ?? ''} ${n.summary ?? ''} ${(n.tags ?? []).join(' ')} ${n.vaultName ?? ''}`.toLowerCase();
        if (hay.includes(q)) set.add(n.id);
      }
    }
    searchMatchRef.current = set;
  }, [searchQuery, filteredGraph.nodes]);

  const fitView = useCallback(() => {
    const canvas = canvasRef.current;
    const nodes = simNodesRef.current;
    if (!canvas || nodes.length === 0) {
      camRef.current = { x: 0, y: 0, k: 1 };
      return;
    }
    let minX = Infinity;
    let maxX = -Infinity;
    let minY = Infinity;
    let maxY = -Infinity;
    for (const n of nodes) {
      if (n.x < minX) minX = n.x;
      if (n.x > maxX) maxX = n.x;
      if (n.y < minY) minY = n.y;
      if (n.y > maxY) maxY = n.y;
    }
    const w = canvas.clientWidth || 800;
    const h = canvas.clientHeight || 560;
    const bw = Math.max(220, maxX - minX + 180);
    const bh = Math.max(220, maxY - minY + 160);
    const k = Math.max(0.28, Math.min(1.25, Math.min(w / bw, h / bh) * 0.86));
    const cx = (minX + maxX) / 2;
    const cy = (minY + maxY) / 2;
    camRef.current = { x: -cx * k, y: -cy * k, k };
  }, []);

  // Rebuild physics simulation buffers with cluster-aware sector layout + synchronous pre-warm settle
  useEffect(() => {
    const prevCache = posCacheRef.current;
    for (const sn of simNodesRef.current) {
      prevCache.set(sn.id, { x: sn.x, y: sn.y });
    }

    const rawNodes = filteredGraph.nodes;
    const rawEdges = filteredGraph.edges;
    const total = Math.max(1, rawNodes.length);

    // Assign each cluster (subgroup / hub) its own well-separated radial anchor so clusters never collapse onto (0,0)
    const hubs = rawNodes.filter((n) => n.group === 'hub');
    const hubAnchor = new Map<string, { x: number; y: number }>();
    const hubRingR = Math.max(210, Math.min(440, 145 + hubs.length * 34));
    hubs.forEach((h, i) => {
      const ang = (i / Math.max(1, hubs.length)) * Math.PI * 2 - Math.PI / 2;
      hubAnchor.set(h.id, { x: Math.cos(ang) * hubRingR, y: Math.sin(ang) * hubRingR });
    });

    const parentHubOf = new Map<string, string>();
    for (const e of rawEdges) {
      if (hubAnchor.has(e.source) && !hubAnchor.has(e.target) && !parentHubOf.has(e.target)) {
        parentHubOf.set(e.target, e.source);
      } else if (hubAnchor.has(e.target) && !hubAnchor.has(e.source) && !parentHubOf.has(e.source)) {
        parentHubOf.set(e.source, e.target);
      }
    }

    const clusterSlot = new Map<string, number>();
    const simNodes: SimNode[] = rawNodes.map((n, idx) => {
      const cached = prevCache.get(n.id);
      const deg = Math.max(0, n.degree || 0);
      const radius =
        n.group === 'hub'
          ? Math.min(10.5, 6.8 + Math.sqrt(deg) * 0.72)
          : n.group === 'tag'
            ? Math.min(6.2, 3.2 + Math.sqrt(deg) * 0.65)
            : Math.min(8.5, 4.0 + Math.sqrt(deg) * 0.85);

      let ix: number;
      let iy: number;
      if (cached) {
        ix = cached.x;
        iy = cached.y;
      } else if (hubAnchor.has(n.id)) {
        const a = hubAnchor.get(n.id)!;
        ix = a.x;
        iy = a.y;
      } else if (parentHubOf.has(n.id)) {
        const hid = parentHubOf.get(n.id)!;
        const a = hubAnchor.get(hid)!;
        const slot = clusterSlot.get(hid) ?? 0;
        clusterSlot.set(hid, slot + 1);
        const ang = slot * 2.39996; // golden angle phyllotaxis around hub
        const dist = 72 + Math.sqrt(slot + 1) * 34;
        ix = a.x + Math.cos(ang) * dist;
        iy = a.y + Math.sin(ang) * dist;
      } else {
        const ang = idx * 2.39996;
        const dist = 90 + Math.sqrt((idx + 1) / total) * Math.max(220, Math.sqrt(total) * 46);
        ix = Math.cos(ang) * dist;
        iy = Math.sin(ang) * dist;
      }

      return {
        ...n,
        x: ix,
        y: iy,
        vx: 0,
        vy: 0,
        fx: null,
        fy: null,
        radius,
      };
    });

    const nodeById = new Map<string, SimNode>();
    const nbMap = new Map<string, Set<string>>();
    for (const sn of simNodes) {
      nodeById.set(sn.id, sn);
      nbMap.set(sn.id, new Set());
    }

    const simEdges: SimEdge[] = [];
    for (const e of rawEdges) {
      const s = nodeById.get(e.source);
      const t = nodeById.get(e.target);
      if (!s || !t) continue;
      simEdges.push({ id: e.id, source: s, target: t, label: e.label, kind: e.kind });
      nbMap.get(s.id)!.add(t.id);
      nbMap.get(t.id)!.add(s.id);
    }

    simNodesRef.current = simNodes;
    simEdgesRef.current = simEdges;
    neighborMapRef.current = nbMap;

    // Synchronous warm-up settle (140 ticks) so the graph opens already cleanly spread out like Obsidian
    const cfg = settingsRef.current;
    const nLen = simNodes.length;
    if (nLen > 1 && prevCache.size === 0) {
      let warmAlpha = 1;
      const repelBase = cfg.repelForce * 7.2;
      const maxDist2 = 640 * 640;
      for (let step = 0; step < 140; step++) {
        for (let i = 0; i < nLen; i++) {
          const a = simNodes[i];
          for (let j = i + 1; j < nLen; j++) {
            const b = simNodes[j];
            let dx = b.x - a.x;
            let dy = b.y - a.y;
            let d2 = dx * dx + dy * dy;
            if (d2 > maxDist2) continue;
            if (d2 < 4) {
              dx = ((i + j) % 2 === 0 ? 1 : -1) * 1.5;
              dy = ((i * 3 + j) % 2 === 0 ? 1 : -1) * 1.5;
              d2 = dx * dx + dy * dy;
            }
            const d = Math.sqrt(d2);
            const bothHubs = a.group === 'hub' && b.group === 'hub';
            const repMult = bothHubs ? 3.2 : 1;
            const minSep = a.radius + b.radius + (bothHubs ? 95 : 34);
            let f = ((repelBase * repMult) / Math.max(d2, 220)) * warmAlpha;
            if (d < minSep) {
              f += ((minSep - d) * 0.45) * warmAlpha;
            }
            const fx = (dx / d) * f;
            const fy = (dy / d) * f;
            a.vx -= fx;
            a.vy -= fy;
            b.vx += fx;
            b.vy += fy;
          }
        }
        for (let i = 0; i < simEdges.length; i++) {
          const e = simEdges[i];
          const dx = e.target.x - e.source.x;
          const dy = e.target.y - e.source.y;
          const d = Math.sqrt(dx * dx + dy * dy) || 1;
          const targetD = e.kind === 'cluster' ? cfg.linkDistance * 0.92 : e.kind === 'tag' ? cfg.linkDistance * 1.25 : cfg.linkDistance;
          const stretch = (d - targetD) * cfg.linkForce * warmAlpha;
          const fx = (dx / d) * stretch;
          const fy = (dy / d) * stretch;
          e.source.vx += fx;
          e.source.vy += fy;
          e.target.vx -= fx;
          e.target.vy -= fy;
        }
        for (let i = 0; i < nLen; i++) {
          const n = simNodes[i];
          n.vx -= n.x * cfg.centerForce * warmAlpha;
          n.vy -= n.y * cfg.centerForce * warmAlpha;
          n.vx *= 0.8;
          n.vy *= 0.8;
          const sp = Math.hypot(n.vx, n.vy);
          if (sp > 32) {
            n.vx = (n.vx / sp) * 32;
            n.vy = (n.vy / sp) * 32;
          }
          n.x += n.vx;
          n.y += n.vy;
        }
        warmAlpha *= 0.982;
      }
      alphaRef.current = 0.22;
      fitView();
    } else {
      alphaRef.current = 0.72;
    }
  }, [filteredGraph, fitView]);

  const focusNodeById = useCallback((id: string) => {
    setSelectedId(id);
    const hit = simNodesRef.current.find((n) => n.id === id);
    if (!hit) return;
    const nextK = Math.max(camRef.current.k, 1.15);
    camRef.current = { x: -hit.x * nextK, y: -hit.y * nextK, k: nextK };
  }, []);

  const reheatSimulation = useCallback(() => {
    alphaRef.current = 1;
  }, []);

  // Main 60fps Canvas Physics + Render Loop
  useEffect(() => {
    const canvas = canvasRef.current;
    const stage = stageRef.current;
    if (!canvas || !stage) return;

    paletteRef.current = readThemePalette(stage);
    const ctx = canvas.getContext('2d');
    if (!ctx) return;

    let width = stage.clientWidth || 800;
    let height = stage.clientHeight || 560;
    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      width = Math.max(200, stage.clientWidth);
      height = Math.max(200, stage.clientHeight);
      canvas.width = Math.floor(width * dpr);
      canvas.height = Math.floor(height * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    };
    resize();

    let ro: ResizeObserver | null = null;
    if (typeof ResizeObserver !== 'undefined') {
      ro = new ResizeObserver(() => resize());
      ro.observe(stage);
    }

    let rafId = 0;

    const stepPhysics = () => {
      const nodes = simNodesRef.current;
      const edges = simEdgesRef.current;
      const nLen = nodes.length;
      if (nLen === 0) return;

      const alpha = alphaRef.current;
      if (alpha < 0.004 && dragRef.current.mode !== 'node') return;

      const cfg = settingsRef.current;
      const effAlpha = dragRef.current.mode === 'node' ? Math.max(alpha, 0.25) : alpha;
      const repel = cfg.repelForce * 7.2;
      const centerF = cfg.centerForce;
      const linkK = cfg.linkForce;
      const linkDist = cfg.linkDistance;

      // 1. Pairwise Repulsion + Minimum-Distance Collision Padding (prevents clumping)
      const maxDist2 = 640 * 640;
      for (let i = 0; i < nLen; i++) {
        const a = nodes[i];
        for (let j = i + 1; j < nLen; j++) {
          const b = nodes[j];
          let dx = b.x - a.x;
          let dy = b.y - a.y;
          let d2 = dx * dx + dy * dy;
          if (d2 > maxDist2) continue;
          if (d2 < 4) {
            dx = (Math.random() - 0.5) * 2;
            dy = (Math.random() - 0.5) * 2;
            d2 = dx * dx + dy * dy + 1;
          }
          const d = Math.sqrt(d2);
          const bothHubs = a.group === 'hub' && b.group === 'hub';
          const repMult = bothHubs ? 3.2 : 1;
          const minSep = a.radius + b.radius + (bothHubs ? 95 : 34);
          let f = ((repel * repMult) / Math.max(d2, 220)) * effAlpha;
          if (d < minSep) {
            f += (minSep - d) * 0.45 * effAlpha;
          }
          const fx = (dx / d) * f;
          const fy = (dy / d) * f;
          a.vx -= fx;
          a.vy -= fy;
          b.vx += fx;
          b.vy += fy;
        }
      }

      // 2. Spring Link Attraction
      for (let i = 0; i < edges.length; i++) {
        const e = edges[i];
        const dx = e.target.x - e.source.x;
        const dy = e.target.y - e.source.y;
        const d = Math.sqrt(dx * dx + dy * dy) || 1;
        const targetD = e.kind === 'cluster' ? linkDist * 0.92 : e.kind === 'tag' ? linkDist * 1.25 : linkDist;
        const stretch = (d - targetD) * linkK * effAlpha;
        const fx = (dx / d) * stretch;
        const fy = (dy / d) * stretch;
        e.source.vx += fx;
        e.source.vy += fy;
        e.target.vx -= fx;
        e.target.vy -= fy;
      }

      // 3. Center Gravity + Velocity Integration + Damping
      for (let i = 0; i < nLen; i++) {
        const n = nodes[i];
        if (n.fx !== null && n.fy !== null) {
          n.x = n.fx;
          n.y = n.fy;
          n.vx = 0;
          n.vy = 0;
          continue;
        }
        n.vx -= n.x * centerF * effAlpha;
        n.vy -= n.y * centerF * effAlpha;
        n.vx *= 0.82;
        n.vy *= 0.82;
        const speed = Math.hypot(n.vx, n.vy);
        if (speed > 26) {
          n.vx = (n.vx / speed) * 26;
          n.vy = (n.vy / speed) * 26;
        }
        n.x += n.vx;
        n.y += n.vy;
      }

      if (dragRef.current.mode !== 'node') {
        alphaRef.current *= 0.985;
      }
    };

    const draw = () => {
      const nodes = simNodesRef.current;
      const edges = simEdgesRef.current;
      const pal = paletteRef.current;
      const cfg = settingsRef.current;
      const cam = camRef.current;
      const hoverId = hoverIdRef.current;
      const selId = selectedIdRef.current;
      const focusId = hoverId || selId;
      const nbSet = focusId ? neighborMapRef.current.get(focusId) : undefined;
      const searchMatches = searchMatchRef.current;
      const hasSearch = searchMatches.size > 0;

      ctx.clearRect(0, 0, width, height);

      // Subtle Obsidian-style dot grid scaled with camera
      const gridStep = 28 * cam.k;
      if (gridStep >= 10) {
        const offX = ((width / 2 + cam.x) % gridStep + gridStep) % gridStep;
        const offY = ((height / 2 + cam.y) % gridStep + gridStep) % gridStep;
        ctx.fillStyle = pal.border;
        ctx.globalAlpha = 0.42;
        for (let gx = offX; gx < width; gx += gridStep) {
          for (let gy = offY; gy < height; gy += gridStep) {
            ctx.fillRect(gx, gy, 1.2, 1.2);
          }
        }
        ctx.globalAlpha = 1;
      }

      ctx.save();
      ctx.translate(width / 2 + cam.x, height / 2 + cam.y);
      ctx.scale(cam.k, cam.k);

      // 1. Draw Edges
      for (let i = 0; i < edges.length; i++) {
        const e = edges[i];
        const isFocusEdge = Boolean(focusId && (e.source.id === focusId || e.target.id === focusId));
        const isSearchEdge = hasSearch && searchMatches.has(e.source.id) && searchMatches.has(e.target.id);

        ctx.beginPath();
        ctx.moveTo(e.source.x, e.source.y);
        ctx.lineTo(e.target.x, e.target.y);

        if (isFocusEdge) {
          ctx.strokeStyle = pal.accent;
          ctx.lineWidth = (1.65 * cfg.linkWidth) / Math.max(0.65, Math.sqrt(cam.k));
          ctx.globalAlpha = 0.92;
        } else if (isSearchEdge) {
          ctx.strokeStyle = pal.accent;
          ctx.lineWidth = (1.3 * cfg.linkWidth) / Math.max(0.65, Math.sqrt(cam.k));
          ctx.globalAlpha = 0.72;
        } else {
          ctx.strokeStyle = pal.muted;
          ctx.lineWidth = (0.85 * cfg.linkWidth) / Math.max(0.65, Math.sqrt(cam.k));
          ctx.globalAlpha = focusId ? 0.08 : hasSearch ? 0.08 : e.kind === 'cluster' ? 0.22 : 0.34;
        }
        ctx.stroke();

        // Optional Directional Arrowhead
        if ((cfg.showArrows || isFocusEdge) && e.kind !== 'cluster' && e.kind !== 'tag') {
          const dx = e.target.x - e.source.x;
          const dy = e.target.y - e.source.y;
          const dist = Math.hypot(dx, dy) || 1;
          const tr = e.target.radius * cfg.nodeScale + 3;
          if (dist > tr + 8) {
            const ux = dx / dist;
            const uy = dy / dist;
            const ax = e.target.x - ux * tr;
            const ay = e.target.y - uy * tr;
            const sz = 5.2 / Math.max(0.75, Math.sqrt(cam.k));
            ctx.beginPath();
            ctx.moveTo(ax, ay);
            ctx.lineTo(ax - ux * sz - uy * (sz * 0.55), ay - uy * sz + ux * (sz * 0.55));
            ctx.lineTo(ax - ux * sz + uy * (sz * 0.55), ay - uy * sz - ux * (sz * 0.55));
            ctx.closePath();
            ctx.fillStyle = isFocusEdge ? pal.accent : pal.muted;
            ctx.fill();
          }
        }

        // Edge relationship label when hovered/focused
        if (isFocusEdge && e.label && e.kind === 'relation') {
          const mx = (e.source.x + e.target.x) / 2;
          const my = (e.source.y + e.target.y) / 2;
          ctx.font = `500 ${11 / Math.max(0.8, Math.sqrt(cam.k))}px system-ui, -apple-system, sans-serif`;
          ctx.fillStyle = pal.accent;
          ctx.textAlign = 'center';
          ctx.globalAlpha = 0.92;
          ctx.fillText(e.label, mx, my - 4);
        }
      }

      // 2. Draw Nodes
      for (let i = 0; i < nodes.length; i++) {
        const n = nodes[i];
        const isHot = n.id === hoverId || n.id === selId;
        const isNb = Boolean(focusId && nbSet?.has(n.id));
        const isMatch = hasSearch && searchMatches.has(n.id);
        const r = n.radius * cfg.nodeScale;
        const fill = colorForGroup(n.group, pal);

        let alpha = 0.92;
        if (focusId && !isHot && !isNb) alpha = 0.14;
        else if (hasSearch && !isMatch && !isHot) alpha = 0.16;

        // Glow Halo for hovered/selected/matched nodes
        if (isHot || isMatch) {
          ctx.beginPath();
          ctx.arc(n.x, n.y, r + 5 / Math.max(0.7, cam.k), 0, Math.PI * 2);
          ctx.fillStyle = fill;
          ctx.globalAlpha = isHot ? 0.26 : 0.18;
          ctx.fill();
        }

        ctx.beginPath();
        ctx.arc(n.x, n.y, r, 0, Math.PI * 2);
        ctx.fillStyle = fill;
        ctx.globalAlpha = alpha;
        ctx.fill();

        if (isHot || n.group === 'hub') {
          ctx.lineWidth = (isHot ? 2 : 1.2) / Math.max(0.7, Math.sqrt(cam.k));
          ctx.strokeStyle = isHot ? pal.text : pal.surface;
          ctx.globalAlpha = isHot ? 0.95 : 0.7;
          ctx.stroke();
        }
      }

      ctx.restore();

      // 3. Draw Labels in Screen Space with Priority-Sorted Collision Culling (ZERO overlapping text!)
      type LabelCand = {
        node: SimNode;
        sx: number;
        sy: number;
        rScreen: number;
        priority: number;
        alpha: number;
        isHot: boolean;
        isMatch: boolean;
        text: string;
      };
      const cands: LabelCand[] = [];
      const cx0 = width / 2 + cam.x;
      const cy0 = height / 2 + cam.y;

      for (let i = 0; i < nodes.length; i++) {
        const n = nodes[i];
        const isHot = n.id === hoverId || n.id === selId;
        const isNb = Boolean(focusId && nbSet?.has(n.id));
        const isMatch = hasSearch && searchMatches.has(n.id);
        const isHub = n.group === 'hub';

        let textAlpha = 0;
        let priority = n.degree || 0;
        if (isHot) {
          textAlpha = 1;
          priority = 10000;
        } else if (isMatch) {
          textAlpha = 0.96;
          priority = 5000 + (n.degree || 0);
        } else if (isNb) {
          textAlpha = 0.9;
          priority = 3000 + (n.degree || 0);
        } else if (focusId) {
          continue;
        } else if (isHub) {
          textAlpha = 0.92;
          priority = 2000 + (n.degree || 0);
        } else if (cam.k >= cfg.textFadeZoom) {
          textAlpha = Math.min(0.84, (cam.k - cfg.textFadeZoom) * 1.6 + 0.25);
        } else if (n.degree >= 6 && cam.k >= cfg.textFadeZoom * 0.65) {
          textAlpha = Math.min(0.75, (cam.k - cfg.textFadeZoom * 0.5) * 1.4);
        } else {
          continue;
        }

        const sx = cx0 + n.x * cam.k;
        const sy = cy0 + n.y * cam.k;
        if (sx < -120 || sx > width + 120 || sy < -40 || sy > height + 40) continue;

        const maxChars = isHot ? 36 : isHub ? 20 : 16;
        const text = n.label.length > maxChars ? `${n.label.slice(0, maxChars - 1)}…` : n.label;
        cands.push({
          node: n,
          sx,
          sy,
          rScreen: n.radius * cfg.nodeScale * cam.k,
          priority,
          alpha: textAlpha,
          isHot,
          isMatch,
          text,
        });
      }

      cands.sort((a, b) => b.priority - a.priority);

      const placed: Array<{ x1: number; y1: number; x2: number; y2: number }> = [];
      ctx.textAlign = 'center';
      ctx.textBaseline = 'top';

      for (let i = 0; i < cands.length; i++) {
        const c = cands[i];
        const fontSize = c.isHot ? 12.5 : c.node.group === 'hub' ? 12 : 11;
        ctx.font = `${c.isHot || c.node.group === 'hub' ? '600' : '500'} ${fontSize}px system-ui, -apple-system, "Segoe UI", sans-serif`;
        const textW = ctx.measureText(c.text).width;
        const textH = fontSize + 4;
        const labelY = c.sy + c.rScreen + 5;
        const padX = c.isHot ? 8 : 6;
        const padY = 4;
        const box = {
          x1: c.sx - textW / 2 - padX,
          y1: labelY - padY,
          x2: c.sx + textW / 2 + padX,
          y2: labelY + textH + padY,
        };

        if (!c.isHot) {
          let collides = false;
          for (let j = 0; j < placed.length; j++) {
            const p = placed[j];
            if (box.x1 < p.x2 && box.x2 > p.x1 && box.y1 < p.y2 && box.y2 > p.y1) {
              collides = true;
              break;
            }
          }
          if (collides) continue;
        }
        placed.push(box);

        // Clean pill backdrop for hovered/selected/hub labels so lines never obscure text
        if (c.isHot || c.node.group === 'hub') {
          const rx = box.x1 + 2;
          const ry = labelY - 2;
          const rw = textW + (padX - 2) * 2;
          const rh = textH + 2;
          ctx.globalAlpha = c.isHot ? 0.94 : 0.78;
          ctx.fillStyle = pal.surface;
          ctx.beginPath();
          ctx.roundRect(rx, ry, rw, rh, 5);
          ctx.fill();
          if (c.isHot) {
            ctx.strokeStyle = pal.accent;
            ctx.lineWidth = 1;
            ctx.stroke();
          }
        }

        ctx.globalAlpha = c.alpha;
        ctx.fillStyle = c.isMatch ? pal.accent : pal.text;
        ctx.fillText(c.text, c.sx, labelY);
      }

      ctx.globalAlpha = 1;
    };

    const tick = () => {
      stepPhysics();
      draw();
      rafId = requestAnimationFrame(tick);
    };
    rafId = requestAnimationFrame(tick);

    return () => {
      cancelAnimationFrame(rafId);
      ro?.disconnect();
    };
  }, []);

  // Screen <-> World Coordinate Helpers + Pointer Interactions
  const screenToWorld = (clientX: number, clientY: number) => {
    const canvas = canvasRef.current;
    if (!canvas) return { x: 0, y: 0 };
    const rect = canvas.getBoundingClientRect();
    const sx = clientX - rect.left;
    const sy = clientY - rect.top;
    const cam = camRef.current;
    return {
      x: (sx - rect.width / 2 - cam.x) / cam.k,
      y: (sy - rect.height / 2 - cam.y) / cam.k,
    };
  };

  const hitTestNode = (wx: number, wy: number): SimNode | null => {
    const nodes = simNodesRef.current;
    const scale = settingsRef.current.nodeScale;
    const pad = 5 / Math.max(0.5, camRef.current.k);
    for (let i = nodes.length - 1; i >= 0; i--) {
      const n = nodes[i];
      const r = n.radius * scale + pad;
      const dx = wx - n.x;
      const dy = wy - n.y;
      if (dx * dx + dy * dy <= r * r) return n;
    }
    return null;
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (e.button !== 0) return;
    e.currentTarget.setPointerCapture(e.pointerId);
    const { x, y } = screenToWorld(e.clientX, e.clientY);
    const hit = hitTestNode(x, y);
    if (hit) {
      hit.fx = hit.x;
      hit.fy = hit.y;
      dragRef.current = {
        mode: 'node',
        node: hit,
        startX: e.clientX,
        startY: e.clientY,
        camStartX: camRef.current.x,
        camStartY: camRef.current.y,
        moved: false,
      };
      alphaRef.current = Math.max(alphaRef.current, 0.35);
    } else {
      dragRef.current = {
        mode: 'pan',
        node: null,
        startX: e.clientX,
        startY: e.clientY,
        camStartX: camRef.current.x,
        camStartY: camRef.current.y,
        moved: false,
      };
    }
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const drag = dragRef.current;
    if (drag.mode === 'node' && drag.node) {
      if (Math.hypot(e.clientX - drag.startX, e.clientY - drag.startY) > 3) {
        drag.moved = true;
      }
      const { x, y } = screenToWorld(e.clientX, e.clientY);
      drag.node.fx = x;
      drag.node.fy = y;
      drag.node.x = x;
      drag.node.y = y;
      return;
    }
    if (drag.mode === 'pan') {
      const dx = e.clientX - drag.startX;
      const dy = e.clientY - drag.startY;
      if (Math.hypot(dx, dy) > 3) drag.moved = true;
      camRef.current = { ...camRef.current, x: drag.camStartX + dx, y: drag.camStartY + dy };
      return;
    }
    const { x, y } = screenToWorld(e.clientX, e.clientY);
    const hit = hitTestNode(x, y);
    const nextHover = hit ? hit.id : '';
    if (hoverIdRef.current !== nextHover) {
      hoverIdRef.current = nextHover;
      setHoveredIdState(nextHover);
    }
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const drag = dragRef.current;
    if (drag.mode === 'node' && drag.node) {
      const clicked = drag.node;
      clicked.fx = null;
      clicked.fy = null;
      if (!drag.moved) {
        setSelectedId(clicked.id);
      }
    } else if (drag.mode === 'pan' && !drag.moved) {
      setSelectedId('');
      setLocalDepth(0);
    }
    dragRef.current = { mode: 'none', node: null, startX: 0, startY: 0, camStartX: 0, camStartY: 0, moved: false };
    try {
      e.currentTarget.releasePointerCapture(e.pointerId);
    } catch {
      // ignore
    }
  };

  const handleDoubleClick = (e: React.MouseEvent<HTMLCanvasElement>) => {
    const { x, y } = screenToWorld(e.clientX, e.clientY);
    const hit = hitTestNode(x, y);
    if (hit) {
      focusNodeById(hit.id);
    } else {
      fitView();
    }
  };

  const handleWheel = (e: React.WheelEvent<HTMLCanvasElement>) => {
    e.preventDefault();
    const canvas = canvasRef.current;
    if (!canvas) return;
    const rect = canvas.getBoundingClientRect();
    const sx = e.clientX - rect.left - rect.width / 2;
    const sy = e.clientY - rect.top - rect.height / 2;
    const cam = camRef.current;
    const factor = e.deltaY < 0 ? 1.12 : 0.89;
    const nextK = Math.max(0.22, Math.min(3.5, cam.k * factor));
    const ratio = nextK / cam.k;
    camRef.current = {
      x: sx - (sx - cam.x) * ratio,
      y: sy - (sy - cam.y) * ratio,
      k: nextK,
    };
  };

  const zoomStep = (mult: number) => {
    const cam = camRef.current;
    const nextK = Math.max(0.22, Math.min(3.5, cam.k * mult));
    const ratio = nextK / cam.k;
    camRef.current = { x: cam.x * ratio, y: cam.y * ratio, k: nextK };
  };

  // Vault Actions
  const handlePickVault = async () => {
    setVaultBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; cancelled?: boolean; error?: string }>('/api/knowledge/vaults', {
        action: 'pick',
      });
      if (res?.cancelled) return;
      if (res && res.ok === false) throw new Error(res.error || '挂载知识库失败');
      await loadGraph(false);
      pushToast({ text: '已挂载本地知识库并刷新图谱', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setVaultBusy(false);
    }
  };

  const handleAddVault = async (e: React.FormEvent) => {
    e.preventDefault();
    const p = vaultInput.trim();
    if (!p) return;
    setVaultBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/knowledge/vaults', {
        action: 'add',
        path: p,
      });
      if (res && res.ok === false) throw new Error(res.error || '挂载知识库失败');
      setVaultInput('');
      await loadGraph(false);
      pushToast({ text: '已挂载本地知识库', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setVaultBusy(false);
    }
  };

  const handleRemoveVault = async (vaultPath: string) => {
    setVaultBusy(true);
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/knowledge/vaults', {
        action: 'remove',
        path: vaultPath,
      });
      if (res && res.ok === false) throw new Error(res.error || '移除知识库失败');
      await loadGraph(false);
      pushToast({ text: '已卸载该本地知识库', tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setVaultBusy(false);
    }
  };

  // Shared Graph Create Entity / Relation
  const handleCreateSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreateBusy(true);
    try {
      if (newNodeMode === 'entity') {
        const name = entName.trim();
        const obs = entObs
          .split(/\r?\n/)
          .map((s) => s.trim())
          .filter(Boolean);
        if (!name || obs.length === 0) {
          pushToast({ text: '请填写节点名称与至少 1 条说明', tone: 'warn' });
          return;
        }
        const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/graph/add', {
          name,
          entityType: entType,
          observations: obs,
        });
        if (res && res.ok === false) throw new Error(res.error || '添加节点失败');
        setEntName('');
        setEntObs('');
        setCreateOpen(false);
        await loadGraph(true);
        pushToast({ text: `已新增图谱节点「${name}」`, tone: 'ok' });
      } else {
        const from = relFrom.trim();
        const to = relTo.trim();
        if (!from || !to) {
          pushToast({ text: '请填写起点与终点节点名', tone: 'warn' });
          return;
        }
        const res = await apiPost<{ ok?: boolean; error?: string }>('/api/knowledge/relation', {
          action: 'add',
          from,
          to,
          relationType: relType.trim() || 'relates_to',
        });
        if (res && res.ok === false) throw new Error(res.error || '添加连线失败');
        setRelFrom('');
        setRelTo('');
        setCreateOpen(false);
        await loadGraph(true);
        pushToast({ text: `已连线：${from} → ${to}`, tone: 'ok' });
      }
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    } finally {
      setCreateBusy(false);
    }
  };

  const handleOpenNodeFolder = async (id: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/knowledge/open', { id });
      if (res && res.ok === false) throw new Error(res.error || '打开目录失败');
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const handleDeleteSharedEntity = async (entityName: string) => {
    try {
      const res = await apiPost<{ ok?: boolean; error?: string }>('/api/memory/graph/delete', {
        name: entityName,
      });
      if (res && res.ok === false) throw new Error(res.error || '删除节点失败');
      setSelectedId('');
      setLocalDepth(0);
      await loadGraph(true);
      pushToast({ text: `已删除共享图谱节点「${entityName}」`, tone: 'ok' });
    } catch (err) {
      pushToast({ text: err instanceof Error ? err.message : String(err), tone: 'err' });
    }
  };

  const vaults: KnowledgeVaultInfo[] = graphResp?.vaults ?? [];
  const stats = graphResp?.stats;
  const topTags = (graphResp?.tags ?? []).slice(0, 14);
  const sharedNodeNames = useMemo(
    () => (graphResp?.nodes ?? []).filter((n) => n.group === 'shared').map((n) => n.label),
    [graphResp?.nodes],
  );

  return (
    <div className="kg-shell">
      {/* Top Toolbar */}
      <div className="kg-topbar">
        <div className="kg-topbar-left">
          <div className="kg-search-wrap">
            <Search size={13} className="kg-search-ico" />
            <input
              type="search"
              className="kg-search-inp"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder="搜索节点、#标签、路径…"
              aria-label="搜索知识图谱"
            />
          </div>

          <div className="kg-group-pills" role="tablist" aria-label="按来源筛选图谱">
            {(
              [
                { id: 'all', label: '全部', cnt: stats?.totalNodes ?? 0 },
                { id: 'shared', label: '共享图谱', cnt: stats?.sharedCount ?? 0 },
                { id: 'native', label: '本地记忆', cnt: stats?.nativeCount ?? 0 },
                { id: 'rules', label: '全局规则', cnt: stats?.rulesCount ?? 0 },
                { id: 'vault', label: '知识库', cnt: stats?.vaultCount ?? 0 },
              ] as const
            ).map((g) => (
              <button
                key={g.id}
                type="button"
                role="tab"
                aria-selected={groupFilter === g.id}
                className={`kg-pill${groupFilter === g.id ? ' active' : ''}`}
                onClick={() => setGroupFilter(g.id)}
              >
                <span>{g.label}</span>
                <span className="kg-pill-cnt">{g.cnt}</span>
              </button>
            ))}
          </div>

          {activeTag && (
            <button
              type="button"
              className="kg-active-tag"
              onClick={() => setActiveTag('')}
              title="点击清除标签筛选"
            >
              <span>#{activeTag}</span>
              <X size={12} />
            </button>
          )}
        </div>

        <div className="kg-topbar-right">
          {selectedId && (
            <div className="kg-local-seg" role="group" aria-label="局部图谱深度">
              {(
                [
                  { v: 0, lbl: '全局' },
                  { v: 1, lbl: '1跳' },
                  { v: 2, lbl: '2跳' },
                ] as const
              ).map((opt) => (
                <button
                  key={opt.v}
                  type="button"
                  className={`kg-local-btn${localDepth === opt.v ? ' active' : ''}`}
                  onClick={() => setLocalDepth(opt.v)}
                >
                  {opt.lbl}
                </button>
              ))}
            </div>
          )}

          <UiButton
            variant={vaultsOpen ? 'secondary' : 'outline'}
            size="sm"
            onClick={() => {
              setVaultsOpen((v) => !v);
              setCreateOpen(false);
              setSettingsOpen(false);
            }}
          >
            <FolderPlus size={13} />
            <span>知识库 ({vaults.length})</span>
          </UiButton>

          <UiButton
            variant={createOpen ? 'secondary' : 'outline'}
            size="sm"
            onClick={() => {
              setCreateOpen((v) => !v);
              setVaultsOpen(false);
              setSettingsOpen(false);
            }}
          >
            <Plus size={13} />
            <span>新增</span>
          </UiButton>

          <UiButton
            variant={settingsOpen ? 'secondary' : 'outline'}
            size="sm"
            title="图谱显示与物理力学设置"
            onClick={() => {
              setSettingsOpen((v) => !v);
              setVaultsOpen(false);
              setCreateOpen(false);
            }}
          >
            <SlidersHorizontal size={13} />
            <span>视图</span>
          </UiButton>

          <UiButton variant="ghost" size="sm" loading={loading} onClick={() => void loadGraph(false)}>
            {!loading && <RefreshCw size={13} />}
          </UiButton>
        </div>
      </div>

      {/* Main Canvas Stage + Floating Overlays + Right Inspector */}
      <div className="kg-workspace">
        <div
          ref={stageRef}
          className={`kg-stage${hoveredIdState ? ' is-pointer' : ''}`}
        >
          <canvas
            ref={canvasRef}
            className="kg-canvas"
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={handlePointerUp}
            onPointerCancel={handlePointerUp}
            onDoubleClick={handleDoubleClick}
            onWheel={handleWheel}
          />

          {/* Empty state overlay */}
          {!loading && filteredGraph.nodes.length === 0 && (
            <div className="kg-empty-overlay">
              <UiEmptyState title="当前筛选条件下暂无知识节点">
                <div style={{ display: 'inline-flex', gap: 8 }}>
                  <UiButton variant="outline" size="sm" onClick={() => { setGroupFilter('all'); setActiveTag(''); setLocalDepth(0); }}>
                    重置筛选
                  </UiButton>
                  <UiButton variant="primary" size="sm" onClick={() => setVaultsOpen(true)}>
                    <FolderPlus size={13} />
                    <span>挂载 Obsidian / 本地知识库</span>
                  </UiButton>
                </div>
              </UiEmptyState>
            </div>
          )}

          {/* Floating Popover 1: Local Markdown / Obsidian Vaults */}
          {vaultsOpen && (
            <div className="kg-popover" role="dialog" aria-label="本地知识库管理">
              <div className="kg-pop-head">
                <span className="kg-pop-title">
                  <FolderPlus size={14} />
                  <span>本地知识库 / Obsidian 仓库</span>
                </span>
                <button type="button" className="ohlao-icon-btn" onClick={() => setVaultsOpen(false)}>
                  <X size={13} />
                </button>
              </div>
              <div className="kg-pop-hint">
                支持直接挂载任意 Obsidian Vault 或 Markdown Wiki 目录，自动解析 [[双向链接]]、相对路径链接与 #标签。
              </div>
              <form className="kg-pop-form" onSubmit={handleAddVault}>
                <input
                  type="text"
                  className="kg-pop-input"
                  value={vaultInput}
                  onChange={(e) => setVaultInput(e.target.value)}
                  placeholder="粘贴目录路径（如 ~/Notes 或 Obsidian Vault）"
                />
                <div className="kg-pop-acts">
                  <UiButton type="button" variant="outline" size="sm" loading={vaultBusy} onClick={() => void handlePickVault()}>
                    {!vaultBusy && <FolderOpen size={13} />}
                    <span>浏览文件夹</span>
                  </UiButton>
                  <UiButton type="submit" variant="primary" size="sm" loading={vaultBusy} disabled={!vaultInput.trim()}>
                    挂载目录
                  </UiButton>
                </div>
              </form>
              {vaults.length > 0 && (
                <div className="kg-vault-list">
                  {vaults.map((v) => (
                    <div key={v.path} className="kg-vault-row">
                      <div className="kg-vault-info">
                        <span className="kg-vault-name">
                          {v.name} <UiBadge variant="quiet" mono tone="neutral">{v.noteCount} 篇</UiBadge>
                        </span>
                        <span className="kg-vault-path" title={v.path}>{v.path}</span>
                      </div>
                      <UiButton
                        variant="ghost"
                        size="sm"
                        disabled={vaultBusy}
                        onClick={() => void handleRemoveVault(v.path)}
                      >
                        <Trash2 size={12} />
                      </UiButton>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Floating Popover 2: Quick Create Node / Relation */}
          {createOpen && (
            <div className="kg-popover" role="dialog" aria-label="新增图谱节点或连线">
              <div className="kg-pop-head">
                <span className="kg-pop-title">
                  <Sparkles size={14} />
                  <span>写入共享知识图谱</span>
                </span>
                <button type="button" className="ohlao-icon-btn" onClick={() => setCreateOpen(false)}>
                  <X size={13} />
                </button>
              </div>
              <div className="kg-local-seg" style={{ width: '100%' }}>
                <button
                  type="button"
                  style={{ flex: 1 }}
                  className={`kg-local-btn${newNodeMode === 'entity' ? ' active' : ''}`}
                  onClick={() => setNewNodeMode('entity')}
                >
                  新增知识节点
                </button>
                <button
                  type="button"
                  style={{ flex: 1 }}
                  className={`kg-local-btn${newNodeMode === 'relation' ? ' active' : ''}`}
                  onClick={() => setNewNodeMode('relation')}
                >
                  新增节点连线
                </button>
              </div>
              <form className="kg-pop-form" onSubmit={handleCreateSubmit}>
                {newNodeMode === 'entity' ? (
                  <>
                    <input
                      type="text"
                      className="kg-pop-input"
                      placeholder="节点名称（如：OHLAO 架构）"
                      value={entName}
                      onChange={(e) => setEntName(e.target.value)}
                    />
                    <select
                      className="kg-pop-input"
                      value={entType}
                      onChange={(e) => setEntType(e.target.value)}
                    >
                      <option value="concept">核心概念 (concept)</option>
                      <option value="project">项目 (project)</option>
                      <option value="preference">偏好约定 (preference)</option>
                      <option value="note">笔记 (note)</option>
                    </select>
                    <textarea
                      className="kg-pop-textarea"
                      placeholder="每行一条关键观察 / 记忆要点…"
                      value={entObs}
                      onChange={(e) => setEntObs(e.target.value)}
                    />
                  </>
                ) : (
                  <>
                    <input
                      type="text"
                      list="kgSharedNodesList"
                      className="kg-pop-input"
                      placeholder="起点节点名"
                      value={relFrom}
                      onChange={(e) => setRelFrom(e.target.value)}
                    />
                    <input
                      type="text"
                      className="kg-pop-input"
                      placeholder="关系标签（如：依赖 / 属于 / 参考）"
                      value={relType}
                      onChange={(e) => setRelType(e.target.value)}
                    />
                    <input
                      type="text"
                      list="kgSharedNodesList"
                      className="kg-pop-input"
                      placeholder="终点节点名"
                      value={relTo}
                      onChange={(e) => setRelTo(e.target.value)}
                    />
                    <datalist id="kgSharedNodesList">
                      {sharedNodeNames.map((n) => (
                        <option key={n} value={n} />
                      ))}
                    </datalist>
                  </>
                )}
                <div className="kg-pop-acts">
                  <UiButton type="submit" variant="primary" size="sm" loading={createBusy}>
                    <Plus size={13} />
                    <span>{newNodeMode === 'entity' ? '写入节点' : '建立连线'}</span>
                  </UiButton>
                </div>
              </form>
            </div>
          )}

          {/* Floating Popover 3: Obsidian-Style Graph Display & Physics Controls */}
          {settingsOpen && (
            <div className="kg-popover kg-settings-pop" role="dialog" aria-label="图谱显示与力学设置">
              <div className="kg-pop-head">
                <span className="kg-pop-title">
                  <SlidersHorizontal size={14} />
                  <span>图谱设置（Obsidian 模式）</span>
                </span>
                <button type="button" className="ohlao-icon-btn" onClick={() => setSettingsOpen(false)}>
                  <X size={13} />
                </button>
              </div>

              <div className="kg-set-sec">
                <span className="kg-set-sec-title">过滤与显示</span>
                <label className="kg-toggle-row">
                  <span>显示标签节点 (#tag)</span>
                  <input
                    type="checkbox"
                    checked={settings.showTags}
                    onChange={(e) => setSettings((s) => ({ ...s, showTags: e.target.checked }))}
                  />
                </label>
                <label className="kg-toggle-row">
                  <span>显示孤立节点 (Orphans)</span>
                  <input
                    type="checkbox"
                    checked={settings.showOrphans}
                    onChange={(e) => setSettings((s) => ({ ...s, showOrphans: e.target.checked }))}
                  />
                </label>
                <label className="kg-toggle-row">
                  <span>显示客户端/目录枢纽</span>
                  <input
                    type="checkbox"
                    checked={settings.showHubs}
                    onChange={(e) => setSettings((s) => ({ ...s, showHubs: e.target.checked }))}
                  />
                </label>
                <label className="kg-toggle-row">
                  <span>显示方向箭头</span>
                  <input
                    type="checkbox"
                    checked={settings.showArrows}
                    onChange={(e) => setSettings((s) => ({ ...s, showArrows: e.target.checked }))}
                  />
                </label>
              </div>

              <div className="kg-set-sec">
                <span className="kg-set-sec-title">视觉比例</span>
                <label className="kg-slider-row">
                  <span>节点大小 ({settings.nodeScale.toFixed(1)}x)</span>
                  <input
                    type="range"
                    min={0.6}
                    max={1.8}
                    step={0.1}
                    value={settings.nodeScale}
                    onChange={(e) => setSettings((s) => ({ ...s, nodeScale: Number(e.target.value) }))}
                  />
                </label>
                <label className="kg-slider-row">
                  <span>文字淡入阈值 ({settings.textFadeZoom.toFixed(2)})</span>
                  <input
                    type="range"
                    min={0.35}
                    max={1.8}
                    step={0.05}
                    value={settings.textFadeZoom}
                    onChange={(e) => setSettings((s) => ({ ...s, textFadeZoom: Number(e.target.value) }))}
                  />
                </label>
              </div>

              <div className="kg-set-sec">
                <span className="kg-set-sec-title">物理力学</span>
                <label className="kg-slider-row">
                  <span>向心力 Center ({settings.centerForce.toFixed(2)})</span>
                  <input
                    type="range"
                    min={0.01}
                    max={0.12}
                    step={0.01}
                    value={settings.centerForce}
                    onChange={(e) => setSettings((s) => ({ ...s, centerForce: Number(e.target.value) }))}
                  />
                </label>
                <label className="kg-slider-row">
                  <span>排斥力 Repel ({Math.round(settings.repelForce)})</span>
                  <input
                    type="range"
                    min={120}
                    max={900}
                    step={20}
                    value={settings.repelForce}
                    onChange={(e) => setSettings((s) => ({ ...s, repelForce: Number(e.target.value) }))}
                  />
                </label>
                <label className="kg-slider-row">
                  <span>链接张力 Link ({settings.linkForce.toFixed(2)})</span>
                  <input
                    type="range"
                    min={0.02}
                    max={0.25}
                    step={0.01}
                    value={settings.linkForce}
                    onChange={(e) => setSettings((s) => ({ ...s, linkForce: Number(e.target.value) }))}
                  />
                </label>
                <label className="kg-slider-row">
                  <span>链接距离 Distance ({Math.round(settings.linkDistance)})</span>
                  <input
                    type="range"
                    min={40}
                    max={190}
                    step={5}
                    value={settings.linkDistance}
                    onChange={(e) => setSettings((s) => ({ ...s, linkDistance: Number(e.target.value) }))}
                  />
                </label>
              </div>

              {topTags.length > 0 && (
                <div className="kg-set-sec">
                  <span className="kg-set-sec-title">热门标签筛选</span>
                  <div className="kg-tag-cloud">
                    {topTags.map((t) => (
                      <button
                        key={t.tag}
                        type="button"
                        className={`kg-tag-chip${activeTag.toLowerCase() === t.tag.toLowerCase() ? ' active' : ''}`}
                        onClick={() => setActiveTag((cur) => (cur.toLowerCase() === t.tag.toLowerCase() ? '' : t.tag))}
                      >
                        #{t.tag} ({t.count})
                      </button>
                    ))}
                  </div>
                </div>
              )}

              <div className="kg-pop-acts">
                <UiButton variant="ghost" size="sm" onClick={() => setSettings(DEFAULT_SETTINGS)}>
                  恢复默认
                </UiButton>
                <UiButton variant="outline" size="sm" onClick={reheatSimulation}>
                  <Play size={12} />
                  <span>重排动画</span>
                </UiButton>
              </div>
            </div>
          )}

          {/* Bottom-Left Legend & Live Counter */}
          <div className="kg-legend">
            <span className="kg-legend-stat">
              <Network size={12} />
              <span>
                {filteredGraph.nodes.length} 节点 · {filteredGraph.edges.length} 连线
              </span>
            </span>
            {(['shared', 'native', 'rules', 'vault', 'tag'] as const).map((g) => (
              <span key={g} className="kg-legend-item">
                <i className={`kg-legend-dot is-${g}`} />
                <span>{GROUP_META[g].label}</span>
              </span>
            ))}
          </div>

          {/* Bottom-Right Canvas Controls */}
          <div className="kg-zoom-bar" role="group" aria-label="画布缩放控制">
            <button type="button" className="kg-zoom-btn" title="放大" onClick={() => zoomStep(1.22)}>
              <ZoomIn size={14} />
            </button>
            <button type="button" className="kg-zoom-btn" title="缩小" onClick={() => zoomStep(0.82)}>
              <ZoomOut size={14} />
            </button>
            <button type="button" className="kg-zoom-btn" title="适应全部节点" onClick={fitView}>
              <Maximize2 size={14} />
            </button>
            <button type="button" className="kg-zoom-btn" title="重新物理散开" onClick={reheatSimulation}>
              <Compass size={14} />
            </button>
          </div>
        </div>

        {/* Right Slide-in Node Inspector Drawer (Obsidian Backlinks + Preview) */}
        {selectedId && (
          <aside className="kg-inspector" aria-label="知识节点详情">
            <div className="kg-insp-head">
              <div className="kg-insp-title-wrap">
                <span className="kg-insp-title" title={nodeDetail?.node?.label || selectedId}>
                  {nodeDetail?.node?.label || '加载中…'}
                </span>
                <div className="kg-insp-badges">
                  {nodeDetail?.node?.group && (
                    <UiBadge variant="dot" tone="info">
                      {GROUP_META[nodeDetail.node.group]?.label || nodeDetail.node.group}
                    </UiBadge>
                  )}
                  {nodeDetail?.node?.vaultName && (
                    <UiBadge variant="quiet" tone="neutral">{nodeDetail.node.vaultName}</UiBadge>
                  )}
                  {typeof nodeDetail?.node?.sizeBytes === 'number' && nodeDetail.node.sizeBytes > 0 && (
                    <UiBadge variant="quiet" mono tone="neutral">{fmtBytes(nodeDetail.node.sizeBytes)}</UiBadge>
                  )}
                </div>
              </div>
              <button
                type="button"
                className="ohlao-icon-btn"
                aria-label="关闭节点详情"
                onClick={() => {
                  setSelectedId('');
                  setLocalDepth(0);
                }}
              >
                <X size={14} />
              </button>
            </div>

            {nodeDetail?.node?.path && (
              <div className="kg-insp-path" title={nodeDetail.node.path}>
                {nodeDetail.node.path}
              </div>
            )}

            <div className="kg-insp-actions">
              <UiButton
                variant={localDepth > 0 ? 'primary' : 'outline'}
                size="sm"
                onClick={() => setLocalDepth((d) => (d === 0 ? 1 : d === 1 ? 2 : 0))}
              >
                <GitBranch size={13} />
                <span>{localDepth === 0 ? '聚焦局部图谱' : `局部 ${localDepth} 跳（点击切换）`}</span>
              </UiButton>
              {nodeDetail?.node?.path && (
                <UiButton
                  variant="ghost"
                  size="sm"
                  onClick={() => void handleOpenNodeFolder(selectedId)}
                >
                  <FolderOpen size={13} />
                  <span>打开目录</span>
                </UiButton>
              )}
              {nodeDetail?.node?.group === 'shared' && (
                <UiButton
                  variant="ghost"
                  size="sm"
                  style={{ color: 'var(--ui-danger)' }}
                  onClick={() => void handleDeleteSharedEntity(nodeDetail.node.label)}
                >
                  <Trash2 size={13} />
                </UiButton>
              )}
            </div>

            {/* Tags */}
            {Array.isArray(nodeDetail?.node?.tags) && nodeDetail.node.tags.length > 0 && (
              <div className="kg-insp-sec">
                <span className="kg-insp-sec-lbl">标签</span>
                <div className="kg-tag-cloud">
                  {nodeDetail.node.tags.map((t) => (
                    <button
                      key={t}
                      type="button"
                      className={`kg-tag-chip${activeTag.toLowerCase() === t.toLowerCase() ? ' active' : ''}`}
                      onClick={() => setActiveTag((cur) => (cur.toLowerCase() === t.toLowerCase() ? '' : t))}
                    >
                      #{t}
                    </button>
                  ))}
                </div>
              </div>
            )}

            {/* Outlinks & Backlinks */}
            <div className="kg-insp-links">
              <div className="kg-insp-sec">
                <span className="kg-insp-sec-lbl">
                  <Link2 size={12} />
                  <span>出链 ({nodeDetail?.outlinks?.length ?? 0})</span>
                </span>
                {(nodeDetail?.outlinks ?? []).length === 0 ? (
                  <span className="kg-insp-empty">无出链</span>
                ) : (
                  <div className="kg-link-chips">
                    {(nodeDetail?.outlinks ?? []).slice(0, 24).map((nb) => (
                      <button
                        key={`out:${nb.id}:${nb.kind}`}
                        type="button"
                        className="kg-link-chip"
                        onClick={() => focusNodeById(nb.id)}
                      >
                        <i className={`kg-legend-dot is-${nb.group}`} />
                        <span>{nb.label}</span>
                        {nb.edge && <span className="kg-link-rel">{nb.edge}</span>}
                      </button>
                    ))}
                  </div>
                )}
              </div>

              <div className="kg-insp-sec">
                <span className="kg-insp-sec-lbl">
                  <Link2 size={12} />
                  <span>反向链接 ({nodeDetail?.backlinks?.length ?? 0})</span>
                </span>
                {(nodeDetail?.backlinks ?? []).length === 0 ? (
                  <span className="kg-insp-empty">无反向链接</span>
                ) : (
                  <div className="kg-link-chips">
                    {(nodeDetail?.backlinks ?? []).slice(0, 24).map((nb) => (
                      <button
                        key={`in:${nb.id}:${nb.kind}`}
                        type="button"
                        className="kg-link-chip"
                        onClick={() => focusNodeById(nb.id)}
                      >
                        <i className={`kg-legend-dot is-${nb.group}`} />
                        <span>{nb.label}</span>
                        {nb.edge && <span className="kg-link-rel">{nb.edge}</span>}
                      </button>
                    ))}
                  </div>
                )}
              </div>
            </div>

            {/* Live Markdown / Observations Content Preview */}
            <div className="kg-insp-content-wrap">
              <span className="kg-insp-sec-lbl">正文预览</span>
              <pre className="kg-insp-content">
                {detailLoading
                  ? '正在读取节点正文…'
                  : nodeDetail?.content || nodeDetail?.node?.summary || '（无正文内容）'}
              </pre>
            </div>
          </aside>
        )}
      </div>
    </div>
  );
}
