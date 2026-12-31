// Multi-Client Context Insights Engine (Zero external dependencies, Node >= 22.13)
// Strictly read-only local session aggregator across all OHLAO-supported clients & multiple scan roots:
//   1. Antigravity (~/.gemini/antigravity & antigravity-insiders)
//   2. Claude Code ($CLAUDE_CONFIG_DIR/projects & ~/.claude/projects)
//   3. Codex ($CODEX_HOME & ~/.codex sessions/archived_sessions)
//   4. OpenCode (~/.local/share/opencode & %LOCALAPPDATA%/opencode opencode.db)
//   5. Cursor (~/.cursor/projects/**/agent-transcripts)
//   6. Roo Code / Cline (VS Code / Insiders / Cursor / Windsurf / Antigravity / Trae globalStorage tasks)
//   7. Gemini CLI (~/.gemini/tmp/**/chats)
//   8. Qwen Code (~/.qwen/tmp/**/chats & ~/.qwen/projects)
//   9. OpenClaw (~/.openclaw/agents/*/sessions & ~/.openclaw/sessions)
//  10. CodeBuddy CLI (~/.codebuddy/projects & ~/.codebuddy/sessions)
//  11. Kimi Code (~/.kimi/sessions)
//  12. Factory Droid (~/.factory/sessions & ~/.droid/sessions)
//  13. Pi ($PI_CODING_AGENT_DIR/sessions & ~/.pi/agent/sessions)
//  14. Magpie (~/.config/magpie)
// Plus user-configured extraDirs (multiple portable homes / external drive directories).

import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import zlib from "node:zlib";

let DatabaseSync = null;
try {
  const mod = await import("node:sqlite");
  DatabaseSync = mod.DatabaseSync;
} catch {
  DatabaseSync = null;
}

const textDecoder = new TextDecoder("utf-8", { fatal: false });
const ZSTD_MAGIC = Buffer.from([0x28, 0xb5, 0x2f, 0xfd]);
const SKILL_PATH_RE = /(?:skills|[\\/])([A-Za-z0-9_.-]+)[\\/]SKILL\.md\b/i;

export const MAX_TEXT_LOG_BYTES = 24 * 1024 * 1024;
export const MAX_JSON_FILE_BYTES = 16 * 1024 * 1024;
export const MAX_ZSTD_FILE_BYTES = 16 * 1024 * 1024;
const CACHE_SCHEMA_VERSION = 7;
const PARSE_TRANSIENT_ERR = Symbol("PARSE_TRANSIENT_ERR");
const TRANSIENT_FS_CODES = new Set(["EBUSY", "EPERM", "EACCES", "EAGAIN", "EMFILE", "ENFILE"]);

function isTransientFsOrSqliteError(err) {
  if (!err) return false;
  const code = String(err.code || "");
  if (code === "ERR_SQLITE_ERROR" || TRANSIENT_FS_CODES.has(code)) return true;
  const msg = String(err.errstr || err.message || err);
  return /SQLITE_BUSY|SQLITE_LOCKED|SQLITE_IOERR|database is locked|busy|EBUSY|EPERM|EACCES/i.test(msg);
}

export function readTextFileBounded(filePath, maxBytes = MAX_TEXT_LOG_BYTES) {
  let fd = -1;
  try {
    const st = fs.statSync(filePath);
    if (st.size <= 0) return "";
    if (st.size <= maxBytes) {
      return fs.readFileSync(filePath, "utf8");
    }
    fd = fs.openSync(filePath, "r");
    const headLen = Math.floor(maxBytes * 0.25);
    const tailLen = maxBytes - headLen;
    const headBuf = Buffer.allocUnsafe(headLen);
    const headRead = fs.readSync(fd, headBuf, 0, headLen, 0);
    const tailBuf = Buffer.allocUnsafe(tailLen);
    const tailPos = Math.max(headRead, st.size - tailLen);
    const tailRead = fs.readSync(fd, tailBuf, 0, tailLen, tailPos);
    fs.closeSync(fd);
    fd = -1;

    let headStr = headBuf.subarray(0, headRead).toString("utf8");
    const lastNl = headStr.lastIndexOf("\n");
    if (lastNl >= 0) headStr = headStr.slice(0, lastNl);

    let tailStr = tailBuf.subarray(0, tailRead).toString("utf8");
    const firstNl = tailStr.indexOf("\n");
    if (firstNl >= 0) tailStr = tailStr.slice(firstNl + 1);

    return `${headStr}\n${tailStr}`;
  } catch (err) {
    if (fd >= 0) {
      try {
        fs.closeSync(fd);
      } catch {}
    }
    throw err;
  }
}

export const CLIENT_CATALOG = [
  { id: "antigravity", label: "Antigravity", short: "AG" },
  { id: "claude", label: "Claude Code", short: "Claude" },
  { id: "codex", label: "Codex", short: "Codex" },
  { id: "opencode", label: "OpenCode", short: "OpenCode" },
  { id: "cursor", label: "Cursor", short: "Cursor" },
  { id: "roo-code", label: "Roo Code / Cline", short: "Roo/Cline" },
  { id: "gemini", label: "Gemini CLI", short: "Gemini" },
  { id: "qwen", label: "Qwen Code", short: "Qwen" },
  { id: "openclaw", label: "OpenClaw", short: "OpenClaw" },
  { id: "codebuddy", label: "CodeBuddy", short: "CodeBuddy" },
  { id: "kimi", label: "Kimi Code", short: "Kimi" },
  { id: "droid", label: "Factory Droid", short: "Droid" },
  { id: "pi", label: "Pi", short: "Pi" },
  { id: "magpie", label: "Magpie", short: "Magpie" },
];

// --- Standard List Pricing (USD per 1M tokens) for API-equivalent cost estimation ---
export function resolveStandardRate(modelRaw = "") {
  const s = String(modelRaw || "").trim().toLowerCase();
  if (s.includes("opus-5") || s.includes("opus 5")) return { in: 4.0, cache: 0.2, out: 20.0 };
  if (s.includes("opus")) return { in: 5.0, cache: 0.5, out: 25.0 };
  if (s.includes("sonnet-5") || s.includes("sonnet 5") || s.includes("fable")) return { in: 2.0, cache: 0.1, out: 10.0 };
  if (s.includes("sonnet")) return { in: 3.0, cache: 0.3, out: 15.0 };
  if (s.includes("haiku")) return { in: 0.8, cache: 0.08, out: 4.0 };
  if (s.includes("gpt-6.3") || s.includes("o3") || s.includes("gpt-5")) return { in: 2.5, cache: 0.25, out: 10.0 };
  if (s.includes("gpt-6") || s.includes("gpt-4o") || s.includes("codex")) return { in: 2.0, cache: 0.2, out: 8.0 };
  if (s.includes("deepseek")) return { in: 0.28, cache: 0.028, out: 0.42 };
  if (s.includes("kimi") || s.includes("glm") || s.includes("minimax")) return { in: 0.6, cache: 0.06, out: 2.4 };
  if (s.includes("carbon") || s.includes("argon")) return { in: 4.0, cache: 0.2, out: 20.0 };
  if (s.includes("neon")) return { in: 3.0, cache: 0.15, out: 15.0 };
  if (s.includes("hydrogen")) return { in: 1.5, cache: 0.075, out: 7.5 };
  if (s.includes("flash")) return { in: 0.3, cache: 0.03, out: 2.5 };
  return { in: 2.0, cache: 0.2, out: 10.0 };
}

function calcCostUsd(inTok, cacheRead, outTok, model = "") {
  const r = resolveStandardRate(model);
  return (Math.max(0, inTok) / 1e6) * r.in + (Math.max(0, cacheRead) / 1e6) * r.cache + (Math.max(0, outTok) / 1e6) * r.out;
}

// --- Minimal Protobuf Reader (for Antigravity SQLite gen_metadata) ---
function readVarint(buf, pos) {
  let lo = 0;
  let hi = 0;
  let shift = 0;
  let i = pos;
  while (i < buf.length && shift < 64) {
    const b = buf[i++];
    if (shift < 28) lo |= (b & 0x7f) << shift;
    else if (shift === 28) {
      lo |= (b & 0x0f) << 28;
      hi |= (b & 0x7f) >> 4;
    } else hi |= (b & 0x7f) << (shift - 32);
    if ((b & 0x80) === 0) return { val: (lo >>> 0) + hi * 4294967296, next: i };
    shift += 7;
  }
  return null;
}

function parseProtoAll(rawBuf) {
  const out = [];
  if (!rawBuf || !rawBuf.length) return out;
  const view = rawBuf instanceof Uint8Array ? rawBuf : new Uint8Array(rawBuf);
  let i = 0;
  while (i < view.length) {
    const tag = readVarint(view, i);
    if (!tag || tag.val === 0) break;
    i = tag.next;
    const f = Math.floor(tag.val / 8);
    const w = tag.val & 7;
    if (w === 0) {
      const v = readVarint(view, i);
      if (!v) break;
      i = v.next;
      out.push({ f, w, v: v.val });
    } else if (w === 1) {
      if (i + 8 > view.length) break;
      out.push({ f, w, buf: view.subarray(i, i + 8) });
      i += 8;
    } else if (w === 2) {
      const len = readVarint(view, i);
      if (!len) break;
      i = len.next;
      const end = i + len.val;
      if (end > view.length) break;
      out.push({ f, w, buf: view.subarray(i, end) });
      i = end;
    } else if (w === 5) {
      if (i + 4 > view.length) break;
      out.push({ f, w, buf: view.subarray(i, i + 4) });
      i += 4;
    } else break;
  }
  return out;
}

const getField = (fields, n) => fields.find((x) => x.f === n);
const fieldToStr = (fld) => (fld?.buf ? textDecoder.decode(fld.buf) : "");

// --- Zstandard Multi-Frame Decompressor (Node >= 22.15 built-in zstd) ---
export function decompressZstdMultiFrame(buf, maxOutputBytes = MAX_TEXT_LOG_BYTES) {
  if (!buf || !buf.length || typeof zlib.zstdDecompressSync !== "function") return "";
  const offsets = [];
  let idx = 0;
  while (idx < buf.length) {
    const found = buf.indexOf(ZSTD_MAGIC, idx);
    if (found === -1) break;
    offsets.push(found);
    idx = found + 4;
  }
  if (offsets.length <= 1) {
    try {
      return zlib.zstdDecompressSync(buf, { maxOutputLength: maxOutputBytes }).toString("utf8");
    } catch {
      return "";
    }
  }
  const parts = [];
  let remaining = maxOutputBytes;
  for (let i = 0; i < offsets.length; i++) {
    if (remaining <= 0) break;
    const slice = buf.subarray(offsets[i], i + 1 < offsets.length ? offsets[i + 1] : buf.length);
    try {
      const outBuf = zlib.zstdDecompressSync(slice, { maxOutputLength: remaining });
      remaining -= outBuf.byteLength;
      parts.push(outBuf.toString("utf8"));
    } catch {}
  }
  return parts.join("");
}

// --- Command & Skill Extraction Helpers ---
const SHELL_WRAPPERS = new Set(["sudo", "env", "nohup", "time", "cmd", "cmd.exe", "/c", "/d", "/s", "-c", "-command", "-noprofile"]);
const DIR_HOP_CMDS = new Set(["cd", "set-location", "sl", "push-location", "pushd", "pop-location", "popd", "chcp", "clear"]);
const PIPED_INTERPRETERS = new Set(["node", "nodejs", "python", "python3", "py", "deno", "bun", "pwsh", "powershell", "ruby", "perl", "bash", "sh", "zsh"]);

function normalizeEscapedNewlines(rawStr) {
  if (!rawStr || typeof rawStr !== "string") return "";
  if (!rawStr.includes("\\n")) return rawStr;
  const placeholders = [];
  const masked = rawStr.replace(/(?:[A-Za-z]:|\.\.?)(?:\\[A-Za-z0-9_.~-]+)+/g, (m) => {
    const idx = placeholders.push(m) - 1;
    return `\u0000WINPATH_${idx}\u0000`;
  });
  const unescaped = masked.replace(/\\r\\n/g, "\n").replace(/\\n/g, "\n");
  return unescaped.replace(/\u0000WINPATH_(\d+)\u0000/g, (_, i) => placeholders[Number(i)] || "");
}

export function extractCommandExecutable(cmdStr) {
  if (!cmdStr || typeof cmdStr !== "string") return "";
  let normalized = normalizeEscapedNewlines(cmdStr);
  if (normalized.includes("@'") || normalized.includes('@"')) {
    normalized = normalized.replace(/@(['"])[\s\S]*?\1@/g, " ");
    normalized = normalized.replace(/(^|[;\r\n=][ \t]*)@['"][\s\S]*$/, "$1");
  }

  // Prefer real script interpreter after a pipe (`| node`, `| python`, etc.)
  const pipeRe = /\|\s*(?:sudo\s+|env\s+)*['"]?([^\s|;&'"]+)/g;
  let pm;
  while ((pm = pipeRe.exec(normalized)) !== null) {
    const candBase = path.basename(pm[1].replace(/\\/g, "/")).replace(/\.(?:exe|cmd|bat|ps1)$/i, "");
    if (candBase && PIPED_INTERPRETERS.has(candBase.toLowerCase())) {
      return candBase;
    }
  }

  const lines = normalized
    .split(/\r?\n|;|\|\||&&/)
    .map((x) => x.trim())
    .filter(
      (x) =>
        x &&
        !x.startsWith("#") &&
        !x.startsWith("@'") &&
        !x.startsWith('@"') &&
        x !== "'@" &&
        x !== '"@' &&
        !/^\$[A-Za-z0-9_]+\s*=/.test(x) &&
        !/^[A-Za-z_][A-Za-z0-9_]*=/.test(x)
    );
  if (lines.length === 0) return "";
  let fallback = "";
  for (const seg of lines) {
    const tokens = seg.split(/\s+/);
    for (let raw of tokens) {
      if (raw.startsWith("@'") || raw.startsWith('@"') || raw === "'@" || raw === '"@' || raw === "|") continue;
      raw = raw.replace(/^['"&|]+|['";]+$/g, "");
      if (!raw || raw.startsWith("-")) continue;
      const base = path.basename(raw.replace(/\\/g, "/")).replace(/\.(?:exe|cmd|bat|ps1)$/i, "");
      if (!base || SHELL_WRAPPERS.has(base.toLowerCase())) continue;
      if (/^[A-Za-z0-9_.-]{1,36}$/.test(base)) {
        if (!fallback) fallback = base;
        if (!DIR_HOP_CMDS.has(base.toLowerCase())) return base;
        break;
      }
    }
  }
  return fallback;
}

export function extractSkillFromText(str) {
  if (!str || typeof str !== "string") return "";
  const m = SKILL_PATH_RE.exec(str);
  return m ? m[1] : "";
}

function decodeWorkspaceUriToPath(rawUri) {
  let s = String(rawUri || "").trim();
  if (!s) return "";
  if (s.startsWith("[")) {
    try {
      const arr = JSON.parse(s);
      if (Array.isArray(arr) && arr.length > 0) s = String(arr[0] || "").trim();
    } catch {}
  }
  if (s.startsWith("file://")) {
    s = s.slice(7);
    try {
      s = decodeURIComponent(s);
    } catch {}
  }
  s = s.replace(/\\/g, "/");
  if (/^\/[A-Za-z]:\//.test(s)) s = s.slice(1);
  s = s.replace(/\/{2,}/g, "/");
  if (s.length > 1 && !/^[A-Za-z]:\/$/.test(s)) s = s.replace(/\/+$/, "");
  return s;
}

function normalizeProjectInfo(cwdRaw) {
  const decoded = decodeWorkspaceUriToPath(cwdRaw);
  if (!decoded || decoded === "/" || decoded === ".") return { name: "未分组", dir: "" };
  if (/^(?:\/private)?\/tmp(?:\/|$)|^\/var\/folders(?:\/|$)|^[a-z]:\/users\/[^/]+\/appdata\/local\/temp(?:\/|$)/i.test(decoded)) {
    return { name: "临时目录", dir: decoded };
  }
  const parts = decoded.split("/").filter(Boolean);
  const name = parts[parts.length - 1] || decoded;
  const nativeDir = process.platform === "win32" && /^[A-Za-z]:\//.test(decoded) ? decoded.replace(/\//g, "\\") : decoded;
  return { name, dir: nativeDir };
}

function toLocalDateKey(ms) {
  const d = new Date(ms > 1e11 ? ms : ms * 1000);
  if (Number.isNaN(d.getTime())) return "1970-01-01";
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

export function redactSensitiveText(input) {
  const s = String(input || "");
  if (!s) return "";
  return s
    .replace(/-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)/g, "[REDACTED]")
    .replace(/\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b/g, "[REDACTED]")
    .replace(/\b(?:sk|rk|pk|ak|pak|uak)[-_][A-Za-z0-9._-]{6,}\b/gi, "[REDACTED]")
    .replace(/\b(Bearer|Basic)\s+[A-Za-z0-9._~+/=-]{6,}/gi, "$1 [REDACTED]")
    .replace(
      /\b(?:AIza[0-9A-Za-z_-]{20,}|(?:AKIA|ASIA)[0-9A-Z]{12,}|gh[pousr]_[A-Za-z0-9_]{16,}|github_pat_[A-Za-z0-9_]{16,}|glpat-[A-Za-z0-9_-]{12,}|npm_[A-Za-z0-9]{16,}|hf_[A-Za-z0-9]{16,}|xox[baprs]-[A-Za-z0-9-]{10,})\b/g,
      "[REDACTED]"
    )
    .replace(/\b([a-z][a-z0-9+.-]*:\/\/[^/\s"'@\\:]*:)[^@\s"'/\\]+(@)/gi, "$1[REDACTED]$2")
    .replace(
      /\b([A-Za-z0-9_.-]*(?:api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|id[_-]?token|session[_-]?token|client[_-]?secret|private[_-]?key|secret[_-]?key|password|passwd|pwd|cookie|authorization|[A-Za-z0-9_-]+[_-]token|[A-Za-z0-9_-]+[_-]secret)(?:['"\\]*)\s*[:=]\s*(?:['"\\]*))([^\s'",;<>}\]\\]{4,})/gi,
      (full, prefix, val) => {
        if (/^(?:\d+(?:\.\d+)?|true|false|null|none|undefined|\[REDACTED[A-Z_]*\])$/i.test(val)) return full;
        return `${prefix}[REDACTED]`;
      }
    )
    .replace(
      /\b((?:secret|token)(?:['"\\]*)\s*[:=]\s*(?:['"\\]*))([^\s'",;<>}\]\\]{6,})/gi,
      (full, prefix, val) => {
        if (/^(?:\d+(?:\.\d+)?|true|false|null|none|undefined|\[REDACTED[A-Z_]*\])$/i.test(val)) return full;
        return `${prefix}[REDACTED]`;
      }
    );
}

function cleanSnippet(s, maxLen = 110) {
  const cleaned = redactSensitiveText(
    String(s || "")
      .replace(/<USER_REQUEST>|<\/USER_REQUEST>|<ADDITIONAL_METADATA>[\s\S]*$/gi, "")
      .replace(/\s+/g, " ")
      .trim()
  );
  if (!cleaned) return "";
  return cleaned.length > maxLen ? cleaned.slice(0, maxLen) + "…" : cleaned;
}

function emptyBreakdown() {
  return {
    systemPrompt: 0,
    injectedContext: 0,
    skillInject: 0,
    toolDefs: 0,
    userMsg: 0,
    toolCall: 0,
    thinking: 0,
    response: 0,
    unattributed: 0,
  };
}

function emptyTiming() {
  return {
    waitMs: 0,
    thinkMs: 0,
    replyMs: 0,
    toolArgMs: 0,
    toolExecMs: 0,
    overheadMs: 0,
  };
}

function finalizeTokenBreakdown(rec) {
  const totalIn = rec.inputTokens + rec.cacheReadTokens + rec.cacheWriteTokens;
  const totalOut = rec.outputTokens;
  const b = rec.tokenBreakdown;
  const knownOut = b.thinking + b.response + b.toolCallOut;
  if (b.thinking === 0 && rec.thinkingTokens > 0) b.thinking = rec.thinkingTokens;
  if (totalOut > b.thinking) {
    const remOut = totalOut - b.thinking;
    const toolRatio = rec.toolCallsCount > 0 ? Math.min(0.45, (rec.toolCallsCount * 120) / Math.max(1, remOut + rec.toolCallsCount * 120)) : 0;
    b.toolArgs = Math.round(remOut * toolRatio);
    b.response = Math.max(0, remOut - b.toolArgs);
  }
  const explicitIn = b.systemPrompt + b.toolDefs + b.skillInject + b.injectedContext + b.userMsg + b.toolCall;
  if (explicitIn === 0 && totalIn > 0) {
    const hasTools = Object.keys(rec.tools).length > 0;
    const hasSkills = Object.keys(rec.skills).length > 0;
    const sysRatio = 0.06;
    const toolDefRatio = hasTools ? 0.08 : 0.02;
    const skillRatio = hasSkills ? 0.025 : 0;
    const injRatio = 0.04;
    const userRatio = rec.toolCallsCount > 0 ? 0.05 : 0.65;
    const toolCallRatio = Math.max(0, 1 - sysRatio - toolDefRatio - skillRatio - injRatio - userRatio);
    b.systemPrompt = Math.round(totalIn * sysRatio);
    b.toolDefs = Math.round(totalIn * toolDefRatio);
    b.skillInject = Math.round(totalIn * skillRatio);
    b.injectedContext = Math.round(totalIn * injRatio);
    b.userMsg = Math.round(totalIn * userRatio);
    b.toolCall = Math.max(0, totalIn - b.systemPrompt - b.toolDefs - b.skillInject - b.injectedContext - b.userMsg);
  } else if (totalIn > explicitIn) {
    b.toolCall += totalIn - explicitIn;
  }
  delete b.toolCallOut;
  delete b.toolArgs;
  const sumAll = b.systemPrompt + b.injectedContext + b.skillInject + b.toolDefs + b.userMsg + b.toolCall + b.thinking + b.response;
  const grand = totalIn + totalOut;
  b.unattributed = Math.max(0, grand - sumAll);
  if (rec.title) rec.title = redactSensitiveText(rec.title);
  if (rec.lastMessage) rec.lastMessage = redactSensitiveText(rec.lastMessage);
}

function createEmptySessionRecord(client, id) {
  return {
    id,
    client,
    title: "",
    lastMessage: "",
    cwd: "",
    project: "未分组",
    archived: false,
    createdAtMs: 0,
    updatedAtMs: 0,
    turns: 0,
    modelCalls: 0,
    toolCallsCount: 0,
    inputTokens: 0,
    cacheReadTokens: 0,
    cacheWriteTokens: 0,
    outputTokens: 0,
    thinkingTokens: 0,
    totalTokens: 0,
    peakContextTokens: 0,
    costUsd: 0,
    priced: true,
    primaryModel: "",
    decodeTokens: 0,
    decodeMs: 0,
    tokenBreakdown: { ...emptyBreakdown(), toolCallOut: 0, toolArgs: 0 },
    timingMs: emptyTiming(),
    tools: {},
    commands: {},
    skills: {},
    daily: {}, // YYYY-MM-DD -> { tokens, costUsd, calls }
  };
}

function addDaily(rec, tsMs, tokens, costUsd, calls = 1) {
  const dk = toLocalDateKey(tsMs || rec.updatedAtMs || Date.now());
  if (!rec.daily[dk]) rec.daily[dk] = { tokens: 0, costUsd: 0, calls: 0 };
  rec.daily[dk].tokens += tokens;
  rec.daily[dk].costUsd += costUsd;
  rec.daily[dk].calls += calls;
}

function incMap(obj, key, delta = 1) {
  if (!key) return;
  obj[key] = (obj[key] || 0) + delta;
}

// ============================================================================
// 1. Antigravity Parser (SQLite gen_metadata + brain transcript.jsonl)
// ============================================================================
function parseAntigravitySession(dbPath, brainBaseDir, statMtimeMs) {
  if (!DatabaseSync) return null;
  const id = path.basename(dbPath, ".db");
  const rec = createEmptySessionRecord("antigravity", id);
  rec.updatedAtMs = Math.floor(statMtimeMs);
  rec.createdAtMs = rec.updatedAtMs;

  let db = null;
  try {
    db = new DatabaseSync(dbPath, { readOnly: true, timeout: 150 });
    const tables = new Set(
      db
        .prepare("SELECT name FROM sqlite_master WHERE type='table'")
        .all()
        .map((r) => r.name)
    );
    if (!tables.has("gen_metadata")) {
      db.close();
      return null;
    }

    if (tables.has("steps")) {
      const turnRow = db.prepare("SELECT COUNT(*) AS cnt FROM steps WHERE step_type = 14").get();
      rec.turns = turnRow?.cnt || 0;
    }

    if (tables.has("trajectory_metadata_blob")) {
      try {
        const mrow = db.prepare("SELECT data FROM trajectory_metadata_blob LIMIT 1").get();
        if (mrow?.data) {
          const mf = parseProtoAll(mrow.data);
          let wsUri = fieldToStr(getField(mf, 7)).trim();
          if (!wsUri) {
            const wsSub = parseProtoAll(getField(mf, 1)?.buf);
            wsUri = fieldToStr(getField(wsSub, 1)).trim() || fieldToStr(getField(wsSub, 2)).trim();
          }
          if (wsUri) {
            const pInfo = normalizeProjectInfo(wsUri);
            if (pInfo.dir) {
              rec.cwd = pInfo.dir;
              rec.project = pInfo.name;
            }
          }
        }
      } catch {}
    }

    const gmRows = db.prepare("SELECT idx, data FROM gen_metadata ORDER BY idx ASC").all();
    for (const row of gmRows) {
      if (!row?.data) continue;
      const top = parseProtoAll(row.data);
      const chat = parseProtoAll(getField(top, 1)?.buf);
      const usage = parseProtoAll(getField(chat, 4)?.buf);
      if (!usage.length) continue;

      const inTok = getField(usage, 2)?.v || 0;
      const outTok = getField(usage, 3)?.v || 0;
      const cacheRead = getField(usage, 5)?.v || 0;
      const thinkTok = getField(usage, 9)?.v || 0;
      const respTok = getField(usage, 10)?.v || 0;
      const tot = inTok + cacheRead + outTok;
      if (tot <= 0) continue;

      const slug = fieldToStr(getField(chat, 19));
      const label = fieldToStr(getField(chat, 21)) || slug || "gemini-4";
      rec.primaryModel = label;

      const chatStart = parseProtoAll(getField(chat, 9)?.buf);
      const ctxWin = parseProtoAll(getField(chatStart, 10)?.buf);
      const estCtx = getField(ctxWin, 1)?.v || inTok + cacheRead;
      if (estCtx > rec.peakContextTokens) rec.peakContextTokens = estCtx;

      const ttftMap = parseProtoAll(getField(chat, 11)?.buf);
      const streamMap = parseProtoAll(getField(chat, 12)?.buf);
      const ttftMs = ((getField(ttftMap, 1)?.v || 0) + (getField(ttftMap, 2)?.v || 0) / 1e9) * 1000;
      const streamMs = ((getField(streamMap, 1)?.v || 0) + (getField(streamMap, 2)?.v || 0) / 1e9) * 1000;

      rec.modelCalls += 1;
      rec.inputTokens += inTok;
      rec.cacheReadTokens += cacheRead;
      rec.outputTokens += outTok;
      rec.thinkingTokens += thinkTok;
      rec.totalTokens += tot;
      const cUsd = calcCostUsd(inTok, cacheRead, outTok, label);
      rec.costUsd += cUsd;

      rec.timingMs.waitMs += Math.max(0, ttftMs);
      if (streamMs > 0) {
        const thinkRatio = outTok > 0 ? Math.min(0.92, thinkTok / outTok) : 0.35;
        rec.timingMs.thinkMs += streamMs * thinkRatio;
        rec.timingMs.replyMs += streamMs * (1 - thinkRatio);
        rec.decodeMs += streamMs;
        rec.decodeTokens += outTok || respTok;
      }
    }
    db.close();
    db = null;
  } catch {
    try {
      if (db) db.close();
    } catch {}
    return PARSE_TRANSIENT_ERR;
  }

  // Enrich from brain/<id>/.system_generated/logs/transcript.jsonl when present
  const transcriptPath = path.join(brainBaseDir, id, ".system_generated", "logs", "transcript.jsonl");
  try {
    if (fs.existsSync(transcriptPath)) {
      const lines = readTextFileBounded(transcriptPath, MAX_TEXT_LOG_BYTES).split(/\r?\n/);
      let prevStepMs = 0;
      for (const line of lines) {
        if (!line) continue;
        let o;
        try {
          o = JSON.parse(line);
        } catch {
          continue;
        }
        const tsMs = o.created_at ? Date.parse(o.created_at) : 0;
        if (tsMs > 0) {
          if (!rec.createdAtMs || tsMs < rec.createdAtMs) rec.createdAtMs = tsMs;
          if (tsMs > rec.updatedAtMs) rec.updatedAtMs = tsMs;
        }
        if (o.type === "USER_INPUT" && typeof o.content === "string") {
          const mCwd = /Command Working Directory:\s*([^\r\n<]+)/i.exec(o.content) || /Active Workspaces:\s*\r?\n-\s*([^\r\n<]+)/i.exec(o.content);
          if (mCwd && !rec.cwd) {
            rec.cwd = mCwd[1].trim();
            rec.project = normalizeProjectInfo(rec.cwd).name;
          }
          const reqMatch = /<USER_REQUEST>([\s\S]*?)<\/USER_REQUEST>/i.exec(o.content);
          const snippet = cleanSnippet(reqMatch ? reqMatch[1] : o.content);
          if (snippet) {
            if (!rec.title) rec.title = snippet;
            rec.lastMessage = snippet;
          }
        } else if (o.type === "PLANNER_RESPONSE") {
          if (tsMs > 0) {
            const callIn = Number(o.input_tokens) || 0;
            const callCr = Number(o.cache_read_tokens) || 0;
            const callOut = Number(o.output_tokens) || 0;
            if (callIn + callCr + callOut > 0) {
              addDaily(rec, tsMs, callIn + callCr + callOut, calcCostUsd(callIn, callCr, callOut, o.model || rec.primaryModel), 1);
            }
          }
          if (Array.isArray(o.tool_calls)) {
            for (const tc of o.tool_calls) {
              const tName = String(tc?.name || "").trim();
              if (!tName) continue;
              rec.toolCallsCount += 1;
              incMap(rec.tools, tName, 1);
              const argsStr = typeof tc.args === "string" ? tc.args : JSON.stringify(tc.args || {});
              const sk = extractSkillFromText(argsStr);
              if (sk) incMap(rec.skills, sk, 1);
              if (tName === "run_command" || tName.includes("run_checks")) {
                const cmdRaw = tc.args?.CommandLine || tc.args?.command || "";
                const unquoted = normalizeEscapedNewlines(String(cmdRaw).replace(/^"|"$/g, "").replace(/\\"/g, '"'));
                const exe = extractCommandExecutable(unquoted);
                if (exe) incMap(rec.commands, exe, 1);
              }
            }
          }
          prevStepMs = tsMs;
        } else if (o.type === "GENERIC" && prevStepMs > 0 && tsMs >= prevStepMs) {
          const delta = Math.min(180000, tsMs - prevStepMs);
          rec.timingMs.toolExecMs += delta;
          prevStepMs = 0;
        }
      }
    }
  } catch (err) {
    if (isTransientFsOrSqliteError(err)) return PARSE_TRANSIENT_ERR;
  }

  if (rec.totalTokens <= 0 && rec.modelCalls <= 0) return null;
  if (Object.keys(rec.daily).length === 0) {
    addDaily(rec, rec.updatedAtMs, rec.totalTokens, rec.costUsd, Math.max(1, rec.modelCalls));
  }
  if (!rec.title) rec.title = `Antigravity 会话 ${id.slice(0, 8)}`;
  if (!rec.turns) rec.turns = Math.max(1, Math.ceil(rec.modelCalls / 3));
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// 2. Claude Code Parser (~/.claude/projects/<slug>/*.jsonl)
// ============================================================================
function parseClaudeCodeSession(filePath, statMtimeMs) {
  const id = path.basename(filePath, ".jsonl");
  const rec = createEmptySessionRecord("claude", id);
  rec.updatedAtMs = Math.floor(statMtimeMs);
  rec.createdAtMs = rec.updatedAtMs;

  // Check custom-title.json if exists
  try {
    const customTitleFile = path.join(path.dirname(filePath), id, "custom-title.json");
    if (fs.existsSync(customTitleFile) && fs.statSync(customTitleFile).size <= MAX_JSON_FILE_BYTES) {
      const cj = JSON.parse(fs.readFileSync(customTitleFile, "utf8"));
      if (cj?.title) rec.title = cleanSnippet(cj.title);
    }
  } catch {}

  let rawContent = "";
  try {
    rawContent = readTextFileBounded(filePath, MAX_TEXT_LOG_BYTES);
  } catch (err) {
    return isTransientFsOrSqliteError(err) ? PARSE_TRANSIENT_ERR : null;
  }
  const lines = rawContent.split(/\r?\n/);
  const seenMsgIds = new Set();
  let lastEventMs = 0;
  let lastEventKind = "";

  for (const line of lines) {
    if (!line) continue;
    let o;
    try {
      o = JSON.parse(line);
    } catch {
      continue;
    }
    const tsMs = o.timestamp ? Date.parse(o.timestamp) : 0;
    if (tsMs > 0) {
      if (!rec.createdAtMs || tsMs < rec.createdAtMs) rec.createdAtMs = tsMs;
      if (tsMs > rec.updatedAtMs) rec.updatedAtMs = tsMs;
    }
    if (o.cwd && !rec.cwd) {
      rec.cwd = String(o.cwd);
      rec.project = normalizeProjectInfo(rec.cwd).name;
    }

    if (o.type === "user") {
      const content = o.message?.content;
      const isToolResult = Array.isArray(content) && content.some((b) => b?.type === "tool_result");
      if (isToolResult) {
        if (lastEventKind === "tool_use" && lastEventMs > 0 && tsMs > lastEventMs) {
          rec.timingMs.toolExecMs += Math.min(300000, tsMs - lastEventMs);
        }
      } else {
        rec.turns += 1;
        const txt =
          typeof content === "string"
            ? content
            : Array.isArray(content)
              ? content
                  .filter((b) => b?.type === "text")
                  .map((b) => b.text)
                  .join(" ")
              : "";
        const snip = cleanSnippet(txt);
        if (snip) {
          if (!rec.title) rec.title = snip;
          rec.lastMessage = snip;
        }
      }
      lastEventMs = tsMs;
      lastEventKind = isToolResult ? "tool_result" : "user";
    } else if (o.type === "assistant" && o.message) {
      const msg = o.message;
      const msgId = msg.id || "";
      const u = msg.usage;
      const model = String(msg.model || "");
      if (model && model !== "<synthetic>") rec.primaryModel = model;

      if (u && (!msgId || !seenMsgIds.has(msgId))) {
        if (msgId) seenMsgIds.add(msgId);
        const inTok = Number(u.input_tokens) || 0;
        const crTok = Number(u.cache_read_input_tokens) || 0;
        const cwTok = Number(u.cache_creation_input_tokens) || 0;
        const outTok = Number(u.output_tokens) || 0;
        const tot = inTok + crTok + cwTok + outTok;
        if (tot > 0) {
          rec.modelCalls += 1;
          rec.inputTokens += inTok;
          rec.cacheReadTokens += crTok;
          rec.cacheWriteTokens += cwTok;
          rec.outputTokens += outTok;
          rec.totalTokens += tot;
          if (inTok + crTok + cwTok > rec.peakContextTokens) rec.peakContextTokens = inTok + crTok + cwTok;
          const cUsd = calcCostUsd(inTok + cwTok, crTok, outTok, rec.primaryModel);
          rec.costUsd += cUsd;
          addDaily(rec, tsMs || rec.updatedAtMs, tot, cUsd, 1);

          if (lastEventMs > 0 && tsMs > lastEventMs) {
            const elapsed = Math.min(180000, tsMs - lastEventMs);
            rec.timingMs.waitMs += elapsed * 0.35;
            rec.timingMs.thinkMs += elapsed * 0.35;
            rec.timingMs.replyMs += elapsed * 0.3;
            rec.decodeMs += elapsed * 0.65;
            rec.decodeTokens += outTok;
          }
        }
      }

      let hasToolUse = false;
      if (Array.isArray(msg.content)) {
        for (const blk of msg.content) {
          if (blk?.type === "thinking" && typeof blk.thinking === "string" && blk.thinking.length > 0) {
            rec.thinkingTokens += Math.round(blk.thinking.length / 3.5);
          } else if (blk?.type === "text" && typeof blk.text === "string") {
            const snip = cleanSnippet(blk.text);
            if (snip) rec.lastMessage = snip;
          } else if (blk?.type === "tool_use") {
            hasToolUse = true;
            const tName = String(blk.name || "tool");
            rec.toolCallsCount += 1;
            incMap(rec.tools, tName, 1);
            const inpStr = JSON.stringify(blk.input || {});
            const sk = extractSkillFromText(inpStr) || (tName === "Skill" ? String(blk.input?.skill || "") : "");
            if (sk) incMap(rec.skills, sk, 1);
            if (/^(?:Bash|bash|execute_command|run_command)$/i.test(tName)) {
              const exe = extractCommandExecutable(blk.input?.command || blk.input?.cmd || "");
              if (exe) incMap(rec.commands, exe, 1);
            }
          }
        }
      }
      lastEventMs = tsMs;
      lastEventKind = hasToolUse ? "tool_use" : "assistant";
    }
  }

  if (rec.totalTokens <= 0 && rec.toolCallsCount <= 0) return null;
  if (!rec.title) rec.title = `Claude 会话 ${id.slice(0, 8)}`;
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// 3. Codex Parser ($CODEX_HOME/sessions & $CODEX_HOME/archived_sessions)
// ============================================================================
function parseCodexSession(filePath, statMtimeMs, isArchived = false) {
  const isZst = filePath.endsWith(".zst") || filePath.endsWith(".zstd");
  const baseName = path.basename(filePath).replace(/\.jsonl(?:\.zstd?)?$/i, "");
  const rec = createEmptySessionRecord("codex", baseName);
  rec.archived = Boolean(isArchived);
  rec.updatedAtMs = Math.floor(statMtimeMs);
  rec.createdAtMs = rec.updatedAtMs;

  let rawText = "";
  try {
    if (isZst) {
      const st = fs.statSync(filePath);
      if (st.size <= 0 || st.size > MAX_ZSTD_FILE_BYTES) return null;
      rawText = decompressZstdMultiFrame(fs.readFileSync(filePath), MAX_TEXT_LOG_BYTES);
    } else {
      rawText = readTextFileBounded(filePath, MAX_TEXT_LOG_BYTES);
    }
  } catch (err) {
    return isTransientFsOrSqliteError(err) ? PARSE_TRANSIENT_ERR : null;
  }
  if (!rawText) return null;

  const lines = rawText.split(/\r?\n/);
  let maxCumulative = null;
  let lastCallMs = 0;
  let prevTotalTokens = 0;

  for (const line of lines) {
    if (!line) continue;
    let o;
    try {
      o = JSON.parse(line);
    } catch {
      continue;
    }
    const tsMs = o.timestamp ? Date.parse(o.timestamp) : 0;
    if (tsMs > 0) {
      if (!rec.createdAtMs || tsMs < rec.createdAtMs) rec.createdAtMs = tsMs;
      if (tsMs > rec.updatedAtMs) rec.updatedAtMs = tsMs;
    }

    const p = o.payload || {};
    if (o.type === "session_meta") {
      if (p.id || p.session_id) rec.id = String(p.id || p.session_id);
      if (p.cwd && !rec.cwd) {
        rec.cwd = String(p.cwd);
        rec.project = normalizeProjectInfo(rec.cwd).name;
      }
      if (p.model) rec.primaryModel = String(p.model);
    } else if (o.type === "turn_context") {
      rec.turns += 1;
      if (p.cwd && !rec.cwd) {
        rec.cwd = String(p.cwd);
        rec.project = normalizeProjectInfo(rec.cwd).name;
      }
      if (p.model) rec.primaryModel = String(p.model);
    } else if (o.type === "event_msg" && p.type === "token_count" && p.info?.total_token_usage) {
      const tu = p.info.total_token_usage;
      const tot = Number(tu.total_tokens) || 0;
      if (tot >= prevTotalTokens) {
        const deltaTot = tot - prevTotalTokens;
        prevTotalTokens = tot;
        maxCumulative = tu;
        rec.modelCalls += 1;
        const lastUsage = p.info.last_token_usage;
        if (lastUsage) {
          const lIn = Math.max(0, (Number(lastUsage.input_tokens) || 0) - (Number(lastUsage.cached_input_tokens) || 0));
          const lCr = Number(lastUsage.cached_input_tokens) || 0;
          const lOut = Number(lastUsage.output_tokens) || 0;
          if (lIn + lCr > rec.peakContextTokens) rec.peakContextTokens = lIn + lCr;
          addDaily(rec, tsMs || rec.updatedAtMs, lIn + lCr + lOut, calcCostUsd(lIn, lCr, lOut, rec.primaryModel || "gpt-6.1-sol"), 1);
        } else if (deltaTot > 0) {
          addDaily(rec, tsMs || rec.updatedAtMs, deltaTot, calcCostUsd(deltaTot * 0.2, deltaTot * 0.7, deltaTot * 0.1, rec.primaryModel || "gpt-6.1-sol"), 1);
        }
      }
    } else if (o.type === "response_item") {
      if (p.type === "message" && p.role === "user" && Array.isArray(p.content)) {
        const txt = p.content
          .filter((c) => c?.type === "input_text" || c?.type === "text")
          .map((c) => c.text)
          .join(" ");
        if (txt && !txt.includes("# AGENTS.md") && !txt.includes("<environment_context>")) {
          const snip = cleanSnippet(txt);
          if (snip) {
            if (!rec.title) rec.title = snip;
            rec.lastMessage = snip;
          }
        }
      } else if (p.type === "function_call") {
        const fnName = String(p.name || "tool");
        rec.toolCallsCount += 1;
        incMap(rec.tools, fnName, 1);
        lastCallMs = tsMs;
        const argStr = typeof p.arguments === "string" ? p.arguments : JSON.stringify(p.arguments || {});
        const sk = extractSkillFromText(argStr);
        if (sk) incMap(rec.skills, sk, 1);
        if (fnName === "exec_command" || fnName === "shell" || fnName === "container.exec") {
          try {
            const parsedArgs = typeof p.arguments === "string" ? JSON.parse(p.arguments) : p.arguments;
            const cmdRaw = Array.isArray(parsedArgs?.cmd) ? parsedArgs.cmd.join(" ") : parsedArgs?.cmd || parsedArgs?.command || "";
            const exe = extractCommandExecutable(cmdRaw);
            if (exe) incMap(rec.commands, exe, 1);
          } catch {}
        }
      } else if (p.type === "function_call_output" && lastCallMs > 0 && tsMs >= lastCallMs) {
        rec.timingMs.toolExecMs += Math.min(180000, tsMs - lastCallMs);
        lastCallMs = 0;
      }
    }
  }

  if (maxCumulative) {
    const rawIn = Number(maxCumulative.input_tokens) || 0;
    const cached = Number(maxCumulative.cached_input_tokens) || 0;
    const uncachedIn = Math.max(0, rawIn - cached);
    const cw = Number(maxCumulative.cache_write_input_tokens) || 0;
    const out = Number(maxCumulative.output_tokens) || 0;
    const reason = Number(maxCumulative.reasoning_output_tokens) || 0;
    rec.inputTokens = uncachedIn;
    rec.cacheReadTokens = cached;
    rec.cacheWriteTokens = cw;
    rec.outputTokens = out;
    rec.thinkingTokens = reason;
    rec.totalTokens = uncachedIn + cached + cw + out;
    rec.costUsd = calcCostUsd(uncachedIn + cw, cached, out, rec.primaryModel || "gpt-6.1-sol");
    const activeSpan = Math.max(0, Math.min(7200000, rec.updatedAtMs - rec.createdAtMs - rec.timingMs.toolExecMs));
    rec.timingMs.waitMs = activeSpan * 0.3;
    rec.timingMs.thinkMs = activeSpan * 0.45;
    rec.timingMs.replyMs = activeSpan * 0.25;
    rec.decodeMs = Math.max(1000, activeSpan * 0.7);
    rec.decodeTokens = out;
  }

  if (rec.totalTokens <= 0 && rec.toolCallsCount <= 0) return null;
  if (!rec.primaryModel) rec.primaryModel = "gpt-6.1-sol";
  if (!rec.title) rec.title = `Codex 会话 ${rec.id.slice(0, 8)}`;
  if (!rec.turns) rec.turns = Math.max(1, Math.ceil(rec.modelCalls / 3));
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// 4. DSH Parser (~/.dsh/storages/session_projcache/sessions/*.json + .zstd)
// ============================================================================
function parseDSHSessionFromProjCache(jsonPath, dshRoot, statMtimeMs) {
  let j;
  try {
    const st = fs.statSync(jsonPath);
    if (st.size <= 0 || st.size > MAX_JSON_FILE_BYTES) return null;
    j = JSON.parse(fs.readFileSync(jsonPath, "utf8"));
  } catch (err) {
    return isTransientFsOrSqliteError(err) ? PARSE_TRANSIENT_ERR : null;
  }
  const rows = j?.record?.rows;
  const ident = j?.record?.identity;
  if (!rows) return null;

  const id = path.basename(jsonPath, ".json");
  const rec = createEmptySessionRecord("dsh", id);
  rec.createdAtMs = Number(ident?.createdAt) || Math.floor(statMtimeMs);
  rec.updatedAtMs = Number(rows.timeContext?.val?.lastMessageTime) || Math.floor(statMtimeMs);
  rec.cwd = String(rows.workingDirectory?.val || ident?.cwd || "");
  rec.project = normalizeProjectInfo(rec.cwd).name;
  rec.title = cleanSnippet(rows.title?.val || rows.titleInput?.val?.first?.text || `DSH 会话 ${id.slice(0, 8)}`);

  const turnsArr = rows.turnOutline?.val?.turns;
  if (Array.isArray(turnsArr) && turnsArr.length > 0) {
    const lastT = turnsArr[turnsArr.length - 1];
    rec.lastMessage = cleanSnippet(lastT?.response || lastT?.prompt || "");
  }

  const msel = rows.modelSelection?.val?.lastUsed;
  rec.primaryModel = String(msel?.model || "deepseek-chat");

  const tu = rows.tokenUsage?.val?.totals || {};
  rec.inputTokens = Number(tu.uncachedInputTokens) || 0;
  rec.cacheReadTokens = Number(tu.cacheReadTokens) || 0;
  rec.cacheWriteTokens = Number(tu.cacheWriteTokens) || 0;
  rec.outputTokens = Number(tu.outputTokens) || 0;
  rec.totalTokens = rec.inputTokens + rec.cacheReadTokens + rec.cacheWriteTokens + rec.outputTokens;
  rec.peakContextTokens = Number(rows.contextPressure?.val?.pressureTokens || rows.contextPressure?.val?.surfaceTokens) || 0;

  const cb = rows.contextBreakdown?.val?.breakdown;
  if (cb) {
    rec.tokenBreakdown.systemPrompt = Number(cb.systemTokens) || 0;
    rec.tokenBreakdown.toolDefs = Number(cb.toolsTokens) || 0;
    rec.tokenBreakdown.userMsg = Math.round((Number(cb.messageTokens) || 0) * 0.25);
    rec.tokenBreakdown.toolCall = Math.max(0, (Number(cb.messageTokens) || 0) - rec.tokenBreakdown.userMsg);
  }

  const st = rows.sessionStats?.val || {};
  rec.turns = Number(st.turns) || 1;
  rec.modelCalls = Number(st.steps) || 1;
  const llmMs = Number(st.llmMs) || 0;
  const toolMs = Number(st.toolMs) || 0;
  const ttftMs = Number(st.ttftMs) || 0;
  const decodeMs = Number(st.decodeMs) || Math.max(0, llmMs - ttftMs);
  rec.timingMs.waitMs = ttftMs;
  rec.timingMs.thinkMs = decodeMs * 0.55;
  rec.timingMs.replyMs = decodeMs * 0.45;
  rec.timingMs.toolExecMs = toolMs;
  rec.decodeMs = decodeMs;
  rec.decodeTokens = Number(st.decodeTokens) || rec.outputTokens;

  rec.costUsd = calcCostUsd(rec.inputTokens + rec.cacheWriteTokens, rec.cacheReadTokens, rec.outputTokens, rec.primaryModel);
  addDaily(rec, rec.updatedAtMs, rec.totalTokens, rec.costUsd, rec.modelCalls);

  // Best-effort tool & command scan if matching session.v4.jsonl.zstd exists (< 4MB)
  try {
    const sessBucketsDir = path.join(dshRoot, "sessions");
    if (fs.existsSync(sessBucketsDir)) {
      const strippedId = id.replace(/^session-/, "");
      for (const bName of fs.readdirSync(sessBucketsDir)) {
        for (const candName of [id, strippedId]) {
          const zf = path.join(sessBucketsDir, bName, candName, "session.v4.jsonl.zstd");
          if (fs.existsSync(zf) && fs.statSync(zf).size <= 4 * 1024 * 1024) {
            const plain = decompressZstdMultiFrame(fs.readFileSync(zf));
            for (const line of plain.split(/\r?\n/)) {
              if (!line || (!line.includes("tool") && !line.includes("SKILL.md"))) continue;
              const sk = extractSkillFromText(line);
              if (sk) incMap(rec.skills, sk, 1);
              try {
                const ev = JSON.parse(line);
                const tName = ev?.data?.toolName || ev?.data?.name || ev?.tool;
                if (tName && typeof tName === "string") {
                  rec.toolCallsCount += 1;
                  incMap(rec.tools, tName, 1);
                  const cmd = ev?.data?.input?.command || ev?.data?.args?.command || ev?.data?.command || "";
                  const exe = extractCommandExecutable(cmd);
                  if (exe) incMap(rec.commands, exe, 1);
                }
              } catch {}
            }
            break;
          }
        }
      }
    }
  } catch {}

  if (rec.totalTokens <= 0 && rec.modelCalls <= 0) return null;
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// 5. OpenCode Parser (~/.local/share/opencode/opencode.db)
// ============================================================================
function parseOpenCodeDatabase(dbPath) {
  if (!DatabaseSync || !fs.existsSync(dbPath)) return [];
  const out = [];
  let db = null;
  try {
    db = new DatabaseSync(dbPath, { readOnly: true, timeout: 200 });
    const tables = new Set(
      db
        .prepare("SELECT name FROM sqlite_master WHERE type='table'")
        .all()
        .map((r) => r.name)
    );
    if (!tables.has("session")) {
      db.close();
      return [];
    }
    const sessions = db
      .prepare("SELECT id, directory, title, time_created, time_updated, time_archived FROM session ORDER BY time_updated DESC LIMIT 500")
      .all();
    const bySession = new Map();
    for (const s of sessions) {
      const rec = createEmptySessionRecord("opencode", String(s.id));
      rec.cwd = String(s.directory || "");
      rec.project = normalizeProjectInfo(rec.cwd).name;
      rec.title = cleanSnippet(s.title || `OpenCode 会话 ${String(s.id).slice(0, 8)}`);
      rec.createdAtMs = Number(s.time_created) || Date.now();
      rec.updatedAtMs = Number(s.time_updated) || rec.createdAtMs;
      rec.archived = Boolean(s.time_archived);
      bySession.set(rec.id, rec);
    }

    const msgs = db.prepare("SELECT session_id, time_created, data FROM message").all();
    for (const m of msgs) {
      const rec = bySession.get(String(m.session_id));
      if (!rec || !m.data) continue;
      let d;
      try {
        d = JSON.parse(m.data);
      } catch {
        continue;
      }
      if (d.role === "user") {
        rec.turns += 1;
      } else if (d.role === "assistant") {
        if (d.modelID) rec.primaryModel = String(d.modelID);
        const tok = d.tokens;
        if (tok) {
          const inTok = Number(tok.input) || 0;
          const outTok = Number(tok.output) || 0;
          const reasonTok = Number(tok.reasoning) || 0;
          const crTok = Number(tok.cache?.read) || 0;
          const cwTok = Number(tok.cache?.write) || 0;
          const tot = inTok + crTok + cwTok + outTok;
          if (tot > 0) {
            rec.modelCalls += 1;
            rec.inputTokens += inTok;
            rec.cacheReadTokens += crTok;
            rec.cacheWriteTokens += cwTok;
            rec.outputTokens += outTok;
            rec.thinkingTokens += reasonTok;
            rec.totalTokens += tot;
            if (inTok + crTok > rec.peakContextTokens) rec.peakContextTokens = inTok + crTok;
            const cUsd = Number(d.cost) > 0 ? Number(d.cost) : calcCostUsd(inTok + cwTok, crTok, outTok, rec.primaryModel);
            rec.costUsd += cUsd;
            addDaily(rec, Number(m.time_created) || rec.updatedAtMs, tot, cUsd, 1);
          }
        }
        const durMs = (Number(d.time?.completed) || 0) - (Number(d.time?.created) || 0);
        if (durMs > 0 && durMs < 300000) {
          rec.timingMs.waitMs += durMs * 0.3;
          rec.timingMs.thinkMs += durMs * 0.35;
          rec.timingMs.replyMs += durMs * 0.35;
          rec.decodeMs += durMs * 0.7;
          rec.decodeTokens += Number(d.tokens?.output) || 0;
        }
      }
    }

    const parts = db.prepare("SELECT session_id, data FROM part WHERE data LIKE '%\"tool\"%' OR data LIKE '%SKILL.md%'").all();
    for (const pt of parts) {
      const rec = bySession.get(String(pt.session_id));
      if (!rec || !pt.data) continue;
      const sk = extractSkillFromText(pt.data);
      if (sk) incMap(rec.skills, sk, 1);
      try {
        const d = JSON.parse(pt.data);
        if (d.type === "tool" && d.tool) {
          rec.toolCallsCount += 1;
          incMap(rec.tools, String(d.tool), 1);
          const exe = extractCommandExecutable(d.state?.input?.command || d.state?.input?.cmd || "");
          if (exe) incMap(rec.commands, exe, 1);
        }
      } catch {}
    }

    db.close();
    db = null;
    for (const rec of bySession.values()) {
      if (rec.totalTokens > 0 || rec.toolCallsCount > 0) {
        finalizeTokenBreakdown(rec);
        out.push(rec);
      }
    }
  } catch {
    try {
      if (db) db.close();
    } catch {}
    return PARSE_TRANSIENT_ERR;
  }
  return out;
}

// ============================================================================
// 6. Generic JSON / JSONL Session Parser (Gemini, Qwen, OpenClaw, CodeBuddy, Kimi, Droid, Pi, Cursor)
// ============================================================================
function extractGenericMessageText(content) {
  if (typeof content === "string") return content;
  if (Array.isArray(content)) {
    return content
      .map((b) => {
        if (typeof b === "string") return b;
        if (b && typeof b.text === "string") return b.text;
        if (b && typeof b.content === "string") return b.content;
        return "";
      })
      .filter(Boolean)
      .join(" ");
  }
  if (content && typeof content === "object") {
    if (typeof content.text === "string") return content.text;
    if (typeof content.content === "string") return content.content;
  }
  return "";
}

function parseGenericJsonSession(client, filePath, statMtimeMs) {
  const id = path.basename(filePath).replace(/\.(?:jsonl|json|txt)$/i, "");
  const rec = createEmptySessionRecord(client, id);
  rec.updatedAtMs = Math.floor(statMtimeMs);
  rec.createdAtMs = rec.updatedAtMs;
  let estChars = 0;
  try {
    const isTxtDoc = filePath.endsWith(".txt");
    const isJsonDoc = filePath.endsWith(".json");
    if (isJsonDoc || isTxtDoc) {
      const st = fs.statSync(filePath);
      if (st.size <= 0 || st.size > MAX_JSON_FILE_BYTES) return null;
    }
    const raw = (isJsonDoc || isTxtDoc ? fs.readFileSync(filePath, "utf8") : readTextFileBounded(filePath, MAX_TEXT_LOG_BYTES)).trim();
    if (!raw) return null;

    if (isTxtDoc) {
      const lines = raw.split(/\r?\n/);
      for (const l of lines) {
        const s = l.trim();
        if (!s) continue;
        estChars += s.length;
        if (/^(?:user|human)\s*[:>]/i.test(s)) {
          rec.turns += 1;
          const snip = cleanSnippet(s.replace(/^(?:user|human)\s*[:>]\s*/i, ""));
          if (snip && !rec.title) rec.title = snip;
        }
      }
      if (estChars <= 0) return null;
      const estIn = Math.max(1, Math.round(estChars * 0.25));
      const estOut = Math.max(1, Math.round(estChars * 0.1));
      rec.modelCalls = Math.max(1, rec.turns);
      rec.inputTokens = estIn;
      rec.outputTokens = estOut;
      rec.totalTokens = estIn + estOut;
      rec.primaryModel = client;
      const cUsd = calcCostUsd(estIn, 0, estOut, rec.primaryModel);
      rec.costUsd = cUsd;
      addDaily(rec, rec.updatedAtMs, rec.totalTokens, cUsd, rec.modelCalls);
      if (!rec.title) rec.title = `${client} 会话 ${id.slice(0, 8)}`;
      finalizeTokenBreakdown(rec);
      return rec;
    }

    const items = isJsonDoc
      ? (() => {
          const j = JSON.parse(raw);
          const dirVal = j.cwd || j.workspace || j.projectPath || j.workingDirectory;
          if (dirVal) {
            rec.cwd = String(dirVal);
            rec.project = normalizeProjectInfo(rec.cwd).name;
          }
          if (j.title && !rec.title) rec.title = cleanSnippet(String(j.title));
          return Array.isArray(j.messages)
            ? j.messages
            : Array.isArray(j.history)
              ? j.history
              : Array.isArray(j.turns)
                ? j.turns
                : Array.isArray(j)
                  ? j
                  : [j];
        })()
      : raw
          .split(/\r?\n/)
          .filter(Boolean)
          .map((l) => {
            try {
              return JSON.parse(l);
            } catch {
              return null;
            }
          })
          .filter(Boolean);

    for (const it of items) {
      if (!it || typeof it !== "object") continue;
      const dirVal = it.cwd || it.workspace || it.projectPath || it.workingDirectory || it.meta?.cwd;
      if (dirVal && !rec.cwd) {
        rec.cwd = String(dirVal);
        rec.project = normalizeProjectInfo(rec.cwd).name;
      }
      const tsVal = it.timestamp || it.createdAt || it.created_at || it.ts;
      if (tsVal) {
        const parsedTs = typeof tsVal === "number" ? (tsVal > 1e12 ? tsVal : tsVal * 1000) : Date.parse(String(tsVal));
        if (Number.isFinite(parsedTs) && parsedTs > 0) {
          if (parsedTs < rec.createdAtMs) rec.createdAtMs = Math.floor(parsedTs);
          if (parsedTs > rec.updatedAtMs) rec.updatedAtMs = Math.floor(parsedTs);
        }
      }
      const role = String(it.role || it.type || it.message?.role || "").toLowerCase();
      const msgContent = it.content ?? it.message?.content ?? it.text ?? it.prompt ?? "";
      const txt = extractGenericMessageText(msgContent);
      if (txt) estChars += txt.length;
      if (role === "user" || role === "human") {
        rec.turns += 1;
        const snip = cleanSnippet(txt);
        if (snip && !rec.title) rec.title = snip;
        const skillHit = extractSkillFromText(txt);
        if (skillHit) incMap(rec.skills, skillHit, 1);
      } else if (role === "assistant" || role === "model") {
        const snip = cleanSnippet(txt);
        if (snip) rec.lastMessage = snip;
      }

      const tcList = it.toolCalls || it.tool_calls || it.message?.tool_calls;
      if (Array.isArray(tcList)) {
        for (const tc of tcList) {
          const tn = String(tc?.name || tc?.function?.name || "").trim();
          if (tn) {
            rec.toolCalls += 1;
            incMap(rec.tools, tn, 1);
          }
        }
      }
      if (Array.isArray(msgContent)) {
        for (const blk of msgContent) {
          if (blk?.type === "tool_use" && blk.name) {
            rec.toolCalls += 1;
            incMap(rec.tools, String(blk.name), 1);
          }
        }
      }

      const u = it.usage || it.tokens || it.usageMetadata || it.message?.usage || it.meta?.usage;
      if (u && typeof u === "object") {
        const crTok =
          Number(
            u.cache_read_input_tokens ??
              u.cacheRead ??
              u.cachedContentTokenCount ??
              u.cached_tokens ??
              u.prompt_tokens_details?.cached_tokens ??
              u.input_tokens_details?.cached_tokens
          ) || 0;
        const cwTok = Number(u.cache_creation_input_tokens ?? u.cacheWrite ?? u.cache_write_tokens) || 0;
        const rawIn = Number(u.input_tokens ?? u.input ?? u.prompt_tokens ?? u.promptTokenCount) || 0;
        const inTok =
          (u.promptTokenCount !== undefined || u.prompt_tokens !== undefined) && crTok > 0
            ? Math.max(0, rawIn - crTok)
            : rawIn;
        const outTok = Number(u.output_tokens ?? u.output ?? u.completion_tokens ?? u.candidatesTokenCount) || 0;
        const thTok = Number(u.thinking_tokens ?? u.reasoning ?? u.reasoning_tokens ?? u.thoughtsTokenCount) || 0;
        if (inTok + crTok + cwTok + outTok > 0) {
          rec.modelCalls += 1;
          rec.inputTokens += inTok;
          rec.cacheReadTokens += crTok;
          rec.cacheWriteTokens += cwTok;
          rec.outputTokens += outTok;
          rec.thinkingTokens += thTok;
          const stepTot = inTok + crTok + cwTok + outTok;
          rec.totalTokens += stepTot;
          const ctxTok = inTok + crTok + cwTok;
          if (ctxTok > rec.peakContextTokens) rec.peakContextTokens = ctxTok;
          rec.primaryModel = String(it.model || it.message?.model || rec.primaryModel || client);
          const cUsd = calcCostUsd(inTok + cwTok, crTok, outTok, rec.primaryModel);
          rec.costUsd += cUsd;
          addDaily(rec, rec.updatedAtMs, stepTot, cUsd, 1);
        }
      }
    }

    if (rec.totalTokens <= 0 && rec.turns > 0 && estChars > 24 && client === "cursor") {
      const estIn = Math.max(1, Math.round(estChars * 0.28));
      const estOut = Math.max(1, Math.round(estChars * 0.14));
      rec.modelCalls = Math.max(1, rec.turns);
      rec.inputTokens = estIn;
      rec.outputTokens = estOut;
      rec.totalTokens = estIn + estOut;
      rec.primaryModel = rec.primaryModel || "cursor-agent";
      const cUsd = calcCostUsd(estIn, 0, estOut, rec.primaryModel);
      rec.costUsd = cUsd;
      addDaily(rec, rec.updatedAtMs, rec.totalTokens, cUsd, rec.modelCalls);
    }
  } catch (err) {
    return isTransientFsOrSqliteError(err) ? PARSE_TRANSIENT_ERR : null;
  }
  if (rec.totalTokens <= 0) return null;
  if (!rec.title) rec.title = `${client} 会话 ${id.slice(0, 8)}`;
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// 7. Roo Code / Cline Task Directory Parser
// ============================================================================
function parseRooClineTask(taskDir, statMtimeMs) {
  const id = path.basename(taskDir);
  const rec = createEmptySessionRecord("roo-code", id);
  rec.updatedAtMs = Math.floor(statMtimeMs);
  rec.createdAtMs = rec.updatedAtMs;
  const uiPath = path.join(taskDir, "ui_messages.json");
  const apiPath = path.join(taskDir, "api_conversation_history.json");
  const metaPath = path.join(taskDir, "task_metadata.json");

  try {
    if (fs.existsSync(metaPath) && fs.statSync(metaPath).size <= MAX_JSON_FILE_BYTES) {
      const mj = JSON.parse(fs.readFileSync(metaPath, "utf8"));
      const dirVal = mj.cwd || mj.workspace || mj.projectPath;
      if (dirVal) {
        rec.cwd = String(dirVal);
        rec.project = normalizeProjectInfo(rec.cwd).name;
      }
      if (Array.isArray(mj.files_in_context) && !rec.cwd) {
        for (const f of mj.files_in_context) {
          if (f?.path && path.isAbsolute(String(f.path))) {
            rec.cwd = path.dirname(String(f.path));
            rec.project = normalizeProjectInfo(rec.cwd).name;
            break;
          }
        }
      }
    }

    if (fs.existsSync(uiPath) && fs.statSync(uiPath).size <= MAX_JSON_FILE_BYTES) {
      const msgs = JSON.parse(fs.readFileSync(uiPath, "utf8"));
      if (Array.isArray(msgs)) {
        for (const m of msgs) {
          if (!m || typeof m !== "object") continue;
          const ts = Number(m.ts) || 0;
          if (ts > 0) {
            if (ts < rec.createdAtMs) rec.createdAtMs = ts;
            if (ts > rec.updatedAtMs) rec.updatedAtMs = ts;
          }
          if ((m.say === "text" || m.say === "user_feedback") && typeof m.text === "string" && m.text.trim()) {
            if (!rec.title) rec.title = cleanSnippet(m.text);
            rec.turns += 1;
          } else if (m.say === "completion_result" && typeof m.text === "string" && m.text.trim()) {
            rec.lastMessage = cleanSnippet(m.text);
          } else if (m.say === "api_req_started" && typeof m.text === "string") {
            try {
              const info = JSON.parse(m.text);
              const inTok = Number(info.tokensIn) || 0;
              const outTok = Number(info.tokensOut) || 0;
              const crTok = Number(info.cacheReads) || 0;
              const cwTok = Number(info.cacheWrites) || 0;
              const stepTot = inTok + outTok + crTok + cwTok;
              if (stepTot > 0) {
                rec.modelCalls += 1;
                rec.inputTokens += inTok;
                rec.outputTokens += outTok;
                rec.cacheReadTokens += crTok;
                rec.cacheWriteTokens += cwTok;
                rec.totalTokens += stepTot;
                const ctxTok = inTok + crTok + cwTok;
                if (ctxTok > rec.peakContextTokens) rec.peakContextTokens = ctxTok;
                if (info.apiProtocol || info.model) {
                  rec.primaryModel = String(info.model || info.apiProtocol || rec.primaryModel || "roo-code");
                }
                const cUsd = Number(info.cost) > 0 ? Number(info.cost) : calcCostUsd(inTok + cwTok, crTok, outTok, rec.primaryModel);
                rec.costUsd += cUsd;
                addDaily(rec, ts || rec.updatedAtMs, stepTot, cUsd, 1);
              }
            } catch {}
          }
        }
      }
    }

    if (fs.existsSync(apiPath) && fs.statSync(apiPath).size <= MAX_JSON_FILE_BYTES) {
      const hist = JSON.parse(fs.readFileSync(apiPath, "utf8"));
      if (Array.isArray(hist)) {
        for (const h of hist) {
          if (h?.role === "assistant" && Array.isArray(h.content)) {
            for (const blk of h.content) {
              if (blk?.type === "tool_use" && blk.name) {
                rec.toolCalls += 1;
                incMap(rec.tools, String(blk.name), 1);
              }
            }
          }
        }
      }
    }
  } catch (err) {
    return isTransientFsOrSqliteError(err) ? PARSE_TRANSIENT_ERR : null;
  }
  if (rec.totalTokens <= 0) return null;
  if (!rec.title) rec.title = `Roo/Cline 会话 ${id.slice(0, 8)}`;
  finalizeTokenBreakdown(rec);
  return rec;
}

// ============================================================================
// Discovery & Incremental Cache Orchestration
// ============================================================================
function walkFilesBounded(rootDir, matchFn, maxDepth = 4, out = [], depth = 0) {
  if (depth > maxDepth || !rootDir || !fs.existsSync(rootDir)) return out;
  let entries;
  try {
    entries = fs.readdirSync(rootDir, { withFileTypes: true });
  } catch {
    return out;
  }
  for (const ent of entries) {
    const full = path.join(rootDir, ent.name);
    if (ent.isDirectory()) {
      if (ent.name === "node_modules" || ent.name === "Cache" || ent.name === "GPUCache") continue;
      walkFilesBounded(full, matchFn, maxDepth, out, depth + 1);
    } else if (ent.isFile() && matchFn(ent.name, full)) {
      out.push(full);
    }
  }
  return out;
}

function normPathKey(p) {
  const clean = path.resolve(String(p || ""));
  return process.platform === "win32" ? clean.toLowerCase() : clean;
}

function normalizeExtraDirsList(raw) {
  if (!Array.isArray(raw)) return [];
  const seen = new Set();
  const out = [];
  for (const item of raw) {
    const s = String(item || "").trim();
    if (!s || s.includes("\0")) continue;
    const clean = path.resolve(s);
    const key = normPathKey(clean);
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(clean);
  }
  return out;
}

function editorAppDataBases(home, isCustom) {
  const bases = [];
  if (process.platform === "win32") {
    const appData = !isCustom && process.env.APPDATA ? process.env.APPDATA : path.join(home, "AppData", "Roaming");
    bases.push(appData);
  } else if (process.platform === "darwin") {
    bases.push(path.join(home, "Library", "Application Support"));
  } else {
    const xdgCfg = !isCustom && process.env.XDG_CONFIG_HOME ? process.env.XDG_CONFIG_HOME : path.join(home, ".config");
    bases.push(xdgCfg);
  }
  return bases;
}

export function discoverClientSources(customHome = "", extraDirs = []) {
  const isCustom = Boolean(customHome);
  const home = customHome || os.homedir();
  const extras = normalizeExtraDirsList(extraDirs);

  const discoveredSources = [];
  const seenSourceKeys = new Set();
  const recordSource = (client, p, kind = "auto") => {
    if (!p) return;
    const key = `${client}:${normPathKey(p)}`;
    if (seenSourceKeys.has(key)) return;
    seenSourceKeys.add(key);
    if (fs.existsSync(p)) {
      discoveredSources.push({ client, path: p, kind });
    }
  };

  const addUniquePath = (arr, p, client, kind = "auto") => {
    if (!p) return;
    const key = normPathKey(p);
    if (arr.some((x) => normPathKey(x) === key)) return;
    arr.push(p);
    if (client) recordSource(client, p, kind);
  };

  const antigravityDirs = [];
  const addAgPair = (convDir, brainDir, kind = "auto") => {
    if (!convDir) return;
    const key = normPathKey(convDir);
    if (antigravityDirs.some((x) => normPathKey(x.convDir) === key)) return;
    antigravityDirs.push({ convDir, brainDir });
    recordSource("antigravity", convDir, kind);
  };

  const claudeProjectsDirs = [];
  const codexSessionsDirs = [];
  const codexArchivedSessionsDirs = [];
  const opencodeDbs = [];
  const cursorTranscriptDirs = [];
  const rooClineTaskDirs = [];
  const geminiTmpDirs = [];
  const qwenDirs = [];
  const openclawDirs = [];
  const codebuddyDirs = [];
  const kimiDirs = [];
  const droidDirs = [];
  const piSessionsDirs = [];
  const magpieConfigDirs = [];

  const registerHomeRoot = (rootHome, kind = "auto", allowEnv = false) => {
    addAgPair(path.join(rootHome, ".gemini", "antigravity", "conversations"), path.join(rootHome, ".gemini", "antigravity", "brain"), kind);
    addAgPair(path.join(rootHome, ".gemini", "antigravity-insiders", "conversations"), path.join(rootHome, ".gemini", "antigravity-insiders", "brain"), kind);

    if (allowEnv && process.env.CLAUDE_CONFIG_DIR) {
      addUniquePath(claudeProjectsDirs, path.join(process.env.CLAUDE_CONFIG_DIR, "projects"), "claude", "auto");
    }
    addUniquePath(claudeProjectsDirs, path.join(rootHome, ".claude", "projects"), "claude", kind);

    if (allowEnv && process.env.CODEX_HOME) {
      addUniquePath(codexSessionsDirs, path.join(process.env.CODEX_HOME, "sessions"), "codex", "auto");
      addUniquePath(codexArchivedSessionsDirs, path.join(process.env.CODEX_HOME, "archived_sessions"), "codex", "auto");
    }
    addUniquePath(codexSessionsDirs, path.join(rootHome, ".codex", "sessions"), "codex", kind);
    addUniquePath(codexArchivedSessionsDirs, path.join(rootHome, ".codex", "archived_sessions"), "codex", kind);

    addUniquePath(opencodeDbs, path.join(rootHome, ".local", "share", "opencode", "opencode.db"), "opencode", kind);
    if (allowEnv && process.env.LOCALAPPDATA) {
      addUniquePath(opencodeDbs, path.join(process.env.LOCALAPPDATA, "opencode", "opencode.db"), "opencode", "auto");
    } else if (process.platform === "win32") {
      addUniquePath(opencodeDbs, path.join(rootHome, "AppData", "Local", "opencode", "opencode.db"), "opencode", kind);
    }

    addUniquePath(cursorTranscriptDirs, path.join(rootHome, ".cursor", "projects"), "cursor", kind);

    const appBases = editorAppDataBases(rootHome, !allowEnv);
    const hosts = ["Code", "Code - Insiders", "Cursor", "Windsurf", "Antigravity", "Trae"];
    const exts = ["rooveterinaryinc.roo-cline", "saoudrizwan.claude-dev"];
    for (const base of appBases) {
      for (const host of hosts) {
        for (const ext of exts) {
          addUniquePath(rooClineTaskDirs, path.join(base, host, "User", "globalStorage", ext, "tasks"), "roo-code", kind);
        }
      }
    }

    if (allowEnv && process.env.GEMINI_HOME) {
      addUniquePath(geminiTmpDirs, path.join(process.env.GEMINI_HOME, "tmp"), "gemini", "auto");
    }
    addUniquePath(geminiTmpDirs, path.join(rootHome, ".gemini", "tmp"), "gemini", kind);

    addUniquePath(qwenDirs, path.join(rootHome, ".qwen", "tmp"), "qwen", kind);
    addUniquePath(qwenDirs, path.join(rootHome, ".qwen", "projects"), "qwen", kind);

    addUniquePath(openclawDirs, path.join(rootHome, ".openclaw", "agents"), "openclaw", kind);
    addUniquePath(openclawDirs, path.join(rootHome, ".openclaw", "sessions"), "openclaw", kind);

    addUniquePath(codebuddyDirs, path.join(rootHome, ".codebuddy", "projects"), "codebuddy", kind);
    addUniquePath(codebuddyDirs, path.join(rootHome, ".codebuddy", "sessions"), "codebuddy", kind);

    addUniquePath(kimiDirs, path.join(rootHome, ".kimi", "sessions"), "kimi", kind);

    addUniquePath(droidDirs, path.join(rootHome, ".factory", "sessions"), "droid", kind);
    addUniquePath(droidDirs, path.join(rootHome, ".droid", "sessions"), "droid", kind);

    if (allowEnv && process.env.PI_CODING_AGENT_DIR) {
      addUniquePath(piSessionsDirs, path.join(process.env.PI_CODING_AGENT_DIR, "sessions"), "pi", "auto");
    }
    addUniquePath(piSessionsDirs, path.join(rootHome, ".pi", "agent", "sessions"), "pi", kind);

    addUniquePath(magpieConfigDirs, path.join(rootHome, ".config", "magpie"), "magpie", kind);
  };

  registerHomeRoot(home, "auto", !isCustom);

  for (const ex of extras) {
    if (!fs.existsSync(ex)) continue;
    registerHomeRoot(ex, "custom", false);
    const lowBase = path.basename(ex).toLowerCase();
    if (fs.existsSync(path.join(ex, "conversations"))) {
      addAgPair(path.join(ex, "conversations"), path.join(ex, "brain"), "custom");
    } else if (lowBase === "conversations") {
      addAgPair(ex, path.join(path.dirname(ex), "brain"), "custom");
    }
    if (fs.existsSync(path.join(ex, "sessions"))) {
      if (lowBase.includes("openclaw")) {
        addUniquePath(openclawDirs, path.join(ex, "sessions"), "openclaw", "custom");
      } else if (lowBase.includes("kimi")) {
        addUniquePath(kimiDirs, path.join(ex, "sessions"), "kimi", "custom");
      } else if (lowBase.includes("factory") || lowBase.includes("droid")) {
        addUniquePath(droidDirs, path.join(ex, "sessions"), "droid", "custom");
      } else if (lowBase.includes("codebuddy")) {
        addUniquePath(codebuddyDirs, path.join(ex, "sessions"), "codebuddy", "custom");
      } else if (lowBase === "agent" || lowBase.includes("pi")) {
        addUniquePath(piSessionsDirs, path.join(ex, "sessions"), "pi", "custom");
      } else {
        addUniquePath(codexSessionsDirs, path.join(ex, "sessions"), "codex", "custom");
      }
    }
    if (fs.existsSync(path.join(ex, "archived_sessions"))) {
      addUniquePath(codexArchivedSessionsDirs, path.join(ex, "archived_sessions"), "codex", "custom");
    }
    if (fs.existsSync(path.join(ex, "projects"))) {
      if (lowBase.includes("cursor")) {
        addUniquePath(cursorTranscriptDirs, path.join(ex, "projects"), "cursor", "custom");
      } else if (lowBase.includes("qwen")) {
        addUniquePath(qwenDirs, path.join(ex, "projects"), "qwen", "custom");
      } else if (lowBase.includes("codebuddy")) {
        addUniquePath(codebuddyDirs, path.join(ex, "projects"), "codebuddy", "custom");
      } else {
        addUniquePath(claudeProjectsDirs, path.join(ex, "projects"), "claude", "custom");
      }
    } else if (lowBase === "projects") {
      addUniquePath(claudeProjectsDirs, ex, "claude", "custom");
      addUniquePath(cursorTranscriptDirs, ex, "cursor", "custom");
    }
    if (fs.existsSync(path.join(ex, "opencode.db"))) {
      addUniquePath(opencodeDbs, path.join(ex, "opencode.db"), "opencode", "custom");
    }
    if (fs.existsSync(path.join(ex, "tasks"))) {
      addUniquePath(rooClineTaskDirs, path.join(ex, "tasks"), "roo-code", "custom");
    } else if (lowBase === "tasks") {
      addUniquePath(rooClineTaskDirs, ex, "roo-code", "custom");
    }
    if (fs.existsSync(path.join(ex, "tmp"))) {
      if (lowBase.includes("qwen")) addUniquePath(qwenDirs, path.join(ex, "tmp"), "qwen", "custom");
      else addUniquePath(geminiTmpDirs, path.join(ex, "tmp"), "gemini", "custom");
    }
    if (fs.existsSync(path.join(ex, "agents"))) {
      addUniquePath(openclawDirs, path.join(ex, "agents"), "openclaw", "custom");
    }
  }

  const dshHome = !isCustom && process.env.DSH_HOME ? process.env.DSH_HOME : path.join(home, ".dsh");
  const existingOpenCodeDb = opencodeDbs.find((p) => fs.existsSync(p)) || "";

  return {
    home,
    extraDirs: extras,
    discoveredSources,
    antigravityDirs,
    claudeProjectsDirs,
    claudeProjectsDir: claudeProjectsDirs[0] || path.join(home, ".claude", "projects"),
    codexSessionsDirs,
    codexArchivedSessionsDirs,
    codexSessionsDir: codexSessionsDirs[0] || path.join(home, ".codex", "sessions"),
    codexArchivedSessionsDir: codexArchivedSessionsDirs[0] || path.join(home, ".codex", "archived_sessions"),
    dshHome,
    opencodeDbs,
    opencodeDb: existingOpenCodeDb,
    cursorTranscriptDirs,
    rooClineTaskDirs,
    geminiTmpDirs,
    geminiTmpDir: geminiTmpDirs[0] || path.join(home, ".gemini", "tmp"),
    qwenDirs,
    openclawDirs,
    codebuddyDirs,
    kimiDirs,
    droidDirs,
    piSessionsDirs,
    piSessionsDir: piSessionsDirs[0] || path.join(home, ".pi", "agent", "sessions"),
    magpieConfigDirs,
    magpieConfigDir: magpieConfigDirs[0] || path.join(home, ".config", "magpie"),
  };
}

let memoryIndexCache = new Map();
let loadedDiskCachePath = "";
let lastCollectResult = null;
let lastCollectAtMs = 0;
let lastCollectHome = "";
const agSummariesMemCache = new Map();

export function resetInsightsMemoryCacheForTest() {
  memoryIndexCache.clear();
  loadedDiskCachePath = "";
  lastCollectResult = null;
  lastCollectAtMs = 0;
  lastCollectHome = "";
  agSummariesMemCache.clear();
}

function readAntigravitySummariesMap(agRootDir) {
  if (!DatabaseSync) return new Map();
  const dbPath = path.join(agRootDir, "conversation_summaries.db");
  if (!fs.existsSync(dbPath)) return new Map();
  let sig = "";
  try {
    const st = fs.statSync(dbPath);
    let walSig = "0";
    if (fs.existsSync(dbPath + "-wal")) {
      const wst = fs.statSync(dbPath + "-wal");
      walSig = `${Math.floor(wst.mtimeMs)}:${wst.size}`;
    }
    sig = `${Math.floor(st.mtimeMs)}:${st.size}:${walSig}`;
  } catch {
    return new Map();
  }
  const hit = agSummariesMemCache.get(dbPath);
  if (hit && hit.sig === sig) return hit.map;

  const map = new Map();
  let db = null;
  try {
    db = new DatabaseSync(dbPath, { readOnly: true, timeout: 150 });
    const rows = db
      .prepare("SELECT conversation_id, title, workspace_uris, project_id FROM conversation_summaries")
      .all();
    for (const r of rows) {
      if (!r?.conversation_id) continue;
      map.set(String(r.conversation_id), {
        title: cleanSnippet(r.title || ""),
        workspaceUris: String(r.workspace_uris || "").trim(),
        projectId: String(r.project_id || "").trim(),
      });
    }
    db.close();
    db = null;
    agSummariesMemCache.set(dbPath, { sig, map });
    return map;
  } catch {
    try {
      if (db) db.close();
    } catch {}
    return hit ? hit.map : map;
  }
}

function loadDiskCache(cacheFilePath) {
  if (!cacheFilePath || loadedDiskCachePath === cacheFilePath) return;
  loadedDiskCachePath = cacheFilePath;
  try {
    if (fs.existsSync(cacheFilePath)) {
      const st = fs.statSync(cacheFilePath);
      if (st.size > 0 && st.size <= 64 * 1024 * 1024) {
        const raw = JSON.parse(fs.readFileSync(cacheFilePath, "utf8"));
        // 兼容 v6 与 v7 索引缓存：v7 仅新增运行时动态发现的 discoveredSources，单条会话数据结构完全兼容，避免升级时丢弃全部已解析缓存
        const ver = Number(raw?.version || 0);
        if (ver >= 6 && ver <= CACHE_SCHEMA_VERSION && raw.entries && typeof raw.entries === "object") {
          for (const [k, v] of Object.entries(raw.entries)) {
            memoryIndexCache.set(k, v);
          }
        }
      }
    }
  } catch {}
}

function saveDiskCache(cacheFilePath, touchedKeys) {
  if (!cacheFilePath) return;
  try {
    const entries = {};
    for (const k of touchedKeys) {
      const v = memoryIndexCache.get(k);
      if (v) entries[k] = v;
    }
    fs.mkdirSync(path.dirname(cacheFilePath), { recursive: true, mode: 0o700 });
    const tmp = `${cacheFilePath}.${process.pid}.tmp`;
    fs.writeFileSync(tmp, JSON.stringify({ version: CACHE_SCHEMA_VERSION, savedAt: Date.now(), entries }), {
      encoding: "utf8",
      mode: 0o600,
    });
    try {
      fs.chmodSync(tmp, 0o600);
    } catch {}
    fs.renameSync(tmp, cacheFilePath);
    try {
      fs.chmodSync(cacheFilePath, 0o600);
    } catch {}
  } catch {}
}

export function collectAllSessions({ cacheFilePath = "", customHome = "", extraDirs = [], force = false, hardRefresh = false } = {}) {
  const normExtras = normalizeExtraDirsList(extraDirs);
  const effectiveHome = `${customHome || os.homedir()}|${normExtras.join(";")}`;
  if (!force && !hardRefresh && lastCollectResult && lastCollectHome === effectiveHome && Date.now() - lastCollectAtMs < 4000) {
    return lastCollectResult;
  }
  if (hardRefresh) {
    memoryIndexCache.clear();
    loadedDiskCachePath = "";
    agSummariesMemCache.clear();
  } else {
    if (force) {
      // 点击刷新时仅绕过 4s 内存防抖与摘要缓存，仍按文件 mtime/size 增量复用未改动会话，避免重扫数十 GB 耗时数十秒
      agSummariesMemCache.clear();
    }
    loadDiskCache(cacheFilePath);
  }

  const src = discoverClientSources(customHome, normExtras);
  const sessions = [];
  const seenSessionKeys = new Set();
  const pushUniqueSession = (rec) => {
    if (!rec || !rec.id) return;
    const key = `${rec.client}:${rec.id}`;
    if (seenSessionKeys.has(key)) return;
    seenSessionKeys.add(key);
    sessions.push(rec);
  };
  const touchedKeys = new Set();
  let cacheDirty = false;
  let hadTransientError = false;
  const clientStatus = {};
  for (const c of CLIENT_CATALOG) {
    clientStatus[c.id] = { id: c.id, label: c.label, short: c.short, detected: false, sessionCount: 0, totalTokens: 0 };
  }

  const getOrParse = (cacheKey, sig, parseFn) => {
    const hit = memoryIndexCache.get(cacheKey);
    if (!hardRefresh && hit && hit.sig === sig) {
      touchedKeys.add(cacheKey);
      return hit.data;
    }
    let data;
    try {
      data = parseFn();
    } catch {
      data = PARSE_TRANSIENT_ERR;
    }
    if (data === PARSE_TRANSIENT_ERR) {
      hadTransientError = true;
      if (hit) {
        touchedKeys.add(cacheKey);
        return hit.data;
      }
      return null;
    }
    touchedKeys.add(cacheKey);
    memoryIndexCache.set(cacheKey, { sig, data });
    cacheDirty = true;
    return data;
  };

  // 1. Antigravity
  for (const ag of src.antigravityDirs) {
    if (!fs.existsSync(ag.convDir)) continue;
    clientStatus.antigravity.detected = true;
    const agRoot = path.dirname(ag.convDir);
    const sumMap = readAntigravitySummariesMap(agRoot);
    let brainIds = new Set();
    try {
      if (fs.existsSync(ag.brainDir)) {
        brainIds = new Set(fs.readdirSync(ag.brainDir));
      }
    } catch {}
    for (const name of fs.readdirSync(ag.convDir)) {
      if (!name.endsWith(".db") || name.includes("summaries")) continue;
      const full = path.join(ag.convDir, name);
      try {
        const st = fs.statSync(full);
        let walSig = "0";
        let effectiveMtimeMs = st.mtimeMs;
        if (fs.existsSync(full + "-wal")) {
          try {
            const wst = fs.statSync(full + "-wal");
            walSig = `${Math.floor(wst.mtimeMs)}:${wst.size}`;
            if (wst.mtimeMs > effectiveMtimeMs) effectiveMtimeMs = wst.mtimeMs;
          } catch {}
        }
        const id = path.basename(name, ".db");
        let trSig = "0";
        if (brainIds.has(id)) {
          const trPath = path.join(ag.brainDir, id, ".system_generated", "logs", "transcript.jsonl");
          try {
            const tst = fs.statSync(trPath);
            trSig = `${Math.floor(tst.mtimeMs)}:${tst.size}`;
          } catch {}
        }
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}:${walSig}:${trSig}`;
        const rec = getOrParse(`ag:${full}`, sig, () => parseAntigravitySession(full, ag.brainDir, effectiveMtimeMs));
        if (rec) {
          const sum = sumMap.get(id);
          if (sum) {
            if (sum.title && (!rec.title || rec.title.startsWith("Antigravity 会话 "))) {
              rec.title = sum.title;
            }
            if (sum.workspaceUris && (!rec.cwd || rec.project === "未分组")) {
              const pInfo = normalizeProjectInfo(sum.workspaceUris);
              if (pInfo.dir) {
                rec.cwd = pInfo.dir;
                rec.project = pInfo.name;
              }
            }
          }
          pushUniqueSession(rec);
        }
      } catch {}
    }
  }

  // 2. Claude Code (all discovered project dirs)
  for (const projDir of src.claudeProjectsDirs) {
    if (!fs.existsSync(projDir)) continue;
    clientStatus.claude.detected = true;
    const files = walkFilesBounded(projDir, (n) => n.endsWith(".jsonl"), 2);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`claude:${f}`, sig, () => parseClaudeCodeSession(f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 3. Codex (ALL discovered $CODEX_HOME + ~/.codex + custom sessions & archived_sessions)
  const isCodexRolloutFile = (n) => n.endsWith(".jsonl") || n.endsWith(".jsonl.zst") || n.endsWith(".jsonl.zstd");
  for (const sDir of src.codexSessionsDirs) {
    if (!fs.existsSync(sDir)) continue;
    clientStatus.codex.detected = true;
    const files = walkFilesBounded(sDir, isCodexRolloutFile, 4);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}:active`;
        const rec = getOrParse(`codex:${f}`, sig, () => parseCodexSession(f, st.mtimeMs, false));
        pushUniqueSession(rec);
      } catch {}
    }
  }
  for (const aDir of src.codexArchivedSessionsDirs) {
    if (!fs.existsSync(aDir)) continue;
    clientStatus.codex.detected = true;
    const archFiles = walkFilesBounded(aDir, isCodexRolloutFile, 4);
    for (const f of archFiles) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}:archived`;
        const rec = getOrParse(`codex-arch:${f}`, sig, () => parseCodexSession(f, st.mtimeMs, true));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 4. OpenCode (all discovered opencode.db paths)
  for (const dbPath of src.opencodeDbs) {
    if (!dbPath || !fs.existsSync(dbPath)) continue;
    clientStatus.opencode.detected = true;
    try {
      const st = fs.statSync(dbPath);
      let walSig = "0";
      if (fs.existsSync(dbPath + "-wal")) {
        const wst = fs.statSync(dbPath + "-wal");
        walSig = `${Math.floor(wst.mtimeMs)}:${wst.size}`;
      }
      const sig = `${Math.floor(st.mtimeMs)}:${st.size}:${walSig}`;
      const list = getOrParse(`opencode:${dbPath}`, sig, () => parseOpenCodeDatabase(dbPath));
      if (Array.isArray(list)) {
        for (const rec of list) pushUniqueSession(rec);
      }
    } catch {}
  }

  // 5. Cursor Agent Transcripts
  for (const cDir of src.cursorTranscriptDirs) {
    if (!fs.existsSync(cDir)) continue;
    clientStatus.cursor.detected = true;
    const files = walkFilesBounded(
      cDir,
      (n, full) => (n.endsWith(".jsonl") || n.endsWith(".json") || n.endsWith(".txt")) && full.toLowerCase().includes("transcript"),
      4
    );
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`cursor:${f}`, sig, () => parseGenericJsonSession("cursor", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 6. Roo Code / Cline (all VS Code-family host tasks directories)
  for (const tRoot of src.rooClineTaskDirs) {
    if (!fs.existsSync(tRoot)) continue;
    clientStatus["roo-code"].detected = true;
    let ents = [];
    try {
      ents = fs.readdirSync(tRoot, { withFileTypes: true });
    } catch {}
    for (const ent of ents) {
      if (!ent.isDirectory()) continue;
      const taskDir = path.join(tRoot, ent.name);
      const uiFile = path.join(taskDir, "ui_messages.json");
      if (!fs.existsSync(uiFile)) continue;
      try {
        const st = fs.statSync(uiFile);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`roo:${taskDir}`, sig, () => parseRooClineTask(taskDir, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 7. Gemini CLI
  for (const gDir of src.geminiTmpDirs) {
    if (!fs.existsSync(gDir)) continue;
    clientStatus.gemini.detected = true;
    const files = walkFilesBounded(gDir, (n, full) => (n.endsWith(".json") || n.endsWith(".jsonl")) && full.includes("chat"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`gemini:${f}`, sig, () => parseGenericJsonSession("gemini", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 8. Qwen Code
  for (const qDir of src.qwenDirs) {
    if (!fs.existsSync(qDir)) continue;
    clientStatus.qwen.detected = true;
    const files = walkFilesBounded(qDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`qwen:${f}`, sig, () => parseGenericJsonSession("qwen", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 9. OpenClaw
  for (const ocDir of src.openclawDirs) {
    if (!fs.existsSync(ocDir)) continue;
    clientStatus.openclaw.detected = true;
    const files = walkFilesBounded(ocDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`openclaw:${f}`, sig, () => parseGenericJsonSession("openclaw", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 10. CodeBuddy CLI
  for (const cbDir of src.codebuddyDirs) {
    if (!fs.existsSync(cbDir)) continue;
    clientStatus.codebuddy.detected = true;
    const files = walkFilesBounded(cbDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`codebuddy:${f}`, sig, () => parseGenericJsonSession("codebuddy", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 11. Kimi Code
  for (const kDir of src.kimiDirs) {
    if (!fs.existsSync(kDir)) continue;
    clientStatus.kimi.detected = true;
    const files = walkFilesBounded(kDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`kimi:${f}`, sig, () => parseGenericJsonSession("kimi", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 12. Factory Droid
  for (const dDir of src.droidDirs) {
    if (!fs.existsSync(dDir)) continue;
    clientStatus.droid.detected = true;
    const files = walkFilesBounded(dDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`droid:${f}`, sig, () => parseGenericJsonSession("droid", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 13. Pi
  for (const pDir of src.piSessionsDirs) {
    if (!fs.existsSync(pDir)) continue;
    clientStatus.pi.detected = true;
    const files = walkFilesBounded(pDir, (n) => n.endsWith(".jsonl") || n.endsWith(".json"), 3);
    for (const f of files) {
      try {
        const st = fs.statSync(f);
        const sig = `${Math.floor(st.mtimeMs)}:${st.size}`;
        const rec = getOrParse(`pi:${f}`, sig, () => parseGenericJsonSession("pi", f, st.mtimeMs));
        pushUniqueSession(rec);
      } catch {}
    }
  }

  // 14. Magpie
  for (const mDir of src.magpieConfigDirs) {
    if (fs.existsSync(mDir)) {
      clientStatus.magpie.detected = true;
    }
  }

  for (const s of sessions) {
    if (clientStatus[s.client]) {
      clientStatus[s.client].detected = true;
      clientStatus[s.client].sessionCount += 1;
      clientStatus[s.client].totalTokens += s.totalTokens;
    }
  }

  if (cacheDirty && cacheFilePath) {
    saveDiskCache(cacheFilePath, touchedKeys);
  }

  const currentResult = { sessions, clients: Object.values(clientStatus), discoveredSources: src.discoveredSources };
  if (!hadTransientError) {
    lastCollectResult = currentResult;
    lastCollectAtMs = Date.now();
    lastCollectHome = effectiveHome;
  }
  return currentResult;
}

// ============================================================================
// Dashboard Query & Aggregation (Matches Context Insights 4-Row Spec)
// ============================================================================
export function computeContextInsights(opts = {}) {
  const t0 = Date.now();
  const clientFilter = String(opts.client || "all").toLowerCase();
  const range = String(opts.range || "30d").toLowerCase();
  const startDateOpt = String(opts.startDate || "").trim();
  const endDateOpt = String(opts.endDate || "").trim();
  const filterDate = String(opts.date || "").trim();
  const filterProject = String(opts.project || "").trim();
  const filterSkill = String(opts.skill || "").trim();
  const filterTool = String(opts.tool || "").trim();
  const searchQuery = String(opts.q ?? opts.search ?? "").trim().toLowerCase();
  const sortByRaw = String(opts.sortBy ?? opts.sort ?? "recent").trim().toLowerCase();
  const sortBy = ["recent", "tokens", "context"].includes(sortByRaw) ? sortByRaw : "recent";

  let archiveMode = String(opts.archiveMode || "").trim().toLowerCase();
  if (!["all", "active", "archived"].includes(archiveMode)) {
    const rawArch = opts.archived !== undefined ? String(opts.archived).trim().toLowerCase() : "";
    if (rawArch === "only" || rawArch === "archived") {
      archiveMode = "archived";
    } else if (rawArch === "0" || rawArch === "false" || rawArch === "no" || rawArch === "active" || opts.includeArchived === false) {
      archiveMode = "active";
    } else {
      archiveMode = "all";
    }
  }
  const matchesArchiveMode = (s) => {
    if (archiveMode === "active") return !s.archived;
    if (archiveMode === "archived") return Boolean(s.archived);
    return true;
  };

  const now = new Date();
  let startDateStr = "1970-01-01";
  let endDateStr = toLocalDateKey(now.getTime());

  if (startDateOpt && endDateOpt) {
    startDateStr = startDateOpt;
    endDateStr = endDateOpt;
  } else if (range === "today") {
    startDateStr = endDateStr;
  } else if (range === "7d") {
    const d = new Date(now);
    d.setDate(d.getDate() - 6);
    startDateStr = toLocalDateKey(d.getTime());
  } else if (range === "30d") {
    const d = new Date(now);
    d.setDate(d.getDate() - 29);
    startDateStr = toLocalDateKey(d.getTime());
  } else if (range === "90d") {
    const d = new Date(now);
    d.setDate(d.getDate() - 89);
    startDateStr = toLocalDateKey(d.getTime());
  }

  const { sessions: allSessions, clients, discoveredSources } = collectAllSessions({
    cacheFilePath: opts.cacheFilePath || "",
    customHome: opts.customHome || "",
    extraDirs: Array.isArray(opts.extraDirs) ? opts.extraDirs : [],
    force: Boolean(opts.force),
  });

  // Activity calendar always spans last 16 weeks for the selected client & archiveMode
  const activityMap = new Map();
  for (const s of allSessions) {
    if (clientFilter !== "all" && s.client !== clientFilter) continue;
    if (!matchesArchiveMode(s)) continue;
    for (const [dk, dv] of Object.entries(s.daily)) {
      let cell = activityMap.get(dk);
      if (!cell) {
        cell = { date: dk, sessions: 0, tokens: 0, costUsd: 0 };
        activityMap.set(dk, cell);
      }
      cell.sessions += 1;
      cell.tokens += dv.tokens;
      cell.costUsd += dv.costUsd;
    }
  }

  // Filter sessions for KPI, Breakdown, Rankings, and Table
  const matched = [];
  const rangeDailyMap = new Map();
  const todayHourlyBuckets = Array.from({ length: 24 }, (_, h) => ({
    date: `${String(h).padStart(2, "0")}:00`,
    tokens: 0,
    costUsd: 0,
    calls: 0,
  }));
  const projectsRank = new Map();
  const skillsRank = new Map();
  const toolsRank = new Map();
  const commandsRank = new Map();

  let totalSessions = 0;
  let archivedSessions = 0;
  let pricedSessions = 0;
  let cacheHitSessions = 0;
  let totalTokens = 0;
  let inputTokens = 0;
  let cacheReadTokens = 0;
  let cacheWriteTokens = 0;
  let outputTokens = 0;
  let totalTurns = 0;
  let totalCostUsd = 0;
  let totalToolCalls = 0;
  let totalModelCalls = 0;
  let totalDecodeTokens = 0;
  let totalDecodeMs = 0;

  const sumTokenBreak = emptyBreakdown();
  const sumTimingMs = emptyTiming();

  for (const s of allSessions) {
    if (clientFilter !== "all" && s.client !== clientFilter) continue;
    if (!matchesArchiveMode(s)) continue;
    const sessDate = toLocalDateKey(s.updatedAtMs);
    const hasDayInWindow = Object.keys(s.daily).some((dk) => dk >= startDateStr && dk <= endDateStr);
    if (!hasDayInWindow && (sessDate < startDateStr || sessDate > endDateStr)) continue;
    if (filterDate && !s.daily[filterDate] && sessDate !== filterDate) continue;
    if (filterProject && s.project !== filterProject) continue;
    if (filterSkill && !s.skills[filterSkill]) continue;
    if (filterTool && !s.tools[filterTool]) continue;

    matched.push(s);
    totalSessions += 1;
    if (s.archived) archivedSessions += 1;
    if (s.priced) pricedSessions += 1;
    if (s.cacheReadTokens > 0) cacheHitSessions += 1;

    totalTokens += s.totalTokens;
    inputTokens += s.inputTokens;
    cacheReadTokens += s.cacheReadTokens;
    cacheWriteTokens += s.cacheWriteTokens;
    outputTokens += s.outputTokens;
    totalTurns += s.turns;
    totalCostUsd += s.costUsd;
    totalToolCalls += s.toolCallsCount;
    totalModelCalls += s.modelCalls;
    totalDecodeTokens += s.decodeTokens;
    totalDecodeMs += s.decodeMs;

    for (const k of Object.keys(sumTokenBreak)) {
      sumTokenBreak[k] += Number(s.tokenBreakdown[k]) || 0;
    }
    for (const k of Object.keys(sumTimingMs)) {
      sumTimingMs[k] += Number(s.timingMs[k]) || 0;
    }

    for (const [dk, dv] of Object.entries(s.daily)) {
      if (dk < startDateStr || dk > endDateStr) continue;
      if (filterDate && dk !== filterDate) continue;
      let rd = rangeDailyMap.get(dk);
      if (!rd) {
        rd = { date: dk, tokens: 0, costUsd: 0, calls: 0 };
        rangeDailyMap.set(dk, rd);
      }
      rd.tokens += dv.tokens;
      rd.costUsd += dv.costUsd;
      rd.calls += dv.calls;
    }

    if (range === "today" || sessDate === endDateStr) {
      const hr = new Date(s.updatedAtMs || Date.now()).getHours();
      const hb = todayHourlyBuckets[Math.max(0, Math.min(23, hr))];
      if (hb) {
        const daySlice = s.daily[endDateStr];
        hb.tokens += daySlice ? daySlice.tokens : s.totalTokens;
        hb.costUsd += daySlice ? daySlice.costUsd : s.costUsd;
        hb.calls += daySlice ? daySlice.calls : (s.modelCalls || s.turns || 1);
      }
    }

    // Rankings
    const pEntry = projectsRank.get(s.project) || { name: s.project, dir: s.cwd, sessions: 0, tokens: 0 };
    pEntry.sessions += 1;
    pEntry.tokens += s.totalTokens;
    projectsRank.set(s.project, pEntry);

    for (const [sk, cnt] of Object.entries(s.skills)) {
      skillsRank.set(sk, (skillsRank.get(sk) || 0) + cnt);
    }
    for (const [tl, cnt] of Object.entries(s.tools)) {
      toolsRank.set(tl, (toolsRank.get(tl) || 0) + cnt);
    }
    for (const [cm, cnt] of Object.entries(s.commands)) {
      commandsRank.set(cm, (commandsRank.get(cm) || 0) + cnt);
    }
  }

  const activeDurationMs =
    sumTimingMs.waitMs +
    sumTimingMs.thinkMs +
    sumTimingMs.replyMs +
    sumTimingMs.toolArgMs +
    sumTimingMs.toolExecMs +
    sumTimingMs.overheadMs;

  const cacheDenom = inputTokens + cacheReadTokens;
  const cacheHitRate = cacheDenom > 0 ? (cacheReadTokens * 100) / cacheDenom : 0;
  const outputTokPerSec = totalDecodeMs > 200 ? Math.round((totalDecodeTokens * 1000) / totalDecodeMs) : 0;

  // Estimate saved USD by prompt caching (90% of standard input rate on cacheReadTokens)
  const cacheSavedUsd = (cacheReadTokens / 1e6) * 2.2;

  const rangeSeries = [...rangeDailyMap.values()].sort((a, b) => a.date.localeCompare(b.date));
  const nowHour = new Date().getHours();
  const hourlySeries = todayHourlyBuckets
    .slice(0, Math.max(nowHour + 1, 1))
    .map((b) => ({
      date: b.date,
      tokens: Math.round(b.tokens),
      costUsd: Number(b.costUsd.toFixed(4)),
      calls: Math.round(b.calls),
    }));
  const activityHeatmap = [...activityMap.values()].sort((a, b) => a.date.localeCompare(b.date));

  let filteredSessionRows = matched.map((s) => ({
    id: s.id,
    client: s.client,
    title: s.title,
    lastMessage: s.lastMessage,
    project: s.project,
    cwd: s.cwd,
    archived: s.archived,
    updatedAtMs: s.updatedAtMs,
    turns: s.turns,
    totalTokens: s.totalTokens,
    peakContextTokens: s.peakContextTokens,
    cacheHitRate: s.inputTokens + s.cacheReadTokens > 0 ? Number(((s.cacheReadTokens * 100) / (s.inputTokens + s.cacheReadTokens)).toFixed(1)) : 0,
    costUsd: Number(s.costUsd.toFixed(4)),
    model: s.primaryModel,
    toolCalls: s.toolCallsCount,
  }));

  if (searchQuery) {
    filteredSessionRows = filteredSessionRows.filter(
      (r) =>
        (r.title || "").toLowerCase().includes(searchQuery) ||
        (r.project || "").toLowerCase().includes(searchQuery) ||
        (r.cwd || "").toLowerCase().includes(searchQuery) ||
        (r.model || "").toLowerCase().includes(searchQuery) ||
        (r.lastMessage || "").toLowerCase().includes(searchQuery) ||
        (r.client || "").toLowerCase().includes(searchQuery) ||
        (r.id || "").toLowerCase().includes(searchQuery)
    );
  }

  if (sortBy === "tokens") {
    filteredSessionRows.sort((a, b) => (b.totalTokens || 0) - (a.totalTokens || 0) || (b.updatedAtMs || 0) - (a.updatedAtMs || 0));
  } else if (sortBy === "context") {
    filteredSessionRows.sort((a, b) => (b.peakContextTokens || 0) - (a.peakContextTokens || 0) || (b.updatedAtMs || 0) - (a.updatedAtMs || 0));
  } else {
    filteredSessionRows.sort((a, b) => (b.updatedAtMs || 0) - (a.updatedAtMs || 0));
  }

  const totalMatchedSessions = filteredSessionRows.length;
  const sessionRows = filteredSessionRows.slice(0, 300);

  const fmtTokCompactLocal = (n) => {
    const v = Number(n) || 0;
    if (v >= 1e9) return `${(v / 1e9).toFixed(2).replace(/\.00$/, "")}B`;
    if (v >= 1e6) return `${(v / 1e6).toFixed(1).replace(/\.0$/, "")}M`;
    if (v >= 1e3) return `${(v / 1e3).toFixed(1).replace(/\.0$/, "")}k`;
    return String(Math.round(v));
  };

  const anomalyCandidates = [];
  for (const s of matched) {
    const denom = (s.inputTokens || 0) + (s.cacheReadTokens || 0);
    const rate = denom > 0 ? Number(((s.cacheReadTokens * 100) / denom).toFixed(1)) : 0;
    const peak = Number(s.peakContextTokens) || 0;
    const isLowCache = s.totalTokens >= 50000 && rate < 65;
    const isHighPeak = peak >= 160000;
    if (!isLowCache && !isHighPeak) continue;

    let reason = "";
    let suggestion = "";
    if (isLowCache && isHighPeak) {
      reason = `单轮峰值上下文达 ${fmtTokCompactLocal(peak)} 且缓存命中率仅 ${rate}%`;
      suggestion = "长上下文叠加频繁重算极易放大额度消耗，建议点击「🔄 接力包」导出精炼上下文开启新会话";
    } else if (isLowCache) {
      reason = `累计消耗 ${fmtTokCompactLocal(s.totalTokens)} Token，缓存命中率仅 ${rate}%（健康基线 ≥65%）`;
      suggestion = "可能因跨轮间隔超时缓存过期或频繁切换模型导致重算，建议连续推进同任务或导出「🔄 接力包」轻装重开";
    } else {
      reason = `单轮峰值上下文高达 ${fmtTokCompactLocal(peak)}（缓存率 ${rate}%），长上下文拖慢首字延迟并放大调用开销`;
      suggestion = "建议点击「🔄 接力包」提炼已完成文件与需求时间线，在新会话零失忆接续";
    }

    const uncached = Math.max(0, (s.totalTokens || 0) - (s.cacheReadTokens || 0));
    const score = uncached + (isLowCache ? (65 - rate) * 2500 : 0) + (isHighPeak ? peak * 0.8 : 0);
    anomalyCandidates.push({
      _score: score,
      id: s.id,
      client: s.client,
      title: s.title,
      project: s.project,
      cwd: s.cwd,
      model: s.primaryModel,
      totalTokens: s.totalTokens,
      cacheHitRate: rate,
      peakContextTokens: peak,
      costUsd: Number(s.costUsd.toFixed(4)),
      reason,
      suggestion,
    });
  }
  const cacheAnomalies = anomalyCandidates
    .sort((a, b) => b._score - a._score)
    .slice(0, 8)
    .map(({ _score, ...rest }) => rest);

  return {
    ok: true,
    elapsedMs: Date.now() - t0,
    archiveMode,
    sortBy,
    totalMatchedSessions,
    cacheAnomalies,
    range: { preset: range, startDate: startDateStr, endDate: endDateStr, filterDate: filterDate || null },
    activeClient: clientFilter,
    clients,
    discoveredSources: discoveredSources || [],
    kpi: {
      totalSessions,
      archivedSessions,
      pricedSessions,
      cacheHitSessions,
      totalTokens,
      inputTokens,
      outputTokens,
      cacheReadTokens,
      cacheWriteTokens,
      totalTurns,
      estimatedCostUsd: Number(totalCostUsd.toFixed(2)),
      cacheSavedUsd: Number(cacheSavedUsd.toFixed(2)),
      cacheHitRate: Number(cacheHitRate.toFixed(2)),
      totalToolCalls,
      toolExecMs: Math.round(sumTimingMs.toolExecMs),
      activeDurationMs: Math.round(activeDurationMs),
      totalModelCalls,
      outputTokPerSec,
    },
    rangeSeries,
    hourlySeries,
    activityHeatmap,
    tokenBreakdown: sumTokenBreak,
    timingBreakdown: {
      waitMs: Math.round(sumTimingMs.waitMs),
      thinkMs: Math.round(sumTimingMs.thinkMs),
      replyMs: Math.round(sumTimingMs.replyMs),
      toolArgMs: Math.round(sumTimingMs.toolArgMs),
      toolExecMs: Math.round(sumTimingMs.toolExecMs),
      overheadMs: Math.round(sumTimingMs.overheadMs),
    },
    rankings: {
      projects: [...projectsRank.values()].sort((a, b) => b.tokens - a.tokens).slice(0, 20),
      skills: {
        totalKinds: skillsRank.size,
        totalLoads: [...skillsRank.values()].reduce((a, b) => a + b, 0),
        items: [...skillsRank.entries()]
          .map(([name, count]) => ({ name, count }))
          .sort((a, b) => b.count - a.count)
          .slice(0, 20),
      },
      tools: {
        totalKinds: toolsRank.size,
        totalCalls: [...toolsRank.values()].reduce((a, b) => a + b, 0),
        items: [...toolsRank.entries()]
          .map(([name, count]) => ({ name, count }))
          .sort((a, b) => b.count - a.count)
          .slice(0, 20),
      },
      commands: {
        totalKinds: commandsRank.size,
        totalRuns: [...commandsRank.values()].reduce((a, b) => a + b, 0),
        items: [...commandsRank.entries()]
          .map(([name, count]) => ({ name, count }))
          .sort((a, b) => b.count - a.count)
          .slice(0, 20),
      },
    },
    sessions: sessionRows,
  };
}

// ============================================================================
// Cross-Client Session Handoff Bundle Extractor (Read-Only, Auto-Redacted)
// ============================================================================
function cleanHandoffParagraph(raw, maxLen = 320) {
  const cleaned = redactSensitiveText(
    String(raw || "")
      .replace(/<SYSTEM_MESSAGE>[\s\S]*?<\/SYSTEM_MESSAGE>/gi, " ")
      .replace(/<environment_context>[\s\S]*?<\/environment_context>/gi, " ")
      .replace(/<USER_REQUEST>|<\/USER_REQUEST>|<ADDITIONAL_METADATA>[\s\S]*$/gi, " ")
      .replace(/\s+/g, " ")
      .trim()
  );
  if (!cleaned) return "";
  return cleaned.length > maxLen ? `${cleaned.slice(0, maxLen)}…` : cleaned;
}

function addEditedFileCandidate(fileSet, rawPath) {
  if (!rawPath || typeof rawPath !== "string" || fileSet.size >= 40) return;
  let unquoted = rawPath.trim();
  if (unquoted.startsWith('"') && unquoted.endsWith('"')) {
    try {
      const parsed = JSON.parse(unquoted);
      if (typeof parsed === "string") unquoted = parsed.trim();
    } catch {}
  }
  let p = decodeWorkspaceUriToPath(unquoted).trim();
  if (!p || p.length > 260) return;
  if (process.platform === "win32" && /^[A-Za-z]:\//.test(p)) {
    p = p.replace(/\//g, "\\");
  }
  fileSet.add(redactSensitiveText(p));
}

function extractApplyPatchPaths(patchStr, fileSet) {
  if (!patchStr || typeof patchStr !== "string") return;
  const re = /\*\*\*\s+(?:Update|Add|Delete)\s+File:\s*([^\r\n]+)/g;
  let m;
  while ((m = re.exec(patchStr)) !== null) {
    addEditedFileCandidate(fileSet, m[1].trim());
  }
}

export function normalizeClientSlug(raw = "") {
  const s = String(raw || "").trim().toLowerCase();
  if (!s || s === "auto" || s === "all") return "";
  const map = {
    antigravity: "antigravity",
    ag: "antigravity",
    agy: "antigravity",
    claude: "claude",
    "claude-code": "claude",
    claudecode: "claude",
    cc: "claude",
    codex: "codex",
    "codex-cli": "codex",
    cx: "codex",
    dsh: "dsh",
    opencode: "opencode",
    oc: "opencode",
    cursor: "cursor",
    cr: "cursor",
    "roo-code": "roo-code",
    roocode: "roo-code",
    roo: "roo-code",
    cline: "roo-code",
    rc: "roo-code",
    gemini: "gemini",
    "gemini-cli": "gemini",
    gm: "gemini",
    qwen: "qwen",
    "qwen-code": "qwen",
    qw: "qwen",
    openclaw: "openclaw",
    "open-claw": "openclaw",
    cw: "openclaw",
    codebuddy: "codebuddy",
    "codebuddy-cli": "codebuddy",
    bd: "codebuddy",
    kimi: "kimi",
    "kimi-code": "kimi",
    km: "kimi",
    droid: "droid",
    factory: "droid",
    "factory-droid": "droid",
    dr: "droid",
    magpie: "magpie",
    mp: "magpie",
    pi: "pi",
    "pi-coding-agent": "pi",
  };
  return map[s] || "__invalid__";
}

export function extractSessionHandoff({ client = "", source = "", id = "", customHome = "", extraDirs = [] } = {}) {
  const normClient = normalizeClientSlug(client || source);
  const rawId = String(id || "").trim();
  if (!normClient || normClient === "__invalid__" || !rawId || rawId.includes("\0") || rawId.includes("..") || /[\\/]/.test(rawId)) {
    return { ok: false, error: "无效的会话客户端或会话 ID" };
  }

  const src = discoverClientSources(customHome, extraDirs);
  const clientInfo = CLIENT_CATALOG.find((c) => c.id === normClient);
  const clientLabel = clientInfo ? clientInfo.label : normClient;

  let title = "";
  let cwd = "";
  let project = "未分组";
  let model = "";
  let approxTokens = 0;
  const userTimeline = [];
  const editedFiles = new Set();
  let lastProgress = "";
  let found = false;

  const pushUserTurn = (txt) => {
    const cleaned = cleanHandoffParagraph(txt, 260);
    if (!cleaned) return;
    if (cleaned.startsWith("# AGENTS.md") || cleaned.startsWith("You have just started.")) return;
    if (userTimeline.length === 0 || userTimeline[userTimeline.length - 1] !== cleaned) {
      userTimeline.push(cleaned);
    }
  };

  if (normClient === "antigravity") {
    for (const ag of src.antigravityDirs) {
      const dbPath = path.join(ag.convDir, `${rawId}.db`);
      const trPath = path.join(ag.brainDir, rawId, ".system_generated", "logs", "transcript.jsonl");
      const hasDb = fs.existsSync(dbPath);
      const hasTr = fs.existsSync(trPath);
      if (!hasDb && !hasTr) continue;
      found = true;

      if (hasDb) {
        try {
          const st = fs.statSync(dbPath);
          const rec = parseAntigravitySession(dbPath, ag.brainDir, st.mtimeMs);
          if (rec && typeof rec === "object") {
            title = rec.title || title;
            cwd = rec.cwd || cwd;
            project = rec.project || project;
            model = rec.primaryModel || model;
            approxTokens = rec.totalTokens || approxTokens;
            if (rec.lastMessage) lastProgress = rec.lastMessage;
          }
          const sumMap = readAntigravitySummariesMap(path.dirname(ag.convDir));
          const sum = sumMap.get(rawId);
          if (sum) {
            if (sum.title && (!title || title.startsWith("Antigravity 会话 "))) title = sum.title;
            if (sum.workspaceUris && !cwd) {
              const pInfo = normalizeProjectInfo(sum.workspaceUris);
              cwd = pInfo.dir || cwd;
              project = pInfo.name || project;
            }
          }
        } catch {}
      }

      if (hasTr) {
        try {
          const lines = readTextFileBounded(trPath, MAX_TEXT_LOG_BYTES).split(/\r?\n/);
          for (const line of lines) {
            if (!line) continue;
            let o;
            try {
              o = JSON.parse(line);
            } catch {
              continue;
            }
            const stepType = String(o.type || "").toUpperCase();
            if ((stepType === "USER_INPUT" || stepType === "USER") && typeof o.content === "string") {
              if (!cwd) {
                const mCwd =
                  /Command Working Directory:\s*([^\r\n<]+)/i.exec(o.content) ||
                  /Active Workspaces:\s*\r?\n-\s*([^\r\n<]+)/i.exec(o.content);
                if (mCwd) {
                  cwd = mCwd[1].trim();
                  project = normalizeProjectInfo(cwd).name;
                }
              }
              const reqMatch = /<USER_REQUEST>([\s\S]*?)<\/USER_REQUEST>/i.exec(o.content);
              if (reqMatch) {
                pushUserTurn(reqMatch[1]);
              } else if (!o.content.includes("<SYSTEM_MESSAGE>")) {
                pushUserTurn(o.content);
              }
            } else if (stepType === "PLANNER_RESPONSE" || stepType === "MODEL" || stepType === "ASSISTANT") {
              const respTxt = o.response || o.text || o.content || "";
              if (typeof respTxt === "string" && respTxt.trim()) {
                const cp = cleanHandoffParagraph(respTxt, 420);
                if (cp) lastProgress = cp;
              }
              if (Array.isArray(o.tool_calls)) {
                for (const tc of o.tool_calls) {
                  const tn = String(tc?.name || "");
                  const args = tc?.args || {};
                  if (/write_file|edit_file|replace_file_content|multi_replace_file_content|fast_edit/i.test(tn)) {
                    addEditedFileCandidate(editedFiles, args.Path || args.TargetFile || args.file_path || args.path || "");
                  } else if (tn === "apply_patch") {
                    extractApplyPatchPaths(typeof args === "string" ? args : JSON.stringify(args), editedFiles);
                  }
                }
              }
            }
          }
        } catch {}
      }
      break;
    }
  } else if (normClient === "claude") {
    const files = src.claudeProjectsDirs.flatMap((d) => walkFilesBounded(d, (n) => n === `${rawId}.jsonl`, 2));
    if (files.length > 0) {
      found = true;
      const f = files[0];
      try {
        const customTitleFile = path.join(path.dirname(f), rawId, "custom-title.json");
        if (fs.existsSync(customTitleFile) && fs.statSync(customTitleFile).size <= MAX_JSON_FILE_BYTES) {
          const cj = JSON.parse(fs.readFileSync(customTitleFile, "utf8"));
          if (cj?.title) title = cleanSnippet(cj.title);
        }
      } catch {}
      try {
        const lines = readTextFileBounded(f, MAX_TEXT_LOG_BYTES).split(/\r?\n/);
        const seenIds = new Set();
        for (const line of lines) {
          if (!line) continue;
          let o;
          try {
            o = JSON.parse(line);
          } catch {
            continue;
          }
          if (o.cwd && !cwd) {
            cwd = String(o.cwd);
            project = normalizeProjectInfo(cwd).name;
          }
          if (o.type === "user") {
            const content = o.message?.content;
            const isToolRes = Array.isArray(content) && content.some((b) => b?.type === "tool_result");
            if (!isToolRes) {
              const txt =
                typeof content === "string"
                  ? content
                  : Array.isArray(content)
                    ? content
                        .filter((b) => b?.type === "text")
                        .map((b) => b.text)
                        .join(" ")
                    : "";
              pushUserTurn(txt);
            }
          } else if (o.type === "assistant" && o.message) {
            const msg = o.message;
            if (msg.model && msg.model !== "<synthetic>") model = String(msg.model);
            const u = msg.usage;
            if (u && (!msg.id || !seenIds.has(msg.id))) {
              if (msg.id) seenIds.add(msg.id);
              approxTokens +=
                (Number(u.input_tokens) || 0) +
                (Number(u.cache_read_input_tokens) || 0) +
                (Number(u.cache_creation_input_tokens) || 0) +
                (Number(u.output_tokens) || 0);
            }
            if (Array.isArray(msg.content)) {
              for (const blk of msg.content) {
                if (blk?.type === "text" && typeof blk.text === "string" && blk.text.trim()) {
                  const cp = cleanHandoffParagraph(blk.text, 420);
                  if (cp) lastProgress = cp;
                } else if (blk?.type === "tool_use") {
                  const tn = String(blk.name || "");
                  const inp = blk.input || {};
                  if (/^(?:Write|Edit|MultiEdit|NotebookEdit)$/i.test(tn) || /edit|write/i.test(tn)) {
                    addEditedFileCandidate(editedFiles, inp.file_path || inp.notebook_path || inp.path || "");
                  }
                }
              }
            }
          }
        }
      } catch {}
    }
  } else if (normClient === "codex") {
    const isRollout = (n) => n.endsWith(".jsonl") || n.endsWith(".jsonl.zst") || n.endsWith(".jsonl.zstd");
    const candidates = [
      ...src.codexSessionsDirs.flatMap((d) => walkFilesBounded(d, isRollout, 4)),
      ...src.codexArchivedSessionsDirs.flatMap((d) => walkFilesBounded(d, isRollout, 4)),
    ];
    let targetFile = candidates.find((f) => {
      const base = path.basename(f).replace(/\.jsonl(?:\.zstd?)?$/i, "");
      return base === rawId || base.endsWith(rawId) || base.includes(rawId);
    });
    if (!targetFile) {
      for (const f of candidates) {
        try {
          const isZ = f.endsWith(".zst") || f.endsWith(".zstd");
          const sample = isZ
            ? decompressZstdMultiFrame(fs.readFileSync(f), 64 * 1024).slice(0, 4096)
            : readTextFileBounded(f, 8192);
          const firstLine = sample.split(/\r?\n/)[0] || "";
          if (firstLine.includes(rawId)) {
            targetFile = f;
            break;
          }
        } catch {}
      }
    }
    if (targetFile) {
      found = true;
      try {
        const isZst = targetFile.endsWith(".zst") || targetFile.endsWith(".zstd");
        const rawText = isZst
          ? decompressZstdMultiFrame(fs.readFileSync(targetFile), MAX_TEXT_LOG_BYTES)
          : readTextFileBounded(targetFile, MAX_TEXT_LOG_BYTES);
        for (const line of rawText.split(/\r?\n/)) {
          if (!line) continue;
          let o;
          try {
            o = JSON.parse(line);
          } catch {
            continue;
          }
          const p = o.payload || {};
          if (o.type === "session_meta" || o.type === "turn_context") {
            if (p.cwd && !cwd) {
              cwd = String(p.cwd);
              project = normalizeProjectInfo(cwd).name;
            }
            if (p.model) model = String(p.model);
          } else if (o.type === "event_msg" && p.type === "token_count" && p.info?.total_token_usage) {
            const tot = Number(p.info.total_token_usage.total_tokens) || 0;
            if (tot > approxTokens) approxTokens = tot;
          } else if (o.type === "response_item") {
            if (p.type === "message" && p.role === "user" && Array.isArray(p.content)) {
              const txt = p.content
                .filter((c) => c?.type === "input_text" || c?.type === "text")
                .map((c) => c.text)
                .join(" ");
              if (txt && !txt.includes("# AGENTS.md") && !txt.includes("<environment_context>")) {
                pushUserTurn(txt);
              }
            } else if (p.type === "message" && p.role === "assistant" && Array.isArray(p.content)) {
              const txt = p.content
                .filter((c) => c?.type === "output_text" || c?.type === "text")
                .map((c) => c.text)
                .join(" ");
              const cp = cleanHandoffParagraph(txt, 420);
              if (cp) lastProgress = cp;
            } else if (p.type === "function_call" || p.type === "custom_tool_call") {
              const fn = String(p.name || "");
              const rawArg = typeof p.arguments === "string" ? p.arguments : typeof p.input === "string" ? p.input : JSON.stringify(p.arguments || p.input || {});
              if (fn === "apply_patch" || rawArg.includes("*** Update File:") || rawArg.includes("*** Add File:")) {
                extractApplyPatchPaths(rawArg, editedFiles);
              } else if (/write|edit/i.test(fn)) {
                try {
                  const parsed = JSON.parse(rawArg);
                  addEditedFileCandidate(editedFiles, parsed.file_path || parsed.path || parsed.Path || "");
                } catch {}
              }
            }
          }
        }
      } catch {}
    }
  } else if (normClient === "dsh") {
    const jsonPath = path.join(src.dshHome, "storages", "session_projcache", "sessions", `${rawId}.json`);
    if (fs.existsSync(jsonPath)) {
      found = true;
      try {
        const j = JSON.parse(fs.readFileSync(jsonPath, "utf8"));
        const rows = j?.record?.rows || {};
        const ident = j?.record?.identity || {};
        cwd = String(rows.workingDirectory?.val || ident?.cwd || "");
        project = normalizeProjectInfo(cwd).name;
        title = cleanSnippet(rows.title?.val || rows.titleInput?.val?.first?.text || "");
        model = String(rows.modelSelection?.val?.lastUsed?.model || "deepseek-chat");
        const tu = rows.tokenUsage?.val?.totals || {};
        approxTokens =
          (Number(tu.uncachedInputTokens) || 0) +
          (Number(tu.cacheReadTokens) || 0) +
          (Number(tu.cacheWriteTokens) || 0) +
          (Number(tu.outputTokens) || 0);
        const turnsArr = rows.turnOutline?.val?.turns;
        if (Array.isArray(turnsArr)) {
          for (const t of turnsArr) {
            if (t?.prompt) pushUserTurn(t.prompt);
            if (t?.response) {
              const cp = cleanHandoffParagraph(t.response, 420);
              if (cp) lastProgress = cp;
            }
          }
        }
        const sessBucketsDir = path.join(src.dshHome, "sessions");
        if (fs.existsSync(sessBucketsDir)) {
          const strippedId = rawId.replace(/^session-/, "");
          for (const bName of fs.readdirSync(sessBucketsDir)) {
            for (const cand of [rawId, strippedId]) {
              const zf = path.join(sessBucketsDir, bName, cand, "session.v4.jsonl.zstd");
              if (fs.existsSync(zf) && fs.statSync(zf).size <= 8 * 1024 * 1024) {
                const plain = decompressZstdMultiFrame(fs.readFileSync(zf), MAX_TEXT_LOG_BYTES);
                for (const line of plain.split(/\r?\n/)) {
                  if (!line || (!line.includes("file") && !line.includes("path"))) continue;
                  try {
                    const ev = JSON.parse(line);
                    const tName = String(ev?.data?.toolName || ev?.data?.name || "");
                    if (/write|edit|patch/i.test(tName)) {
                      const inp = ev?.data?.input || ev?.data?.args || {};
                      addEditedFileCandidate(editedFiles, inp.filePath || inp.file_path || inp.path || "");
                    }
                  } catch {}
                }
                break;
              }
            }
          }
        }
      } catch {}
    }
  } else if (normClient === "opencode") {
    if (DatabaseSync) {
      for (const dbPath of src.opencodeDbs) {
        if (!dbPath || !fs.existsSync(dbPath)) continue;
        let db = null;
        try {
          db = new DatabaseSync(dbPath, { readOnly: true, timeout: 250 });
          const sRow = db.prepare("SELECT id, directory, title FROM session WHERE id = ?").get(rawId);
          if (sRow) {
            found = true;
            cwd = String(sRow.directory || "");
            project = normalizeProjectInfo(cwd).name;
            title = cleanSnippet(sRow.title || "");

            const msgRoleById = new Map();
            const mRows = db.prepare("SELECT id, data FROM message WHERE session_id = ? ORDER BY time_created ASC").all(rawId);
            for (const m of mRows) {
              if (!m?.data) continue;
              try {
                const d = JSON.parse(m.data);
                msgRoleById.set(String(m.id), String(d.role || ""));
                if (d.role === "assistant") {
                  if (d.modelID) model = String(d.modelID);
                  const tok = d.tokens || {};
                  approxTokens +=
                    (Number(tok.input) || 0) +
                    (Number(tok.output) || 0) +
                    (Number(tok.cache?.read) || 0) +
                    (Number(tok.cache?.write) || 0);
                }
              } catch {}
            }

            const pRows = db.prepare("SELECT message_id, data FROM part WHERE session_id = ?").all(rawId);
            for (const pt of pRows) {
              if (!pt?.data) continue;
              try {
                const d = JSON.parse(pt.data);
                const role = msgRoleById.get(String(pt.message_id)) || "";
                if (d.type === "text" && typeof d.text === "string") {
                  if (role === "user") pushUserTurn(d.text);
                  else if (role === "assistant") {
                    const cp = cleanHandoffParagraph(d.text, 420);
                    if (cp) lastProgress = cp;
                  }
                } else if (d.type === "tool" && /edit|write|patch/i.test(String(d.tool || ""))) {
                  addEditedFileCandidate(editedFiles, d.state?.input?.filePath || d.state?.input?.file_path || d.state?.input?.path || "");
                }
              } catch {}
            }
          }
          db.close();
          db = null;
          if (found) break;
        } catch {
          try {
            if (db) db.close();
          } catch {}
        }
      }
    }
  } else if (normClient === "roo-code") {
    for (const tRoot of src.rooClineTaskDirs) {
      const taskDir = path.join(tRoot, rawId);
      const uiFile = path.join(taskDir, "ui_messages.json");
      if (!fs.existsSync(uiFile)) continue;
      found = true;
      try {
        const msgs = JSON.parse(fs.readFileSync(uiFile, "utf8"));
        if (Array.isArray(msgs)) {
          for (const m of msgs) {
            if ((m.say === "text" || m.say === "user_feedback") && typeof m.text === "string") pushUserTurn(m.text);
            else if (m.say === "completion_result" && typeof m.text === "string") {
              const cp = cleanHandoffParagraph(m.text, 420);
              if (cp) lastProgress = cp;
            } else if (m.say === "api_req_started" && typeof m.text === "string") {
              try {
                const info = JSON.parse(m.text);
                approxTokens +=
                  (Number(info.tokensIn) || 0) +
                  (Number(info.tokensOut) || 0) +
                  (Number(info.cacheReads) || 0) +
                  (Number(info.cacheWrites) || 0);
                if (info.model) model = String(info.model);
              } catch {}
            }
          }
        }
      } catch {}
      break;
    }
  } else if (["gemini", "pi", "qwen", "openclaw", "codebuddy", "kimi", "droid", "cursor"].includes(normClient)) {
    const dirMap = {
      gemini: src.geminiTmpDirs,
      pi: src.piSessionsDirs,
      qwen: src.qwenDirs,
      openclaw: src.openclawDirs,
      codebuddy: src.codebuddyDirs,
      kimi: src.kimiDirs,
      droid: src.droidDirs,
      cursor: src.cursorTranscriptDirs,
    };
    const baseDirs = dirMap[normClient] || [];
    const files = baseDirs.flatMap((d) =>
      walkFilesBounded(d, (n) => n === `${rawId}.json` || n === `${rawId}.jsonl` || n === `${rawId}.txt`, 4)
    );
    if (files.length > 0) {
      found = true;
      const f = files[0];
      try {
        const raw = f.endsWith(".json") || f.endsWith(".txt") ? fs.readFileSync(f, "utf8") : readTextFileBounded(f, MAX_TEXT_LOG_BYTES);
        if (f.endsWith(".txt")) {
          for (const line of raw.split(/\r?\n/)) {
            if (/^(?:user|human)\s*[:>]/i.test(line.trim())) pushUserTurn(line.replace(/^(?:user|human)\s*[:>]\s*/i, ""));
          }
        } else {
          const items = f.endsWith(".json")
            ? (() => {
                const j = JSON.parse(raw);
                if (j.cwd) {
                  cwd = String(j.cwd);
                  project = normalizeProjectInfo(cwd).name;
                }
                return Array.isArray(j.messages) ? j.messages : Array.isArray(j) ? j : [j];
              })()
            : raw
                .split(/\r?\n/)
                .filter(Boolean)
                .map((l) => {
                  try {
                    return JSON.parse(l);
                  } catch {
                    return null;
                  }
                })
                .filter(Boolean);
          for (const it of items) {
            if (!it || typeof it !== "object") continue;
            if (it.cwd && !cwd) {
              cwd = String(it.cwd);
              project = normalizeProjectInfo(cwd).name;
            }
            const role = String(it.role || it.type || it.message?.role || "").toLowerCase();
            const txt = extractGenericMessageText(it.content ?? it.message?.content ?? it.text ?? "");
            if (role === "user" || role === "human") pushUserTurn(txt);
            else if (role === "model" || role === "assistant") {
              const cp = cleanHandoffParagraph(txt, 420);
              if (cp) lastProgress = cp;
            }
            if (it.model || it.message?.model) model = String(it.model || it.message?.model);
            const u = it.usage || it.tokens || it.usageMetadata || it.message?.usage;
            if (u) {
              approxTokens +=
                (Number(u.input_tokens ?? u.input ?? u.prompt_tokens ?? u.promptTokenCount) || 0) +
                (Number(u.cache_read_input_tokens ?? u.cacheRead ?? u.cachedContentTokenCount ?? u.cached_tokens) || 0) +
                (Number(u.output_tokens ?? u.output ?? u.completion_tokens ?? u.candidatesTokenCount) || 0);
            }
          }
        }
      } catch {}
    }
  }

  if (!found) {
    return { ok: false, error: `未找到对应的本地会话记录 (${normClient}:${rawId})` };
  }

  const safeTitle = redactSensitiveText(title || userTimeline[0] || `${clientLabel} 会话 ${rawId.slice(0, 8)}`);
  const safeCwd = redactSensitiveText(cwd || "");
  const safeProject = redactSensitiveText(project || "未分组");
  const safeModel = redactSensitiveText(model || "未知模型");
  const editedList = [...editedFiles];

  let selectedTurns = userTimeline;
  let omittedTurns = 0;
  if (userTimeline.length > 12) {
    omittedTurns = userTimeline.length - 12;
    selectedTurns = [...userTimeline.slice(0, 3), `…（中间省略 ${omittedTurns} 轮常规交互）…`, ...userTimeline.slice(-9)];
  }

  const timelineMd =
    selectedTurns.length > 0
      ? selectedTurns.map((t, idx) => `${idx + 1}. ${t}`).join("\n")
      : `1. ${safeTitle}`;
  const filesMd =
    editedList.length > 0
      ? editedList.slice(0, 30).map((f) => `- \`${f}\``).join("\n")
      : "- （本会话未检出直接修改文件记录，以分析/检索或终端诊断为主）";
  const progressMd = lastProgress || "已完成前序探索或阶段操作，详见上方需求时间线与已修改文件。";

  const rawMarkdown = [
    `# 🔄 跨工具会话接力包 · ${safeTitle}`,
    "",
    `- **原客户端**：${clientLabel} (\`${normClient}\`)`,
    `- **项目 / 工作目录**：${safeProject}${safeCwd ? ` (\`${safeCwd}\`)` : ""}`,
    `- **原主力模型**：\`${safeModel}\``,
    `- **会话规模**：用户指令 ${userTimeline.length || 1} 轮 · 已改文件 ${editedList.length} 个 · 累计吞吐约 ${approxTokens.toLocaleString()} Tokens`,
    "",
    "## 1. 用户真实需求时间线",
    timelineMd,
    "",
    "## 2. 已修改与涉及文件",
    filesMd,
    "",
    "## 3. 最后进展快照",
    progressMd,
    "",
    "## 4. 新 Agent 接力执行指令",
    `请基于工作目录 ${safeCwd ? `\`${safeCwd}\`` : `「${safeProject}」`} 接续上述任务：先快速核对「已修改与涉及文件」的当前磁盘状态与 \`git status\`，不要重复已完成的工作，直接从「最后进展快照」处继续推进我的下一步指示。`,
  ].join("\n");

  const finalMarkdown = redactSensitiveText(rawMarkdown);

  return {
    ok: true,
    client: normClient,
    id: rawId,
    title: safeTitle,
    cwd: safeCwd,
    project: safeProject,
    model: safeModel,
    markdown: finalMarkdown,
    stats: {
      userTurns: userTimeline.length || 1,
      editedFilesCount: editedList.length,
      approxTokens: Math.round(approxTokens || 0),
    },
  };
}

// ============================================================================
// v2.3.0 Single-Session Token Waste & Prompt Cache Drop Replay Inspector
// ============================================================================
const DROP_REASON_LABELS = {
  first_turn: "首轮冷启动装载",
  model_switch: "中途切换模型",
  compaction: "上下文压缩重写",
  ttl_expiry: "跨轮超时 TTL 过期",
  prompt_or_tools_changed: "提示词或工具集变更",
};

function estimateTextTokensRough(raw) {
  if (raw == null) return 0;
  const s = typeof raw === "string" ? raw : JSON.stringify(raw);
  if (!s) return 0;
  return Math.max(1, Math.ceil(s.length / 3.6));
}

function summarizeToolTarget(toolName, argsObjOrStr) {
  let obj = argsObjOrStr;
  if (typeof obj === "string") {
    const trimmed = obj.trim();
    if (trimmed.startsWith("{") && trimmed.endsWith("}")) {
      try {
        obj = JSON.parse(trimmed);
      } catch {}
    } else {
      const patchMatch = /\*\*\*\s+(?:Update|Add|Delete)\s+File:\s*([^\r\n]+)/.exec(trimmed);
      if (patchMatch) return cleanSnippet(patchMatch[1].trim(), 120);
      return cleanSnippet(trimmed, 120);
    }
  }
  if (!obj || typeof obj !== "object") return cleanSnippet(String(toolName || "tool"), 80);

  const cmdCandidate =
    (Array.isArray(obj.cmd) ? obj.cmd.join(" ") : "") ||
    obj.CommandLine ||
    obj.command ||
    obj.cmd ||
    "";
  if (cmdCandidate) {
    return cleanSnippet(normalizeEscapedNewlines(String(cmdCandidate)), 120);
  }

  let pathCandidate =
    obj.file_path ||
    obj.filePath ||
    obj.Path ||
    obj.TargetFile ||
    obj.path ||
    obj.workdir ||
    obj.cwd ||
    obj.url ||
    obj.query ||
    obj.pattern ||
    "";
  if (typeof pathCandidate === "string" && pathCandidate.startsWith('"') && pathCandidate.endsWith('"')) {
    try {
      pathCandidate = JSON.parse(pathCandidate);
    } catch {}
  }
  if (pathCandidate) {
    return cleanSnippet(decodeWorkspaceUriToPath(String(pathCandidate)), 120);
  }
  return cleanSnippet(JSON.stringify(obj), 120);
}

function deepRedactStrings(val) {
  if (typeof val === "string") return redactSensitiveText(val);
  if (Array.isArray(val)) return val.map((item) => deepRedactStrings(item));
  if (val && typeof val === "object") {
    const out = {};
    for (const [k, v] of Object.entries(val)) {
      out[k] = deepRedactStrings(v);
    }
    return out;
  }
  return val;
}

function fmtTokShortCN(n) {
  const v = Number(n) || 0;
  if (v >= 1e6) return `${(v / 1e6).toFixed(1).replace(/\.0$/, "")}M`;
  if (v >= 1e3) return `${(v / 1e3).toFixed(1).replace(/\.0$/, "")}k`;
  return String(Math.round(v));
}

function extractRawSessionDetailForClient(normClient, rawId, src) {
  let found = false;
  let title = "";
  let cwd = "";
  let project = "未分组";
  let primaryModel = "";
  const rawTurns = [];
  const rawToolCalls = [];

  if (normClient === "claude") {
    const files = src.claudeProjectsDirs.flatMap((d) => walkFilesBounded(d, (n) => n === `${rawId}.jsonl`, 2));
    if (files.length > 0) {
      found = true;
      const f = files[0];
      try {
        const customTitleFile = path.join(path.dirname(f), rawId, "custom-title.json");
        if (fs.existsSync(customTitleFile) && fs.statSync(customTitleFile).size <= MAX_JSON_FILE_BYTES) {
          const cj = JSON.parse(fs.readFileSync(customTitleFile, "utf8"));
          if (cj?.title) title = cleanSnippet(cj.title);
        }
      } catch {}

      const lines = readTextFileBounded(f, MAX_TEXT_LOG_BYTES).split(/\r?\n/);
      const assistantTurnByMsgId = new Map();
      const toolByUseId = new Map();
      let pendingCompaction = false;
      let lastUserSnippet = "";

      for (const line of lines) {
        if (!line) continue;
        let o;
        try {
          o = JSON.parse(line);
        } catch {
          continue;
        }
        const tsMs = o.timestamp ? Date.parse(o.timestamp) : 0;
        if (o.cwd && !cwd) {
          cwd = String(o.cwd);
          project = normalizeProjectInfo(cwd).name;
        }
        if (o.type === "summary" || o.subtype === "compact_boundary" || o.isCompactSummary) {
          pendingCompaction = true;
          continue;
        }
        if (o.type === "user") {
          const content = o.message?.content;
          if (typeof content === "string") {
            if (/<summary>|context\s+was\s+compacted/i.test(content)) pendingCompaction = true;
            const snip = cleanSnippet(content, 110);
            if (snip && !snip.startsWith("# AGENTS.md")) {
              if (!title) title = snip;
              lastUserSnippet = snip;
            }
          } else if (Array.isArray(content)) {
            for (const blk of content) {
              if (!blk || typeof blk !== "object") continue;
              if (blk.type === "tool_result") {
                const useId = String(blk.tool_use_id || "");
                const outTokEst = estimateTextTokensRough(blk.content);
                const hitTool = useId ? toolByUseId.get(useId) : null;
                if (hitTool) {
                  hitTool.estimatedTokens += outTokEst;
                } else if (outTokEst > 0) {
                  rawToolCalls.push({
                    turn: Math.max(1, rawTurns.length),
                    tool: "tool_result",
                    target: cleanSnippet(typeof blk.content === "string" ? blk.content : JSON.stringify(blk.content || ""), 110),
                    estimatedTokens: outTokEst,
                  });
                }
              } else if (blk.type === "text" && typeof blk.text === "string") {
                if (/<summary>|context\s+was\s+compacted/i.test(blk.text)) pendingCompaction = true;
                const snip = cleanSnippet(blk.text, 110);
                if (snip && !snip.startsWith("# AGENTS.md")) {
                  if (!title) title = snip;
                  lastUserSnippet = snip;
                }
              }
            }
          }
        } else if (o.type === "assistant" && o.message) {
          const msg = o.message;
          const mName = String(msg.model || "");
          if (mName && mName !== "<synthetic>") primaryModel = mName;
          const u = msg.usage;
          const msgKey = String(msg.id || "");
          let turnEntry = msgKey ? assistantTurnByMsgId.get(msgKey) : null;

          if (!turnEntry && u) {
            const inTok = Number(u.input_tokens) || 0;
            const crTok = Number(u.cache_read_input_tokens) || 0;
            const cwTok = Number(u.cache_creation_input_tokens) || 0;
            const outTok = Number(u.output_tokens) || 0;
            if (inTok + crTok + cwTok + outTok > 0) {
              turnEntry = {
                timestampMs: tsMs || 0,
                model: mName && mName !== "<synthetic>" ? mName : primaryModel || "claude",
                input: inTok,
                cacheRead: crTok,
                cacheCreate: cwTok,
                output: outTok,
                compacted: pendingCompaction,
                preview: lastUserSnippet,
                seenToolIds: new Set(),
              };
              pendingCompaction = false;
              lastUserSnippet = "";
              rawTurns.push(turnEntry);
              if (msgKey) assistantTurnByMsgId.set(msgKey, turnEntry);
            }
          } else if (turnEntry && u) {
            turnEntry.input = Math.max(turnEntry.input, Number(u.input_tokens) || 0);
            turnEntry.cacheRead = Math.max(turnEntry.cacheRead, Number(u.cache_read_input_tokens) || 0);
            turnEntry.cacheCreate = Math.max(turnEntry.cacheCreate, Number(u.cache_creation_input_tokens) || 0);
            turnEntry.output = Math.max(turnEntry.output, Number(u.output_tokens) || 0);
            if (tsMs > turnEntry.timestampMs) turnEntry.timestampMs = tsMs;
          }

          if (Array.isArray(msg.content)) {
            const curTurnNo = Math.max(1, rawTurns.length);
            for (const blk of msg.content) {
              if (!blk || typeof blk !== "object") continue;
              if (blk.type === "tool_use") {
                const tid = String(blk.id || "");
                if (turnEntry && tid && turnEntry.seenToolIds.has(tid)) continue;
                if (turnEntry && tid) turnEntry.seenToolIds.add(tid);
                const tName = String(blk.name || "tool");
                const target = summarizeToolTarget(tName, blk.input || {});
                const inEst = estimateTextTokensRough(blk.input);
                const tRec = {
                  turn: curTurnNo,
                  tool: tName,
                  target,
                  estimatedTokens: inEst,
                };
                rawToolCalls.push(tRec);
                if (tid) toolByUseId.set(tid, tRec);
                if (turnEntry && !turnEntry.preview) {
                  turnEntry.preview = `${tName}: ${target}`;
                }
              } else if (blk.type === "text" && typeof blk.text === "string" && turnEntry && !turnEntry.preview) {
                turnEntry.preview = cleanSnippet(blk.text, 110);
              }
            }
          }
        }
      }
    }
  } else if (normClient === "codex") {
    const matchCodex = (name) => {
      if (!name.endsWith(".jsonl") && !name.endsWith(".jsonl.zst") && !name.endsWith(".jsonl.zstd")) return false;
      const base = name.replace(/\.jsonl(?:\.zstd?)?$/i, "");
      return base === rawId || base.endsWith(`-${rawId}`) || base.includes(rawId);
    };
    const candidates = [
      ...src.codexSessionsDirs.flatMap((d) => walkFilesBounded(d, matchCodex, 4)),
      ...src.codexArchivedSessionsDirs.flatMap((d) => walkFilesBounded(d, matchCodex, 4)),
    ];
    for (const f of candidates) {
      let rawText = "";
      try {
        if (f.endsWith(".zst") || f.endsWith(".zstd")) {
          const st = fs.statSync(f);
          if (st.size > 0 && st.size <= MAX_ZSTD_FILE_BYTES) {
            rawText = decompressZstdMultiFrame(fs.readFileSync(f), MAX_TEXT_LOG_BYTES);
          }
        } else {
          rawText = readTextFileBounded(f, MAX_TEXT_LOG_BYTES);
        }
      } catch {}
      if (!rawText) continue;

      const base = path.basename(f).replace(/\.jsonl(?:\.zstd?)?$/i, "");
      const lines = rawText.split(/\r?\n/);
      let matchedMeta = base === rawId || base.endsWith(`-${rawId}`);
      if (!matchedMeta) {
        for (let i = 0; i < Math.min(8, lines.length); i++) {
          if (lines[i] && lines[i].includes(rawId)) {
            matchedMeta = true;
            break;
          }
        }
      }
      if (!matchedMeta) continue;
      found = true;

      const callById = new Map();
      let curModel = "gpt-5.4";
      let pendingCompaction = false;
      let pendingPreview = "";
      let prevTot = 0;
      let prevCumIn = 0;
      let prevCumCached = 0;
      let prevCumCw = 0;
      let prevCumOut = 0;

      for (const line of lines) {
        if (!line) continue;
        let o;
        try {
          o = JSON.parse(line);
        } catch {
          continue;
        }
        const tsMs = o.timestamp ? Date.parse(o.timestamp) : 0;
        const p = o.payload || {};

        if (o.type === "session_meta" || o.type === "turn_context") {
          if (p.cwd && !cwd) {
            cwd = String(p.cwd);
            project = normalizeProjectInfo(cwd).name;
          }
          if (p.model) {
            curModel = String(p.model);
            primaryModel = curModel;
          }
        } else if (o.type === "compacted" || (o.type === "event_msg" && /compact/i.test(String(p.type || "")))) {
          pendingCompaction = true;
        } else if (o.type === "response_item") {
          if (p.type === "message" && p.role === "user" && Array.isArray(p.content)) {
            const txt = p.content
              .filter((c) => c?.type === "input_text" || c?.type === "text")
              .map((c) => c.text)
              .join(" ");
            if (txt && !txt.includes("# AGENTS.md") && !txt.includes("<environment_context>")) {
              const snip = cleanSnippet(txt, 110);
              if (snip) {
                if (!title) title = snip;
                pendingPreview = snip;
              }
            }
          } else if (p.type === "function_call" || p.type === "custom_tool_call") {
            const tName = String(p.name || "tool");
            const rawArgs = p.arguments ?? p.input ?? {};
            const target = summarizeToolTarget(tName, rawArgs);
            const tRec = {
              turn: rawTurns.length + 1,
              tool: tName,
              target,
              estimatedTokens: estimateTextTokensRough(rawArgs),
            };
            rawToolCalls.push(tRec);
            if (p.call_id) callById.set(String(p.call_id), tRec);
            if (!pendingPreview) pendingPreview = `${tName}: ${target}`;
          } else if (p.type === "function_call_output" || p.type === "custom_tool_call_output") {
            const outTokEst = estimateTextTokensRough(p.output);
            const hit = p.call_id ? callById.get(String(p.call_id)) : null;
            if (hit) {
              hit.estimatedTokens += outTokEst;
            } else if (outTokEst > 0) {
              rawToolCalls.push({
                turn: Math.max(1, rawTurns.length),
                tool: "tool_output",
                target: cleanSnippet(String(p.output || ""), 110),
                estimatedTokens: outTokEst,
              });
            }
          }
        } else if (o.type === "event_msg" && p.type === "token_count" && p.info) {
          const tu = p.info.total_token_usage || {};
          const tot = Number(tu.total_tokens) || 0;
          if (tot > 0 && tot === prevTot) continue;
          const lu = p.info.last_token_usage;
          let inTok = 0;
          let crTok = 0;
          let cwTok = 0;
          let outTok = 0;
          if (lu) {
            const rawIn = Number(lu.input_tokens) || 0;
            crTok = Number(lu.cached_input_tokens) || 0;
            inTok = Math.max(0, rawIn - crTok);
            cwTok = Number(lu.cache_write_input_tokens) || 0;
            outTok = Number(lu.output_tokens) || 0;
          } else if (tot > prevTot) {
            const dRawIn = Math.max(0, (Number(tu.input_tokens) || 0) - prevCumIn);
            crTok = Math.max(0, (Number(tu.cached_input_tokens) || 0) - prevCumCached);
            inTok = Math.max(0, dRawIn - crTok);
            cwTok = Math.max(0, (Number(tu.cache_write_input_tokens) || 0) - prevCumCw);
            outTok = Math.max(0, (Number(tu.output_tokens) || 0) - prevCumOut);
          }
          if (tot > prevTot) {
            prevTot = tot;
            prevCumIn = Number(tu.input_tokens) || prevCumIn;
            prevCumCached = Number(tu.cached_input_tokens) || prevCumCached;
            prevCumCw = Number(tu.cache_write_input_tokens) || prevCumCw;
            prevCumOut = Number(tu.output_tokens) || prevCumOut;
          }
          if (inTok + crTok + cwTok + outTok > 0) {
            rawTurns.push({
              timestampMs: tsMs || 0,
              model: curModel || primaryModel || "gpt-5.4",
              input: inTok,
              cacheRead: crTok,
              cacheCreate: cwTok,
              output: outTok,
              compacted: pendingCompaction,
              preview: pendingPreview,
            });
            pendingCompaction = false;
            pendingPreview = "";
          }
        }
      }
      break;
    }
  } else if (normClient === "antigravity") {
    for (const ag of src.antigravityDirs) {
      const dbPath = path.join(ag.convDir, `${rawId}.db`);
      const trPath = path.join(ag.brainDir, rawId, ".system_generated", "logs", "transcript.jsonl");
      const hasDb = fs.existsSync(dbPath);
      const hasTr = fs.existsSync(trPath);
      if (!hasDb && !hasTr) continue;
      found = true;

      const dbTurns = [];
      if (hasDb && DatabaseSync) {
        let db = null;
        try {
          db = new DatabaseSync(dbPath, { readOnly: true, timeout: 150 });
          const sumMap = readAntigravitySummariesMap(path.dirname(ag.convDir));
          const sum = sumMap.get(rawId);
          if (sum) {
            if (sum.title) title = sum.title;
            if (sum.workspaceUris) {
              const pInfo = normalizeProjectInfo(sum.workspaceUris);
              cwd = pInfo.dir || cwd;
              project = pInfo.name || project;
            }
          }
          const tables = new Set(db.prepare("SELECT name FROM sqlite_master WHERE type='table'").all().map((r) => r.name));
          if (tables.has("gen_metadata")) {
            const gmRows = db.prepare("SELECT idx, data FROM gen_metadata ORDER BY idx ASC").all();
            for (const row of gmRows) {
              if (!row?.data) continue;
              const top = parseProtoAll(row.data);
              const chat = parseProtoAll(getField(top, 1)?.buf);
              const usage = parseProtoAll(getField(chat, 4)?.buf);
              if (!usage.length) continue;
              const inTok = getField(usage, 2)?.v || 0;
              const outTok = getField(usage, 3)?.v || 0;
              const crTok = getField(usage, 5)?.v || 0;
              if (inTok + crTok + outTok <= 0) continue;
              const slug = fieldToStr(getField(chat, 19));
              const mLabel = fieldToStr(getField(chat, 21)) || slug || "gemini-4";
              primaryModel = mLabel;
              dbTurns.push({
                timestampMs: 0,
                model: mLabel,
                input: inTok,
                cacheRead: crTok,
                cacheCreate: 0,
                output: outTok,
                compacted: false,
                preview: "",
              });
            }
          }
          db.close();
          db = null;
        } catch {
          try {
            if (db) db.close();
          } catch {}
        }
      }

      const trTurns = [];
      if (hasTr) {
        try {
          const lines = readTextFileBounded(trPath, MAX_TEXT_LOG_BYTES).split(/\r?\n/);
          let pendingUser = "";
          let pendingCompaction = false;
          let activeBatchTools = [];
          let batchIdx = 0;

          for (const line of lines) {
            if (!line) continue;
            let o;
            try {
              o = JSON.parse(line);
            } catch {
              continue;
            }
            const tsMs = o.created_at ? Date.parse(o.created_at) : 0;
            const stepType = String(o.type || "").toUpperCase();
            if (stepType === "USER_INPUT" || stepType === "USER" || stepType === "SYSTEM_MESSAGE") {
              const txt = String(o.content || "");
              if (/CONTEXT_SUMMARY|truncated\s+to\s+fit\s+within\s+the\s+context\s+window/i.test(txt)) {
                pendingCompaction = true;
              }
              if (!cwd) {
                const mCwd =
                  /Command Working Directory:\s*([^\r\n<]+)/i.exec(txt) ||
                  /Active Workspaces:\s*\r?\n-\s*([^\r\n<]+)/i.exec(txt);
                if (mCwd) {
                  cwd = mCwd[1].trim();
                  project = normalizeProjectInfo(cwd).name;
                }
              }
              const reqMatch = /<USER_REQUEST>([\s\S]*?)<\/USER_REQUEST>/i.exec(txt);
              if (reqMatch) {
                const snip = cleanSnippet(reqMatch[1], 110);
                if (snip) {
                  if (!title) title = snip;
                  pendingUser = snip;
                }
              }
            } else if (stepType === "PLANNER_RESPONSE" || stepType === "MODEL" || stepType === "ASSISTANT") {
              const mLabel = String(o.model || primaryModel || "gemini-4");
              if (o.model) primaryModel = mLabel;
              const inTok = Number(o.input_tokens) || 0;
              const crTok = Number(o.cache_read_tokens) || 0;
              const cwTok = Number(o.cache_creation_tokens || o.cache_write_tokens) || 0;
              const outTok = Number(o.output_tokens) || 0;

              activeBatchTools = [];
              batchIdx = 0;
              const curTurnNo = Math.max(1, trTurns.length + 1);
              let toolPreview = "";

              if (Array.isArray(o.tool_calls)) {
                for (const tc of o.tool_calls) {
                  const tName = String(tc?.name || "").trim();
                  if (!tName) continue;
                  const target = summarizeToolTarget(tName, tc.args || {});
                  const tRec = {
                    turn: curTurnNo,
                    tool: tName,
                    target,
                    estimatedTokens: estimateTextTokensRough(tc.args),
                  };
                  rawToolCalls.push(tRec);
                  activeBatchTools.push(tRec);
                  if (!toolPreview) toolPreview = `${tName}: ${target}`;
                }
              }

              trTurns.push({
                timestampMs: tsMs || 0,
                model: mLabel,
                input: inTok,
                cacheRead: crTok,
                cacheCreate: cwTok,
                output: outTok,
                compacted: pendingCompaction,
                preview: pendingUser || toolPreview || cleanSnippet(o.response || o.content || "", 110),
              });
              pendingUser = "";
              pendingCompaction = false;
            } else if (stepType === "GENERIC" && activeBatchTools.length > 0) {
              const targetTool = activeBatchTools[Math.min(batchIdx, activeBatchTools.length - 1)];
              batchIdx += 1;
              if (targetTool && o.content) {
                targetTool.estimatedTokens += estimateTextTokensRough(o.content);
              }
            }
          }
        } catch {}
      }

      const trHasTokens = trTurns.some((t) => t.input + t.cacheRead + t.output > 0);
      if (trHasTokens) {
        rawTurns.push(...trTurns.filter((t) => t.input + t.cacheRead + t.output > 0));
      } else if (dbTurns.length > 0) {
        for (let i = 0; i < dbTurns.length; i++) {
          const dt = dbTurns[i];
          const tt = trTurns[i];
          if (tt) {
            dt.timestampMs = tt.timestampMs || dt.timestampMs;
            dt.preview = tt.preview || dt.preview;
            dt.compacted = Boolean(tt.compacted);
          }
          rawTurns.push(dt);
        }
      }
      break;
    }
  } else if (normClient === "opencode") {
    if (DatabaseSync) {
      for (const dbPath of src.opencodeDbs) {
        if (!dbPath || !fs.existsSync(dbPath)) continue;
        let db = null;
        try {
          db = new DatabaseSync(dbPath, { readOnly: true, timeout: 200 });
          const sRow = db.prepare("SELECT id, directory, title FROM session WHERE id = ?").get(rawId);
          if (sRow) {
            found = true;
            cwd = String(sRow.directory || "");
            project = normalizeProjectInfo(cwd).name;
            title = cleanSnippet(sRow.title || "");

            const mRows = db
              .prepare("SELECT id, time_created, data FROM message WHERE session_id = ? ORDER BY time_created ASC")
              .all(rawId);
            const turnIndexByMsgId = new Map();
            let pendingCompaction = false;

            for (const m of mRows) {
              if (!m?.data) continue;
              try {
                const d = JSON.parse(m.data);
                if (d.summary === true) pendingCompaction = true;
                if (d.role === "assistant" && d.tokens) {
                  const inTok = Number(d.tokens.input) || 0;
                  const crTok = Number(d.tokens.cache?.read) || 0;
                  const cwTok = Number(d.tokens.cache?.write) || 0;
                  const outTok = Number(d.tokens.output) || 0;
                  if (inTok + crTok + cwTok + outTok > 0) {
                    if (d.modelID) primaryModel = String(d.modelID);
                    rawTurns.push({
                      timestampMs: Number(m.time_created) || Number(d.time?.created) || 0,
                      model: String(d.modelID || primaryModel || "opencode"),
                      input: inTok,
                      cacheRead: crTok,
                      cacheCreate: cwTok,
                      output: outTok,
                      compacted: pendingCompaction,
                      preview: "",
                    });
                    pendingCompaction = false;
                    turnIndexByMsgId.set(String(m.id), rawTurns.length);
                  }
                }
              } catch {}
            }

            const pRows = db.prepare("SELECT message_id, data FROM part WHERE session_id = ?").all(rawId);
            for (const pt of pRows) {
              if (!pt?.data) continue;
              try {
                const d = JSON.parse(pt.data);
                const tNo = turnIndexByMsgId.get(String(pt.message_id)) || Math.max(1, rawTurns.length);
                if (d.type === "tool" && d.tool) {
                  const tName = String(d.tool);
                  const target = summarizeToolTarget(tName, d.state?.input || {});
                  const est =
                    estimateTextTokensRough(d.state?.input) + estimateTextTokensRough(d.state?.output);
                  rawToolCalls.push({
                    turn: tNo,
                    tool: tName,
                    target,
                    estimatedTokens: Math.max(1, est),
                  });
                  const turnObj = rawTurns[tNo - 1];
                  if (turnObj && !turnObj.preview) turnObj.preview = `${tName}: ${target}`;
                } else if (d.type === "text" && typeof d.text === "string") {
                  const turnObj = rawTurns[tNo - 1];
                  if (turnObj && !turnObj.preview) turnObj.preview = cleanSnippet(d.text, 110);
                }
              } catch {}
            }
          }
          db.close();
          db = null;
          if (found) break;
        } catch {
          try {
            if (db) db.close();
          } catch {}
        }
      }
    }
  } else if (normClient === "dsh") {
    const pcPath = path.join(src.dshHome, "storages", "session_projcache", "sessions", `${rawId}.json`);
    if (fs.existsSync(pcPath)) {
      found = true;
      try {
        const j = JSON.parse(fs.readFileSync(pcPath, "utf8"));
        const rows = j?.record?.rows || {};
        cwd = String(rows.workingDirectory?.val || j?.record?.identity?.cwd || "");
        project = normalizeProjectInfo(cwd).name;
        title = cleanSnippet(rows.title?.val || rows.titleInput?.val?.first?.text || "");
        primaryModel = String(rows.modelSelection?.val?.lastUsed?.model || "deepseek-chat");
        const tu = rows.tokenUsage?.val?.totals || {};
        const totIn = Number(tu.uncachedInputTokens) || 0;
        const totCr = Number(tu.cacheReadTokens) || 0;
        const totCw = Number(tu.cacheWriteTokens) || 0;
        const totOut = Number(tu.outputTokens) || 0;
        const outlineTurns = Array.isArray(rows.turnOutline?.val?.turns) ? rows.turnOutline.val.turns : [];
        const n = Math.max(1, outlineTurns.length);
        for (let i = 0; i < n; i++) {
          const ot = outlineTurns[i] || {};
          rawTurns.push({
            timestampMs: Number(ot.timestamp || rows.timeContext?.val?.lastMessageTime) || 0,
            model: String(ot.model || primaryModel || "deepseek-chat"),
            input: Math.round(totIn / n),
            cacheRead: Math.round(totCr / n),
            cacheCreate: Math.round(totCw / n),
            output: Math.round(totOut / n),
            compacted: false,
            preview: cleanSnippet(ot.prompt || ot.response || title, 110),
          });
        }
      } catch {}
    }
  } else if (normClient === "roo-code") {
    for (const tRoot of src.rooClineTaskDirs) {
      const taskDir = path.join(tRoot, rawId);
      const uiFile = path.join(taskDir, "ui_messages.json");
      if (!fs.existsSync(uiFile)) continue;
      found = true;
      try {
        const msgs = JSON.parse(fs.readFileSync(uiFile, "utf8"));
        let pendingUser = "";
        if (Array.isArray(msgs)) {
          for (const m of msgs) {
            if (!m || typeof m !== "object") continue;
            if ((m.say === "text" || m.say === "user_feedback") && typeof m.text === "string") {
              const snip = cleanSnippet(m.text, 110);
              if (snip) {
                if (!title) title = snip;
                pendingUser = snip;
              }
            } else if (m.say === "api_req_started" && typeof m.text === "string") {
              try {
                const info = JSON.parse(m.text);
                const inTok = Number(info.tokensIn) || 0;
                const outTok = Number(info.tokensOut) || 0;
                const crTok = Number(info.cacheReads) || 0;
                const cwTok = Number(info.cacheWrites) || 0;
                if (inTok + outTok + crTok + cwTok > 0) {
                  if (info.model) primaryModel = String(info.model);
                  rawTurns.push({
                    timestampMs: Number(m.ts) || 0,
                    model: String(info.model || primaryModel || "roo-code"),
                    input: inTok,
                    cacheRead: crTok,
                    cacheCreate: cwTok,
                    output: outTok,
                    compacted: false,
                    preview: pendingUser,
                  });
                  pendingUser = "";
                }
              } catch {}
            }
          }
        }
      } catch {}
      break;
    }
  } else if (["gemini", "pi", "qwen", "openclaw", "codebuddy", "kimi", "droid", "cursor"].includes(normClient)) {
    const dirMap = {
      gemini: src.geminiTmpDirs,
      pi: src.piSessionsDirs,
      qwen: src.qwenDirs,
      openclaw: src.openclawDirs,
      codebuddy: src.codebuddyDirs,
      kimi: src.kimiDirs,
      droid: src.droidDirs,
      cursor: src.cursorTranscriptDirs,
    };
    const baseDirs = dirMap[normClient] || [];
    const files = baseDirs.flatMap((d) =>
      walkFilesBounded(d, (n) => n === `${rawId}.json` || n === `${rawId}.jsonl` || n === `${rawId}.txt`, 4)
    );
    if (files.length > 0) {
      found = true;
      const f = files[0];
      try {
        const raw = f.endsWith(".json") || f.endsWith(".txt") ? fs.readFileSync(f, "utf8") : readTextFileBounded(f, MAX_TEXT_LOG_BYTES);
        if (!f.endsWith(".txt")) {
          const items = f.endsWith(".json")
            ? (() => {
                const j = JSON.parse(raw);
                if (j.cwd) {
                  cwd = String(j.cwd);
                  project = normalizeProjectInfo(cwd).name;
                }
                return Array.isArray(j.messages) ? j.messages : Array.isArray(j) ? j : [j];
              })()
            : raw
                .split(/\r?\n/)
                .filter(Boolean)
                .map((l) => {
                  try {
                    return JSON.parse(l);
                  } catch {
                    return null;
                  }
                })
                .filter(Boolean);

          let pendingUser = "";
          for (const it of items) {
            if (!it || typeof it !== "object") continue;
            if (it.cwd && !cwd) {
              cwd = String(it.cwd);
              project = normalizeProjectInfo(cwd).name;
            }
            const role = String(it.role || it.type || it.message?.role || "").toLowerCase();
            const tsMs = it.timestamp ? Date.parse(it.timestamp) : 0;
            const txt = extractGenericMessageText(it.content ?? it.message?.content ?? it.text ?? "");
            if (role === "user" || role === "human") {
              const snip = cleanSnippet(txt, 110);
              if (snip) {
                if (!title) title = snip;
                pendingUser = snip;
              }
            }
            if (Array.isArray(it.toolCalls || it.tool_calls || it.message?.tool_calls)) {
              for (const tc of it.toolCalls || it.tool_calls || it.message?.tool_calls) {
                const tName = String(tc?.name || tc?.function?.name || "tool");
                const tArgs = tc?.args ?? tc?.input ?? tc?.function?.arguments ?? {};
                rawToolCalls.push({
                  turn: rawTurns.length + 1,
                  tool: tName,
                  target: summarizeToolTarget(tName, tArgs),
                  estimatedTokens: estimateTextTokensRough(tArgs) + estimateTextTokensRough(tc?.result || tc?.output || ""),
                });
              }
            }
            const u = it.usage || it.tokens || it.usageMetadata || it.message?.usage;
            if (u) {
              const crTok =
                Number(
                  u.cache_read_input_tokens ??
                    u.cacheRead ??
                    u.cachedContentTokenCount ??
                    u.cached_tokens ??
                    u.prompt_tokens_details?.cached_tokens
                ) || 0;
              const rawPrompt = Number(u.input_tokens ?? u.input ?? u.prompt_tokens ?? u.promptTokenCount) || 0;
              const inTok = (u.promptTokenCount !== undefined || u.prompt_tokens !== undefined) && crTok > 0 ? Math.max(0, rawPrompt - crTok) : rawPrompt;
              const cwTok = Number(u.cache_creation_input_tokens ?? u.cacheWrite) || 0;
              const outTok = Number(u.output_tokens ?? u.output ?? u.completion_tokens ?? u.candidatesTokenCount) || 0;
              if (inTok + crTok + cwTok + outTok > 0) {
                if (it.model || it.message?.model) primaryModel = String(it.model || it.message?.model);
                rawTurns.push({
                  timestampMs: tsMs || 0,
                  model: String(it.model || it.message?.model || primaryModel || normClient),
                  input: inTok,
                  cacheRead: crTok,
                  cacheCreate: cwTok,
                  output: outTok,
                  compacted: false,
                  preview: pendingUser || cleanSnippet(txt, 110),
                });
                pendingUser = "";
              }
            }
          }
        }
      } catch {}
    }
  }

  return { found, client: normClient, title, cwd, project, primaryModel, rawTurns, rawToolCalls };
}

export function inspectSessionDetail(sessionIdOrOpts, optsArg = {}) {
  const isObjCall = typeof sessionIdOrOpts === "object" && sessionIdOrOpts !== null;
  const opts = isObjCall ? sessionIdOrOpts : optsArg || {};
  const rawId = String(
    isObjCall ? opts.id || opts.sessionId || "" : sessionIdOrOpts || opts.id || opts.sessionId || ""
  ).trim();
  const rawSource = String(opts.source || opts.client || "").trim();
  const normSource = normalizeClientSlug(rawSource);

  if (!rawId || rawId.includes("\0") || rawId.includes("..") || /[\\/]/.test(rawId)) {
    return { ok: false, error: "无效的会话 ID" };
  }
  if (normSource === "__invalid__") {
    return { ok: false, error: `不支持的客户端数据源: ${redactSensitiveText(rawSource)}` };
  }

  const src = discoverClientSources(opts.customHome || "", Array.isArray(opts.extraDirs) ? opts.extraDirs : []);
  const probeOrder = normSource
    ? [normSource]
    : ["antigravity", "claude", "codex", "opencode", "cursor", "roo-code", "gemini", "qwen", "openclaw", "codebuddy", "kimi", "droid", "pi"];

  let extracted = null;
  for (const cand of probeOrder) {
    const res = extractRawSessionDetailForClient(cand, rawId, src);
    if (res.found) {
      extracted = res;
      break;
    }
  }

  if (!extracted || !extracted.found) {
    return {
      ok: false,
      error: `未找到对应的本地会话记录 (${redactSensitiveText(normSource || "auto")}:${redactSensitiveText(rawId)})`,
    };
  }

  const clientInfo = CLIENT_CATALOG.find((c) => c.id === extracted.client);
  const clientLabel = clientInfo ? clientInfo.label : extracted.client;

  const turns = [];
  let sumIn = 0;
  let sumCr = 0;
  let sumCw = 0;
  let sumOut = 0;
  let peakCtx = 0;
  let sumCostUsd = 0;
  let sumWasteUsd = 0;
  let wastedUncachedTokens = 0;
  let dropCount = 0;

  for (let i = 0; i < extracted.rawTurns.length; i++) {
    const rt = extracted.rawTurns[i];
    const input = Math.max(0, Math.round(Number(rt.input) || 0));
    const cacheRead = Math.max(0, Math.round(Number(rt.cacheRead) || 0));
    const cacheCreate = Math.max(0, Math.round(Number(rt.cacheCreate) || 0));
    const output = Math.max(0, Math.round(Number(rt.output) || 0));
    const uncached = input + cacheCreate;
    const contextTokens = uncached + cacheRead;
    const totalTokens = contextTokens + output;
    const cacheHitRate = contextTokens > 0 ? Number(((cacheRead * 100) / contextTokens).toFixed(1)) : 0;

    const prev = i > 0 ? turns[i - 1] : null;
    const deltaHitRate = prev ? Number((cacheHitRate - prev.cacheHitRate).toFixed(1)) : 0;
    const tsMs = Number(rt.timestampMs) || 0;
    const gapSec =
      prev && tsMs > 0 && prev.timestampMs > 0 && tsMs >= prev.timestampMs
        ? Math.round((tsMs - prev.timestampMs) / 1000)
        : 0;
    const model = String(rt.model || extracted.primaryModel || extracted.client);

    let dropFlag = false;
    let dropReason = "";

    if (i === 0) {
      if (uncached >= 50000 && cacheHitRate < 50) {
        dropFlag = true;
        dropReason = "first_turn";
      } else if (cacheHitRate < 50) {
        dropReason = "first_turn";
      }
    } else if (prev) {
      const prevUncached = prev.input + prev.cacheCreate;
      const ratePlunge =
        prev.cacheHitRate - cacheHitRate >= 25 && (contextTokens >= 2000 || prev.contextTokens >= 2000);
      const uncachedSpike = uncached - prevUncached >= 50000 || (uncached >= 50000 && cacheHitRate < 50);
      if (ratePlunge || uncachedSpike) {
        dropFlag = true;
        if (prev.model && model && prev.model !== model) {
          dropReason = "model_switch";
        } else if (rt.compacted || (prev.contextTokens >= 16000 && contextTokens > 0 && contextTokens < prev.contextTokens * 0.68)) {
          dropReason = "compaction";
        } else if (gapSec >= 300) {
          dropReason = "ttl_expiry";
        } else {
          dropReason = "prompt_or_tools_changed";
        }
      }
    }

    const turnCost = calcCostUsd(uncached, cacheRead, output, model);
    let turnWastedTok = 0;
    let turnWasteUsd = 0;
    if (dropFlag) {
      dropCount += 1;
      if (i === 0) {
        turnWastedTok = Math.max(0, uncached - 35000);
      } else if (prev) {
        const expectedCached = Math.round(prev.contextTokens * (Math.max(65, prev.cacheHitRate) / 100));
        const missedCache = Math.max(0, expectedCached - cacheRead);
        const spikeDelta = Math.max(0, uncached - (prev.input + prev.cacheCreate));
        turnWastedTok = Math.min(uncached, Math.max(missedCache, spikeDelta));
      }
      turnWasteUsd = Math.max(0, calcCostUsd(turnWastedTok, 0, 0, model) - calcCostUsd(0, turnWastedTok, 0, model));
      wastedUncachedTokens += turnWastedTok;
      sumWasteUsd += turnWasteUsd;
    }

    sumIn += input;
    sumCr += cacheRead;
    sumCw += cacheCreate;
    sumOut += output;
    sumCostUsd += turnCost;
    if (contextTokens > peakCtx) peakCtx = contextTokens;

    turns.push({
      turn: i + 1,
      timestampMs: tsMs,
      timestamp: tsMs > 0 ? new Date(tsMs).toISOString() : "",
      gapSec,
      model,
      prevModel: prev && dropReason === "model_switch" ? prev.model : "",
      input,
      cacheRead,
      cacheCreate,
      output,
      contextTokens,
      totalTokens,
      cacheHitRate,
      deltaHitRate,
      dropFlag,
      dropReason,
      dropReasonLabel: dropReason ? DROP_REASON_LABELS[dropReason] || dropReason : "",
      wastedTokens: turnWastedTok,
      costUsd: Number(turnCost.toFixed(4)),
      wastedCostUsd: Number(turnWasteUsd.toFixed(4)),
      preview: cleanSnippet(rt.preview || "", 120),
    });
  }

  const totalToolContextTokens = extracted.rawToolCalls.reduce((acc, t) => acc + (Number(t.estimatedTokens) || 0), 0);
  const topToolWaste = extracted.rawToolCalls
    .slice()
    .sort((a, b) => (b.estimatedTokens || 0) - (a.estimatedTokens || 0))
    .slice(0, 10)
    .map((item, idx) => {
      const est = Math.max(1, Math.round(Number(item.estimatedTokens) || 1));
      const sharePct =
        totalToolContextTokens > 0 ? Number(((est * 100) / totalToolContextTokens).toFixed(1)) : 0;
      const safeTarget = cleanSnippet(item.target || "", 130);
      return {
        rank: idx + 1,
        turn: item.turn || 1,
        tool: String(item.tool || "tool"),
        target: safeTarget,
        summary: safeTarget,
        estimatedTokens: est,
        sharePct,
      };
    });

  // Aggregate by tool name for actionable tool-filtering recommendations
  const byToolStats = new Map();
  for (const tc of extracted.rawToolCalls) {
    const k = String(tc.tool || "tool");
    const cur = byToolStats.get(k) || { tool: k, count: 0, tokens: 0 };
    cur.count += 1;
    cur.tokens += Math.max(1, Math.round(Number(tc.estimatedTokens) || 1));
    byToolStats.set(k, cur);
  }
  const heavyToolGroups = [...byToolStats.values()].sort((a, b) => b.tokens - a.tokens);

  const recommendations = [];
  for (const t of turns) {
    if (!t.dropFlag) continue;
    if (t.dropReason === "model_switch") {
      recommendations.push({
        id: `turn-${t.turn}-model-switch`,
        severity: "warn",
        kind: "model_switch",
        turn: t.turn,
        wastedTokens: t.wastedTokens,
        title: `第 ${t.turn} 轮切换模型导致缓存失效`,
        text: `第 ${t.turn} 轮切换模型（${t.prevModel || "前序模型"} → ${t.model}）导致前缀缓存失效，当轮未命中重算 ${fmtTokShortCN(t.input + t.cacheCreate)} Tokens（命中率 ${t.cacheHitRate}%）；建议同一长任务固定主力模型，确需换模时先导出「接力包」开启新会话。`,
      });
    } else if (t.dropReason === "ttl_expiry") {
      const mins = Math.max(5, Math.round(t.gapSec / 60));
      recommendations.push({
        id: `turn-${t.turn}-ttl-expiry`,
        severity: "warn",
        kind: "ttl_expiry",
        turn: t.turn,
        wastedTokens: t.wastedTokens,
        title: `第 ${t.turn} 轮跨轮间隔 ${mins} 分钟触发缓存 TTL 过期`,
        text: `第 ${t.turn} 轮距离上一轮间隔约 ${mins} 分钟（超过 5 分钟临时缓存 TTL），导致 ${fmtTokShortCN(t.input + t.cacheCreate)} 上下文全量重算；长时间离开后建议一键复制「接力包」轻装开新会话。`,
      });
    } else if (t.dropReason === "compaction") {
      recommendations.push({
        id: `turn-${t.turn}-compaction`,
        severity: "info",
        kind: "compaction",
        turn: t.turn,
        wastedTokens: t.wastedTokens,
        title: `第 ${t.turn} 轮上下文压缩重写历史前缀`,
        text: `第 ${t.turn} 轮触发自动上下文压缩摘要，历史前缀变化引起当轮重算 ${fmtTokShortCN(t.input + t.cacheCreate)} Tokens；跨阶段子任务主动用「接力包」切分比被动反复压缩更省额度。`,
      });
    } else if (t.dropReason === "prompt_or_tools_changed") {
      recommendations.push({
        id: `turn-${t.turn}-prefix-changed`,
        severity: "warn",
        kind: "prompt_or_tools_changed",
        turn: t.turn,
        wastedTokens: t.wastedTokens,
        title: `第 ${t.turn} 轮系统提示词或工具集变动破坏缓存前缀`,
        text: `第 ${t.turn} 轮缓存命中率变动 ${t.deltaHitRate}%（当轮未命中 ${fmtTokShortCN(t.input + t.cacheCreate)} Tokens），通常由中途增删 MCP 工具或动态改写前置系统提示词引起；建议保持会话期工具集稳定。`,
      });
    } else if (t.dropReason === "first_turn") {
      recommendations.push({
        id: `turn-1-heavy-cold-start`,
        severity: "info",
        kind: "first_turn",
        turn: 1,
        wastedTokens: t.wastedTokens,
        title: `首轮冷启动装载 ${fmtTokShortCN(t.input + t.cacheCreate)} Tokens`,
        text: `第 1 轮一次性装载了 ${fmtTokShortCN(t.input + t.cacheCreate)} 未缓存上下文，建议精简常驻全局 MCP 工具定义与超长启动规则，按需懒加载技能文件。`,
      });
    }
    if (recommendations.length >= 5) break;
  }

  for (const grp of heavyToolGroups.slice(0, 3)) {
    const share = totalToolContextTokens > 0 ? Number(((grp.tokens * 100) / totalToolContextTokens).toFixed(1)) : 0;
    if (grp.tokens >= 8000 || (grp.tokens >= 2500 && share >= 45)) {
      recommendations.push({
        id: `tool-waste-${grp.tool}`,
        severity: grp.tokens >= 40000 ? "warn" : "info",
        kind: "tool_waste",
        turn: topToolWaste.find((x) => x.tool === grp.tool)?.turn || 1,
        wastedTokens: grp.tokens,
        title: `${grp.tool} ${grp.count} 次吐出约 ${fmtTokShortCN(grp.tokens)} Tokens 建议加过滤`,
        text: `工具「${grp.tool}」在本会话调用 ${grp.count} 次累计灌入约 ${fmtTokShortCN(grp.tokens)} 上下文 Tokens（占工具开销 ${share}%）；建议优先使用精准行号切片（StartLine/EndLine）或管道过滤（如 --max-results / Select-Object -First）裁剪大段输出。`,
      });
    }
  }

  const totalDenom = sumIn + sumCw + sumCr;
  const avgCacheHitRate = totalDenom > 0 ? Number(((sumCr * 100) / totalDenom).toFixed(1)) : 0;

  if (recommendations.length === 0) {
    recommendations.push({
      id: "healthy-session",
      severity: "ok",
      kind: "healthy",
      turn: 0,
      wastedTokens: 0,
      title: `前缀缓存复用健康（均率 ${avgCacheHitRate}%）`,
      text: `本会话共 ${turns.length} 轮推理，平均缓存命中率 ${avgCacheHitRate}%，未检出缓存断崖掉线或超量工具灌入浪费。`,
    });
  }

  const safeTitle = extracted.title || `${clientLabel} 会话 ${rawId.slice(0, 8)}`;
  const summary = {
    totalTurns: turns.length,
    inputTokens: sumIn,
    cacheReadTokens: sumCr,
    cacheCreateTokens: sumCw,
    outputTokens: sumOut,
    totalTokens: sumIn + sumCr + sumCw + sumOut,
    peakContextTokens: peakCtx,
    avgCacheHitRate,
    dropCount,
    wastedUncachedTokens,
    estimatedCostUsd: Number(sumCostUsd.toFixed(4)),
    estimatedWasteUsd: Number(sumWasteUsd.toFixed(4)),
    totalToolCalls: extracted.rawToolCalls.length,
    totalToolContextTokens,
    headline:
      dropCount > 0
        ? `共 ${turns.length} 轮推理 · 检出 ${dropCount} 次缓存掉线/突增（额外重算约 ${fmtTokShortCN(wastedUncachedTokens)} Tokens ≈ $${sumWasteUsd.toFixed(2)}）`
        : `共 ${turns.length} 轮推理 · 缓存复用平稳（平均命中率 ${avgCacheHitRate}%）`,
  };

  return deepRedactStrings({
    ok: true,
    id: rawId,
    source: extracted.client,
    client: extracted.client,
    clientLabel,
    title: safeTitle,
    cwd: extracted.cwd || "",
    project: extracted.project || "未分组",
    model: extracted.primaryModel || (turns[turns.length - 1]?.model ?? ""),
    summary,
    turns,
    topToolWaste,
    recommendations,
  });
}

// CLI / Persistent Stdio Worker Entrypoint for OHLAO Go backend
if (process.argv.includes("--daemon-stdio")) {
  const readline = await import("node:readline");
  const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
  rl.on("line", (line) => {
    const trimmed = line.trim();
    if (!trimmed) return;
    let reqId = 0;
    try {
      const msg = JSON.parse(trimmed);
      reqId = typeof msg.id === "number" ? msg.id : msg.reqId ?? msg.id ?? 0;
      const action = String(msg.action || msg.opts?.action || "insights").trim().toLowerCase();
      const res =
        action === "handoff"
          ? extractSessionHandoff({
              client: msg.client || msg.source || msg.opts?.client || msg.opts?.source || "",
              id:
                msg.opts?.id ||
                msg.opts?.sessionId ||
                msg.sessionId ||
                msg.id_session ||
                (typeof msg.session === "string" ? msg.session : "") ||
                (typeof msg.id === "string" && !/^\d+$/.test(msg.id) ? msg.id : ""),
              customHome: msg.customHome || msg.opts?.customHome || "",
              extraDirs: msg.extraDirs || msg.opts?.extraDirs || [],
            })
          : action === "session_detail" || action === "session"
            ? inspectSessionDetail(
                msg.opts?.id ||
                  msg.opts?.sessionId ||
                  msg.sessionId ||
                  msg.id_session ||
                  (typeof msg.session === "string" ? msg.session : "") ||
                  (typeof msg.id === "string" && !/^\d+$/.test(msg.id) ? msg.id : ""),
                {
                  source: msg.source || msg.client || msg.opts?.source || msg.opts?.client || "",
                  customHome: msg.customHome || msg.opts?.customHome || "",
                  extraDirs: msg.extraDirs || msg.opts?.extraDirs || [],
                }
              )
            : computeContextInsights(msg.opts || {});
      process.stdout.write(JSON.stringify({ id: reqId, result: res }) + "\n");
    } catch (err) {
      process.stdout.write(JSON.stringify({ id: reqId, error: String(err?.message || err) }) + "\n");
    }
  });
} else if (process.argv.includes("--cli-json")) {
  const getArg = (flag) => {
    const i = process.argv.indexOf(flag);
    return i >= 0 && i + 1 < process.argv.length ? process.argv[i + 1] : "";
  };
  const res = computeContextInsights({
    client: getArg("--client") || "all",
    range: getArg("--range") || "30d",
    startDate: getArg("--start") || "",
    endDate: getArg("--end") || "",
    date: getArg("--date") || "",
    project: getArg("--project") || "",
    skill: getArg("--skill") || "",
    tool: getArg("--tool") || "",
    archiveMode: getArg("--archive-mode") || "",
    archived: getArg("--archived") || "1",
    q: getArg("--q") || "",
    sortBy: getArg("--sort") || "recent",
    force: process.argv.includes("--force"),
    cacheFilePath: getArg("--cache") || "",
    customHome: getArg("--home") || "",
  });
  process.stdout.write(JSON.stringify(res));
}
