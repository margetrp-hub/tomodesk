import type { McpPresetItem, McpServerItem } from '@/shared/types';
import { cleanHost } from '@/lib/api';

interface FriendlyMcpMeta {
  title: string;
  desc: string;
}

const KNOWN_MCP_META: Record<string, FriendlyMcpMeta> = {
  'chrome-devtools': {
    title: 'Chrome 浏览器调试',
    desc: '控制浏览器打开网页、截图、查看控制台与排查网络问题',
  },
  'chrome-devtools-mcp': {
    title: 'Chrome 浏览器调试',
    desc: '控制浏览器打开网页、截图、查看控制台与排查网络问题',
  },
  'ohlao-craft-ui': {
    title: 'Craft UI 设计组件库',
    desc: '查询 Craft UI 组件文档、设计规范与界面审美检查',
  },
  'craft-ui': {
    title: 'Craft UI 设计组件库',
    desc: '查询 Craft UI 组件文档、设计规范与界面审美检查',
  },
  pencil: {
    title: 'Pencil 设计画布',
    desc: '读取和编辑 .pen 界面设计稿，辅助视觉稿转前端代码',
  },
  node_repl: {
    title: 'Node.js 代码沙箱',
    desc: '在本地沙箱直接执行和测试 JavaScript / Node.js 代码',
  },
  'agy-fast': {
    title: 'agy-fast 极速工具箱',
    desc: '合并批量搜索、文件修改与命令检查，显著降低等待耗时',
  },
  context7: {
    title: 'Context7 实时文档',
    desc: '自动查询各大开源框架与库的最新官方文档和 API 示例',
  },
  playwright: {
    title: 'Playwright 网页自动化',
    desc: '驱动真实浏览器自动点击、填表、截图与回归测试',
  },
  filesystem: {
    title: '本地文件读写',
    desc: '授权 AI 安全浏览、搜索和编辑指定本地目录中的文件',
  },
  github: {
    title: 'GitHub 仓库助手',
    desc: '查询和协作管理 GitHub 代码仓库、Issue 与 Pull Request',
  },
  figma: {
    title: 'Figma 设计稿连接',
    desc: '直接读取 Figma 页面结构、样式变量与切图生成代码',
  },
  notion: {
    title: 'Notion 知识库',
    desc: '搜索、读取与整理 Notion 页面文档和数据库记录',
  },
  memory: {
    title: '持久记忆图谱',
    desc: '跨对话记录你的长期偏好、项目背景与关键决策',
  },
  'sequential-thinking': {
    title: '分步深度思考',
    desc: '帮助模型把复杂工程问题拆成清晰步骤逐步推理验证',
  },
  fetch: {
    title: '网页内容抓取',
    desc: '抓取指定网页正文并转为精简文本供 AI 阅读分析',
  },
  blender: {
    title: 'Blender 3D 建模',
    desc: '连接本地 Blender 进行 3D 场景操作、渲染与脚本建模',
  },
  postgres: {
    title: 'PostgreSQL 数据库',
    desc: '查询 PostgreSQL 表结构并执行只读分析与排查',
  },
  supabase: {
    title: 'Supabase 后端平台',
    desc: '管理 Supabase 数据库、认证、存储与边缘函数',
  },
};

export function describeMcpServer(
  srv: McpServerItem,
  preset?: McpPresetItem,
): { title: string; rawId: string; desc: string; kindLabel: string } {
  const key = srv.name.trim().toLowerCase();
  const known = KNOWN_MCP_META[key];
  const isRemote = srv.transport === 'http' || srv.transport === 'sse';
  const kindLabel = isRemote ? '云端' : '本地';

  const title = known?.title || preset?.title || srv.name;
  const rawId = title.toLowerCase() !== key ? srv.name : '';

  let desc = known?.desc || preset?.desc || '';
  if (!desc) {
    if (isRemote && srv.url) {
      const host = cleanHost(srv.url);
      desc = host ? `连接远程扩展服务（${host}）` : '连接远程扩展服务接口';
    } else {
      desc = '本地命令行扩展工具，点右侧编辑可查看完整启动配置';
    }
  }

  return { title, rawId, desc, kindLabel };
}

export function loadSavedOrder(storageKey: string): string[] {
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

export function saveOrder(storageKey: string, ids: string[]): void {
  try {
    localStorage.setItem(storageKey, JSON.stringify(ids));
  } catch {
    // ignore storage errors
  }
}

export function moveIdBefore(currentIds: string[], fromId: string, toId: string): string[] {
  if (!fromId || !toId || fromId === toId) return currentIds;
  const next = currentIds.filter((id) => id !== fromId);
  const targetIdx = next.indexOf(toId);
  if (targetIdx === -1) {
    next.push(fromId);
    return next;
  }
  next.splice(targetIdx, 0, fromId);
  return next;
}
