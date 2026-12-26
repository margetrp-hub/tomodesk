#!/usr/bin/env node
// OHLAO Post-Compaction Memory Rehydrate Hook (Zero external dependencies, Node >= 22)
// Strictly local read-only session analyzer (writes .ohlao-rehydrate-summary.md only on --generate-anchor).
// Zero network access. Built-in credential/key redaction guard.

import { spawnSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

const ZSTD_MAGIC = Buffer.from([0x28, 0xb5, 0x2f, 0xfd]);
const MAX_READ_FULL_BYTES = 8 * 1024 * 1024;
const HEAD_SLICE_BYTES = 512 * 1024;
const TAIL_SLICE_BYTES = 3584 * 1024;
const MAX_ANCHOR_CHARS = 3400; // ~750-950 tokens high-density ceiling

const TRIVIAL_CMDS = new Set([
  "pwd",
  "ls",
  "dir",
  "cd",
  "clear",
  "cls",
  "echo",
  "whoami",
  "true",
  "Get-Location",
  "Set-Location",
]);

const EDIT_TOOL_NAMES = new Set([
  "edit",
  "write",
  "multiedit",
  "notebookedit",
  "apply_patch",
  "write_file",
  "edit_file",
  "create_file",
  "replace_file_content",
  "multi_replace_file_content",
  "str_replace_editor",
  "str_replace_based_edit_tool",
  "file_edit",
]);

const SHELL_TOOL_NAMES = new Set([
  "bash",
  "sh",
  "shell",
  "exec_command",
  "execute_command",
  "run_command",
  "container.exec",
  "terminal",
]);

const TODO_TOOL_NAMES = new Set([
  "todowrite",
  "todo_write",
  "update_plan",
  "taskcreate",
  "taskupdate",
]);

/**
 * Redacts API keys, bearer tokens, and secret assignments from any snippet.
 */
export function redactSecrets(input) {
  if (!input || typeof input !== "string") return "";
  let s = input;
  // sk-..., sk-ant-..., sk-proj-...
  s = s.replace(/\bsk-[A-Za-z0-9._•*-]{3,}/gi, "[REDACTED-KEY]");
  // Anthropic / GitHub / Google / AWS / Slack common key prefixes
  s = s.replace(/\b(?:gh[pousr]_[A-Za-z0-9_]{12,}|github_pat_[A-Za-z0-9_]{16,}|AIza[0-9A-Za-z_-]{20,}|AKIA[0-9A-Z]{12,}|xox[baprs]-[A-Za-z0-9-]{10,})\b/g, "[REDACTED-TOKEN]");
  // Bearer <token>
  s = s.replace(/\b(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}/gi, "$1[REDACTED]");
  // URL user:pass@host
  s = s.replace(/(https?:\/\/[^/\s:@]+:)[^/\s@]+(@)/gi, "$1[REDACTED]$2");
  // ENV assignments like ANTHROPIC_AUTH_TOKEN=..., OPENAI_API_KEY=...
  s = s.replace(
    /\b([A-Za-z0-9_]*(?:API_KEY|AUTH_TOKEN|ACCESS_TOKEN|SECRET|PASSWORD|PRIVATE_KEY|BEARER_TOKEN)[A-Za-z0-9_]*\s*[:=]\s*)(["']?)[^\s"',;]+(\2)/gi,
    "$1[REDACTED]"
  );
  return s;
}

export function decompressZstdSafe(buf) {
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
      return zlib.zstdDecompressSync(buf).toString("utf8");
    } catch {
      return "";
    }
  }
  const parts = [];
  for (let i = 0; i < offsets.length; i++) {
    const slice = buf.subarray(offsets[i], i + 1 < offsets.length ? offsets[i + 1] : buf.length);
    try {
      parts.push(zlib.zstdDecompressSync(slice).toString("utf8"));
    } catch {}
  }
  return parts.join("");
}

function readTranscriptTextFast(filePath) {
  if (!filePath || !fs.existsSync(filePath)) return "";
  const lower = filePath.toLowerCase();
  if (lower.endsWith(".zst") || lower.endsWith(".zstd")) {
    const st = fs.statSync(filePath);
    if (st.size > 12 * 1024 * 1024) return "";
    return decompressZstdSafe(fs.readFileSync(filePath));
  }
  const st = fs.statSync(filePath);
  if (st.size <= MAX_READ_FULL_BYTES) {
    return fs.readFileSync(filePath, "utf8");
  }
  // Bounded head + tail read for huge JSONL transcripts (<8ms)
  const fd = fs.openSync(filePath, "r");
  try {
    const headBuf = Buffer.allocUnsafe(HEAD_SLICE_BYTES);
    const headRead = fs.readSync(fd, headBuf, 0, HEAD_SLICE_BYTES, 0);
    const headStr = headBuf.subarray(0, headRead).toString("utf8");
    const headEndNl = headStr.lastIndexOf("\n");

    const tailOffset = Math.max(HEAD_SLICE_BYTES, st.size - TAIL_SLICE_BYTES);
    const tailLen = st.size - tailOffset;
    const tailBuf = Buffer.allocUnsafe(tailLen);
    const tailRead = fs.readSync(fd, tailBuf, 0, tailLen, tailOffset);
    const tailStr = tailBuf.subarray(0, tailRead).toString("utf8");
    const tailStartNl = tailStr.indexOf("\n");

    const cleanHead = headEndNl > 0 ? headStr.slice(0, headEndNl) : headStr;
    const cleanTail = tailStartNl >= 0 ? tailStr.slice(tailStartNl + 1) : tailStr;
    return `${cleanHead}\n${cleanTail}`;
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * Strips XML noise tags (<system-reminder>, <environment_context>, etc.) and compacts whitespace.
 */
export function cleanUserInstruction(raw) {
  if (!raw || typeof raw !== "string") return "";
  let s = raw;
  // Extract inner <USER_REQUEST> if Antigravity wrapper
  const ur = /<USER_REQUEST>([\s\S]*?)<\/USER_REQUEST>/i.exec(s);
  if (ur) s = ur[1];

  // Strip noisy injected XML blocks
  s = s
    .replace(/<system-reminder>[\s\S]*?<\/system-reminder>/gi, " ")
    .replace(/<local-command-caveat>[\s\S]*?<\/local-command-caveat>/gi, " ")
    .replace(/<local-command-stdout>[\s\S]*?<\/local-command-stdout>/gi, " ")
    .replace(/<command-message>[\s\S]*?<\/command-message>/gi, " ")
    .replace(/<command-name>[\s\S]*?<\/command-name>/gi, " ")
    .replace(/<command-args>[\s\S]*?<\/command-args>/gi, " ")
    .replace(/<environment_context>[\s\S]*?<\/environment_context>/gi, " ")
    .replace(/<user-prompt-submit-hook>[\s\S]*?<\/user-prompt-submit-hook>/gi, " ")
    .replace(/<ide_opened_file>[\s\S]*?<\/ide_opened_file>/gi, " ")
    .replace(/<ide_selection>[\s\S]*?<\/ide_selection>/gi, " ")
    .replace(/<!--\s*OHLAO-REHYDRATE-START\s*-->[\s\S]*?<!--\s*OHLAO-REHYDRATE-END\s*-->/gi, " ");

  s = s.trim();
  if (!s) return "";

  // Ignore synthetic compaction summaries or system contract dumps
  if (
    /^This session is being continued from a previous conversation/i.test(s) ||
    /^Conversation compacted/i.test(s) ||
    /^\[compact_boundary\]/i.test(s) ||
    (s.startsWith("# AGENTS.md") && s.length > 400) ||
    (s.startsWith("# 本机 AI 协作契约") && s.length > 300) ||
    /^Caveat:\s*The messages below were generated by the user while running local commands/i.test(s)
  ) {
    return "";
  }

  s = redactSecrets(s.replace(/\s+/g, " ").trim());
  if (s.length < 2) return "";
  if (s.length > 160) {
    s = `${s.slice(0, 157)}...`;
  }
  return s;
}

function formatShortTime(tsRaw) {
  if (!tsRaw) return "";
  const ms = typeof tsRaw === "number" ? tsRaw : Date.parse(String(tsRaw));
  if (!Number.isFinite(ms) || ms <= 0) return "";
  const d = new Date(ms);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

function normalizeDisplayPath(filePath, cwd) {
  if (!filePath || typeof filePath !== "string") return "";
  let p = filePath.trim().replace(/^["']+|["']+$/g, "");
  if (!p) return "";
  if (cwd) {
    try {
      const absCwd = path.resolve(cwd);
      const absFile = path.isAbsolute(p) ? path.normalize(p) : path.resolve(absCwd, p);
      const rel = path.relative(absCwd, absFile);
      if (rel && !rel.startsWith("..") && !path.isAbsolute(rel)) {
        return rel.replace(/\\/g, "/");
      }
    } catch {}
  }
  return p.replace(/\\/g, "/");
}

function extractPathsFromPatchText(patchStr) {
  if (!patchStr || typeof patchStr !== "string") return [];
  const out = [];
  const lines = patchStr.split(/\r?\n/);
  for (const line of lines) {
    let m = /^\*\*\*\s+(?:Update|Add|Delete)\s+File:\s*(.+)$/i.exec(line.trim());
    if (m) {
      out.push({ path: m[1].trim(), op: line.includes("Add") ? "Add" : line.includes("Delete") ? "Delete" : "Patch" });
      continue;
    }
    m = /^\*\*\*\s+Move\s+to:\s*(.+)$/i.exec(line.trim());
    if (m) {
      out.push({ path: m[1].trim(), op: "Move" });
      continue;
    }
    m = /^\+\+\+\s+b\/(.+)$/.exec(line.trim());
    if (m && m[1].trim() !== "/dev/null") {
      out.push({ path: m[1].trim(), op: "Patch" });
    }
  }
  return out;
}

function parseMaybeJSON(val) {
  if (!val) return {};
  if (typeof val === "object") return val;
  if (typeof val === "string") {
    const trimmed = val.trim();
    if (trimmed.startsWith("{") || trimmed.startsWith("[")) {
      try {
        return JSON.parse(trimmed);
      } catch {
        return { _raw: val };
      }
    }
    return { _raw: val };
  }
  return {};
}

function extractEditedFilesFromTool(toolName, rawArgs, recordFileEdit) {
  const lower = String(toolName || "").trim().toLowerCase();
  if (!lower) return;
  const args = parseMaybeJSON(rawArgs);

  if (lower === "apply_patch" || lower.endsWith("apply_patch")) {
    const patchBody =
      typeof rawArgs === "string" && rawArgs.includes("*** ")
        ? rawArgs
        : String(args.patch || args.input || args.diff || args.content || args._raw || "");
    for (const hit of extractPathsFromPatchText(patchBody)) {
      recordFileEdit(hit.path, hit.op);
    }
    return;
  }

  if (!EDIT_TOOL_NAMES.has(lower)) return;
  const opLabel = lower.includes("write") || lower.includes("create") ? "Write" : "Edit";
  const singlePath =
    args.file_path ||
    args.filePath ||
    args.path ||
    args.Path ||
    args.target_file ||
    args.TargetFile ||
    args.notebook_path;
  if (typeof singlePath === "string" && singlePath.trim()) {
    recordFileEdit(singlePath, opLabel);
  }
  if (Array.isArray(args.edits)) {
    for (const ed of args.edits) {
      const ep = ed?.file_path || ed?.filePath || ed?.path;
      if (typeof ep === "string" && ep.trim()) recordFileEdit(ep, opLabel);
    }
  }
  if (Array.isArray(args.files)) {
    for (const f of args.files) {
      const fp = typeof f === "string" ? f : f?.file_path || f?.path;
      if (typeof fp === "string" && fp.trim()) recordFileEdit(fp, opLabel);
    }
  }
}

function extractShellCommandFromTool(toolName, rawArgs, recordCommand) {
  const lower = String(toolName || "").trim().toLowerCase();
  if (!SHELL_TOOL_NAMES.has(lower)) return;
  const args = parseMaybeJSON(rawArgs);
  let cmd = "";
  if (Array.isArray(args.cmd)) {
    // e.g. ["bash", "-lc", "go test ./..."] or ["powershell", "-Command", "..."]
    cmd = args.cmd.length >= 3 && /^(-c|-lc|-command)$/i.test(String(args.cmd[1])) ? String(args.cmd.slice(2).join(" ")) : args.cmd.join(" ");
  } else {
    cmd = String(args.command || args.CommandLine || args.cmd || args.script || "");
  }
  cmd = redactSecrets(cmd.replace(/\s+/g, " ").trim());
  if (!cmd) return;
  const firstToken = cmd.split(/\s+/)[0].replace(/^["']+|["']+$/g, "");
  if (TRIVIAL_CMDS.has(firstToken)) return;
  if (cmd.includes("rehydrate_hook.mjs") || cmd.includes("ohlao-rehydrate")) return;
  if (cmd.length > 120) cmd = `${cmd.slice(0, 117)}...`;
  recordCommand(cmd);
}

function extractTodosFromTool(toolName, rawArgs, setTodos) {
  const lower = String(toolName || "").trim().toLowerCase();
  if (!TODO_TOOL_NAMES.has(lower)) return;
  const args = parseMaybeJSON(rawArgs);
  const items = Array.isArray(args.todos) ? args.todos : Array.isArray(args.plan) ? args.plan : null;
  if (items && items.length > 0) {
    const parsed = [];
    for (const it of items) {
      const text = redactSecrets(String(it?.content || it?.step || it?.subject || it?.title || "").replace(/\s+/g, " ").trim());
      const status = String(it?.status || "pending").toLowerCase();
      if (text) parsed.push({ text: text.slice(0, 110), status });
    }
    if (parsed.length > 0) setTodos(parsed);
  } else if (lower === "taskcreate" && (args.subject || args.description)) {
    const text = redactSecrets(String(args.subject || args.description).replace(/\s+/g, " ").trim());
    if (text) setTodos([{ text: text.slice(0, 110), status: "in_progress" }], true);
  }
}

/**
 * Parses JSONL text across Claude Code, Codex, DSH, and Antigravity transcript formats.
 */
export function parseTranscriptText(rawText, fallbackCwd = "") {
  const userTimeline = [];
  const fileMap = new Map(); // normalizedPath -> { path, ops: Set, count, seq }
  const commands = [];
  let todos = [];
  let detectedCwd = fallbackCwd || "";
  let hasCompaction = false;
  let lastAssistantNote = "";
  let editSeq = 0;

  const pushUser = (rawPrompt, ts) => {
    const cleaned = cleanUserInstruction(rawPrompt);
    if (!cleaned) return;
    const prev = userTimeline[userTimeline.length - 1];
    if (prev && prev.text === cleaned) return;
    userTimeline.push({ text: cleaned, time: formatShortTime(ts) });
  };

  const recordFileEdit = (rawPath, op) => {
    const norm = normalizeDisplayPath(rawPath, detectedCwd);
    if (!norm) return;
    editSeq += 1;
    const existing = fileMap.get(norm);
    if (existing) {
      existing.ops.add(op);
      existing.count += 1;
      existing.seq = editSeq;
    } else {
      fileMap.set(norm, { path: norm, ops: new Set([op]), count: 1, seq: editSeq });
    }
  };

  const recordCommand = (cmd) => {
    if (!cmd) return;
    if (commands[commands.length - 1] === cmd) return;
    commands.push(cmd);
  };

  const setTodos = (newItems, append = false) => {
    if (append) {
      todos = [...todos.slice(-8), ...newItems];
    } else {
      todos = newItems;
    }
  };

  if (!rawText) {
    return { cwd: detectedCwd, hasCompaction, userTimeline, editedFiles: [], commands, todos, lastAssistantNote };
  }

  const lines = rawText.split(/\r?\n/);
  for (const line of lines) {
    if (!line) continue;
    if (
      !hasCompaction &&
      (line.includes("compact_boundary") ||
        line.includes('"isCompactSummary":true') ||
        line.includes('"type":"compacted"') ||
        line.includes("context_compacted") ||
        line.includes("CHECKPOINT"))
    ) {
      hasCompaction = true;
    }

    let o;
    try {
      o = JSON.parse(line);
    } catch {
      continue;
    }
    if (!o || typeof o !== "object") continue;

    if (!detectedCwd && typeof o.cwd === "string" && o.cwd.trim()) {
      detectedCwd = o.cwd.trim();
    }

    const ts = o.timestamp || o.created_at || o.time || 0;

    // 1) Compaction boundary markers
    if (
      o.type === "compact_boundary" ||
      o.subtype === "compact_boundary" ||
      o.isCompactSummary === true ||
      o.type === "compacted" ||
      o.payload?.type === "context_compacted" ||
      o.type === "checkpoint" ||
      o.subtype === "checkpoint"
    ) {
      hasCompaction = true;
    }

    // 2) Claude Code format
    if (o.type === "user" && o.message && !o.isCompactSummary && !o.isMeta) {
      const content = o.message.content;
      const isToolResult = Array.isArray(content) && content.some((b) => b?.type === "tool_result");
      if (!isToolResult) {
        const txt =
          typeof content === "string"
            ? content
            : Array.isArray(content)
              ? content
                  .filter((b) => b?.type === "text" && typeof b.text === "string")
                  .map((b) => b.text)
                  .join("\n")
              : "";
        pushUser(txt, ts);
      }
      continue;
    }

    if (o.type === "assistant" && o.message) {
      const content = o.message.content;
      if (Array.isArray(content)) {
        for (const blk of content) {
          if (!blk || typeof blk !== "object") continue;
          if (blk.type === "tool_use") {
            extractEditedFilesFromTool(blk.name, blk.input, recordFileEdit);
            extractShellCommandFromTool(blk.name, blk.input, recordCommand);
            extractTodosFromTool(blk.name, blk.input, setTodos);
          } else if (blk.type === "text" && typeof blk.text === "string") {
            const t = redactSecrets(blk.text.replace(/\s+/g, " ").trim());
            if (t.length >= 8) {
              lastAssistantNote = t.length > 180 ? `${t.slice(0, 177)}...` : t;
            }
          }
        }
      }
      continue;
    }

    // 3) Codex rollout JSONL format
    const p = o.payload;
    if (o.type === "session_meta" && p && typeof p === "object") {
      if (!detectedCwd && typeof p.cwd === "string" && p.cwd.trim()) {
        detectedCwd = p.cwd.trim();
      }
      continue;
    }
    if (o.type === "turn_context" && p && typeof p === "object") {
      if (!detectedCwd && typeof p.cwd === "string" && p.cwd.trim()) {
        detectedCwd = p.cwd.trim();
      }
      continue;
    }
    if (o.type === "response_item" && p && typeof p === "object") {
      if (p.type === "message" && p.role === "user" && Array.isArray(p.content)) {
        const txt = p.content
          .filter((c) => (c?.type === "input_text" || c?.type === "text") && typeof c.text === "string")
          .map((c) => c.text)
          .join("\n");
        pushUser(txt, ts);
      } else if (p.type === "message" && p.role === "assistant" && Array.isArray(p.content)) {
        const txt = p.content
          .filter((c) => (c?.type === "output_text" || c?.type === "text") && typeof c.text === "string")
          .map((c) => c.text)
          .join(" ");
        const cleaned = redactSecrets(txt.replace(/\s+/g, " ").trim());
        if (cleaned.length >= 8) {
          lastAssistantNote = cleaned.length > 180 ? `${cleaned.slice(0, 177)}...` : cleaned;
        }
      } else if (p.type === "function_call" || p.type === "custom_tool_call") {
        const rawArgs = p.arguments ?? p.input ?? "";
        extractEditedFilesFromTool(p.name, rawArgs, recordFileEdit);
        extractShellCommandFromTool(p.name, rawArgs, recordCommand);
        extractTodosFromTool(p.name, rawArgs, setTodos);
      }
      continue;
    }

    // 4) DSH / Generic / Antigravity events
    if (o.type === "USER_INPUT" && typeof o.content === "string") {
      pushUser(o.content, ts);
      continue;
    }
    if (o.type === "PLANNER_RESPONSE" && Array.isArray(o.tool_calls)) {
      for (const tc of o.tool_calls) {
        extractEditedFilesFromTool(tc?.name, tc?.args, recordFileEdit);
        extractShellCommandFromTool(tc?.name, tc?.args, recordCommand);
        extractTodosFromTool(tc?.name, tc?.args, setTodos);
      }
      continue;
    }
    const dshTool = o?.data?.toolName || o?.data?.name || o?.tool;
    if (typeof dshTool === "string" && dshTool) {
      const dshInput = o?.data?.input || o?.data?.args || o?.input || o?.data || {};
      extractEditedFilesFromTool(dshTool, dshInput, recordFileEdit);
      extractShellCommandFromTool(dshTool, dshInput, recordCommand);
      extractTodosFromTool(dshTool, dshInput, setTodos);
    }
    if ((o.role === "user" || o?.data?.role === "user") && (o.content || o?.data?.content || o?.prompt)) {
      const c = o.content || o?.data?.content || o?.prompt;
      if (typeof c === "string") pushUser(c, ts);
    }
  }

  const editedFiles = [...fileMap.values()]
    .sort((a, b) => a.seq - b.seq)
    .map((item) => ({
      path: item.path,
      ops: [...item.ops].join("/"),
      count: item.count,
    }));

  return {
    cwd: detectedCwd,
    hasCompaction,
    userTimeline,
    editedFiles,
    commands,
    todos,
    lastAssistantNote,
  };
}

/**
 * Parses DSH projcache JSON + optional session.v4.jsonl.zstd when DSH stores metadata in projcache.
 */
function parseDSHProjCacheSession(jsonPath, dshRoot, fallbackCwd = "") {
  let j;
  try {
    j = JSON.parse(fs.readFileSync(jsonPath, "utf8"));
  } catch {
    return null;
  }
  const rows = j?.record?.rows;
  const ident = j?.record?.identity;
  if (!rows) return null;

  const cwd = String(rows.workingDirectory?.val || ident?.cwd || fallbackCwd || "");
  const userTimeline = [];
  const turnsArr = rows.turnOutline?.val?.turns;
  let lastAssistantNote = "";
  if (Array.isArray(turnsArr)) {
    for (const t of turnsArr) {
      if (t?.prompt) {
        const cleaned = cleanUserInstruction(String(t.prompt));
        if (cleaned) userTimeline.push({ text: cleaned, time: formatShortTime(t.timestamp || 0) });
      }
      if (t?.response) {
        const r = redactSecrets(String(t.response).replace(/\s+/g, " ").trim());
        if (r) lastAssistantNote = r.length > 180 ? `${r.slice(0, 177)}...` : r;
      }
    }
  } else if (rows.titleInput?.val?.first?.text) {
    const cleaned = cleanUserInstruction(String(rows.titleInput.val.first.text));
    if (cleaned) userTimeline.push({ text: cleaned, time: "" });
  }

  // Enrich from matching session.v4.jsonl.zstd if present
  const id = path.basename(jsonPath, ".json");
  const strippedId = id.replace(/^session-/, "");
  const bucketsDir = path.join(dshRoot, "sessions");
  if (fs.existsSync(bucketsDir)) {
    try {
      for (const bName of fs.readdirSync(bucketsDir)) {
        for (const cand of [id, strippedId]) {
          const zf = path.join(bucketsDir, bName, cand, "session.v4.jsonl.zstd");
          if (fs.existsSync(zf)) {
            const sub = parseTranscriptText(readTranscriptTextFast(zf), cwd);
            return {
              cwd: sub.cwd || cwd,
              hasCompaction: true,
              userTimeline: sub.userTimeline.length > 0 ? sub.userTimeline : userTimeline,
              editedFiles: sub.editedFiles,
              commands: sub.commands,
              todos: sub.todos,
              lastAssistantNote: sub.lastAssistantNote || lastAssistantNote,
            };
          }
        }
      }
    } catch {}
  }

  return {
    cwd,
    hasCompaction: true,
    userTimeline,
    editedFiles: [],
    commands: [],
    todos: [],
    lastAssistantNote,
  };
}

/**
 * Runs `git status --short` windowlessly with a strict 1.5s timeout.
 */
export function readGitStatusShort(cwd) {
  if (!cwd || typeof cwd !== "string") return "";
  try {
    if (!fs.existsSync(cwd) || !fs.statSync(cwd).isDirectory()) return "";
    const res = spawnSync("git", ["status", "--short", "--untracked-files=normal"], {
      cwd,
      timeout: 1500,
      windowsHide: true,
      encoding: "utf8",
      maxBuffer: 256 * 1024,
      stdio: ["ignore", "pipe", "ignore"],
    });
    if (res.status !== 0 || !res.stdout) return "";
    const lines = res.stdout
      .split(/\r?\n/)
      .map((l) => l.trimEnd())
      .filter(Boolean);
    if (lines.length === 0) return "(工作区干净 / clean)";
    if (lines.length <= 16) return lines.join("\n");
    return `${lines.slice(0, 16).join("\n")}\n... (+${lines.length - 16} 项未展开)`;
  } catch {
    return "";
  }
}

function selectKeyUserTimeline(timeline, maxItems = 10) {
  if (!Array.isArray(timeline) || timeline.length <= maxItems) {
    return (timeline || []).map((it, idx) => ({ ...it, idx: idx + 1 }));
  }
  // Keep first 2 foundational goal instructions + latest (maxItems - 2) instructions in chronological order
  const headCount = 2;
  const tailCount = maxItems - headCount;
  const out = [];
  for (let i = 0; i < headCount; i++) {
    out.push({ ...timeline[i], idx: i + 1, tag: "初始目标" });
  }
  const tailStart = timeline.length - tailCount;
  for (let i = tailStart; i < timeline.length; i++) {
    out.push({ ...timeline[i], idx: i + 1, tag: i === timeline.length - 1 ? "最新" : "" });
  }
  return out;
}

/**
 * Formats the ~500-1000 Token high-density post-compaction memory anchor.
 */
export function buildRehydrateAnchor(parsed, gitStatusText = "") {
  const lines = [];
  lines.push("[OHLAO 压缩后记忆回灌锚点 · 防失忆守则]");
  lines.push(
    "⚠️ 当前会话刚发生上下文压缩 (compact / CHECKPOINT)。以下为本机原始会话日志提取的真实事实锚点，请严格承接上下文，严禁失忆重做已完成修改或违背用户既有约束："
  );
  if (parsed.cwd) {
    lines.push(`工作目录: ${parsed.cwd}`);
  }

  // Section [1]: User real instruction timeline (8~12 key items max)
  lines.push("");
  lines.push("[1] 用户真实指令时间线");
  const selectedPrompts = selectKeyUserTimeline(parsed.userTimeline, 10);
  if (selectedPrompts.length === 0) {
    lines.push("- (暂未捕获到用户文本指令)");
  } else {
    for (const item of selectedPrompts) {
      const prefixParts = [`#${item.idx}`];
      if (item.time) prefixParts.push(item.time);
      if (item.tag) prefixParts.push(item.tag);
      lines.push(`- [${prefixParts.join(" ")}] ${item.text}`);
    }
  }

  // Section [2]: Edited/written files in this session + git status --short
  lines.push("");
  lines.push("[2] 本会话已编辑/写入的文件清单");
  const files = parsed.editedFiles || [];
  if (files.length === 0) {
    lines.push("- 会话内文件写入记录: (无 Edit/Write/apply_patch 记录)");
  } else {
    const shown = files.length > 16 ? files.slice(-16) : files;
    if (files.length > shown.length) {
      lines.push(`- (共触碰 ${files.length} 个文件，以下列出最近 ${shown.length} 个):`);
    }
    for (const f of shown) {
      const cntStr = f.count > 1 ? ` ×${f.count}` : "";
      lines.push(`- ${f.path} [${f.ops}${cntStr}]`);
    }
  }
  if (gitStatusText) {
    lines.push("Git 工作区状态 (git status --short):");
    for (const gl of gitStatusText.split(/\r?\n/)) {
      lines.push(`  ${gl}`);
    }
  }

  // Section [3]: Recent key commands & todo anchors
  lines.push("");
  lines.push("[3] 最近关键命令与待办锚点");
  const recentCmds = (parsed.commands || []).slice(-6);
  if (recentCmds.length > 0) {
    lines.push("最近执行命令:");
    for (const c of recentCmds) {
      lines.push(`- \`${c}\``);
    }
  } else {
    lines.push("最近执行命令: (无关键命令记录)");
  }

  const todos = parsed.todos || [];
  if (todos.length > 0) {
    lines.push("待办与进度锚点:");
    for (const td of todos.slice(0, 8)) {
      const mark = td.status === "completed" ? "[x]" : td.status === "in_progress" ? "[~]" : "[ ]";
      lines.push(`- ${mark} ${td.text}`);
    }
  } else if (parsed.lastAssistantNote) {
    lines.push(`压缩前最后进展摘要: ${parsed.lastAssistantNote}`);
  } else {
    lines.push("待办锚点: 请核对上方最新用户指令与 Git 状态后继续推进未竟步骤，切勿重复已落盘工作。");
  }

  let out = redactSecrets(lines.join("\n"));
  if (out.length > MAX_ANCHOR_CHARS) {
    out = `${out.slice(0, MAX_ANCHOR_CHARS - 36)}\n...(已按 Token 预算截断尾段)`;
  }
  return out;
}

function resolveRealPathSafe(p) {
  if (!p || typeof p !== "string") return "";
  try {
    return typeof fs.realpathSync.native === "function" ? fs.realpathSync.native(p) : fs.realpathSync(p);
  } catch {
    try {
      return fs.realpathSync(p);
    } catch {
      return path.resolve(p);
    }
  }
}

function normCwdForCompare(p) {
  if (!p) return "";
  const resolved = resolveRealPathSafe(p).replace(/\\/g, "/").replace(/\/+$/, "");
  return process.platform === "win32" ? resolved.toLowerCase() : resolved;
}

function claudeSlugFromCwd(cwd) {
  if (!cwd) return "";
  return path.resolve(cwd).replace(/[:\\/._\s]+/g, "-");
}

function findLatestClaudeTranscript(cwd, homeDir) {
  const projectsRoot = path.join(homeDir, ".claude", "projects");
  if (!fs.existsSync(projectsRoot)) return "";
  const wantCwd = normCwdForCompare(cwd);
  const wantSlug = claudeSlugFromCwd(cwd).toLowerCase();

  const candidates = [];
  try {
    for (const entry of fs.readdirSync(projectsRoot, { withFileTypes: true })) {
      if (!entry.isDirectory()) continue;
      const slugDir = path.join(projectsRoot, entry.name);
      const slugMatch = wantSlug && entry.name.toLowerCase() === wantSlug;
      for (const f of fs.readdirSync(slugDir)) {
        if (!f.endsWith(".jsonl")) continue;
        const fp = path.join(slugDir, f);
        try {
          const st = fs.statSync(fp);
          if (st.size > 0) {
            candidates.push({ fp, mtimeMs: st.mtimeMs, slugMatch });
          }
        } catch {}
      }
    }
  } catch {}

  candidates.sort((a, b) => {
    if (a.slugMatch !== b.slugMatch) return a.slugMatch ? -1 : 1;
    return b.mtimeMs - a.mtimeMs;
  });

  if (!wantCwd) return candidates[0]?.fp || "";
  for (const c of candidates.slice(0, 12)) {
    if (c.slugMatch) return c.fp;
    try {
      const fd = fs.openSync(c.fp, "r");
      const buf = Buffer.allocUnsafe(4096);
      const n = fs.readSync(fd, buf, 0, 4096, 0);
      fs.closeSync(fd);
      const head = buf.subarray(0, n).toString("utf8");
      for (const ln of head.split(/\r?\n/)) {
        if (!ln.includes('"cwd"')) continue;
        const o = JSON.parse(ln);
        if (o?.cwd && normCwdForCompare(o.cwd) === wantCwd) return c.fp;
      }
    } catch {}
  }
  return candidates[0]?.fp || "";
}

function findLatestCodexTranscript(cwd, homeDir) {
  const codexHome = process.env.CODEX_HOME || path.join(homeDir, ".codex");
  const sessRoot = path.join(codexHome, "sessions");
  if (!fs.existsSync(sessRoot)) return "";
  const wantCwd = normCwdForCompare(cwd);
  const files = [];

  const walkNewestFirst = (dir, depth = 0) => {
    if (depth > 4 || files.length >= 24) return;
    let entries = [];
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    entries.sort((a, b) => b.name.localeCompare(a.name));
    for (const e of entries) {
      if (files.length >= 24) break;
      const fp = path.join(dir, e.name);
      if (e.isDirectory()) {
        walkNewestFirst(fp, depth + 1);
      } else if (e.name.endsWith(".jsonl") || e.name.endsWith(".jsonl.zst")) {
        try {
          const st = fs.statSync(fp);
          if (st.size > 0) files.push({ fp, mtimeMs: st.mtimeMs });
        } catch {}
      }
    }
  };

  walkNewestFirst(sessRoot, 0);
  files.sort((a, b) => b.mtimeMs - a.mtimeMs);
  if (!wantCwd) return files[0]?.fp || "";

  for (const item of files.slice(0, 15)) {
    if (item.fp.endsWith(".zst")) continue;
    try {
      const fd = fs.openSync(item.fp, "r");
      const buf = Buffer.allocUnsafe(4096);
      const n = fs.readSync(fd, buf, 0, 4096, 0);
      fs.closeSync(fd);
      const firstLine = buf.subarray(0, n).toString("utf8").split(/\r?\n/)[0] || "";
      if (firstLine) {
        const meta = JSON.parse(firstLine);
        const mcwd = meta?.payload?.cwd || meta?.cwd || "";
        if (mcwd && normCwdForCompare(mcwd) === wantCwd) return item.fp;
      }
    } catch {}
  }
  return files[0]?.fp || "";
}

function findLatestAntigravityTranscript(cwd, homeDir) {
  const roots = [
    path.join(homeDir, ".gemini", "antigravity", "brain"),
    path.join(homeDir, ".gemini", "antigravity-insiders", "brain"),
  ];
  const items = [];
  for (const r of roots) {
    if (!fs.existsSync(r)) continue;
    let ents = [];
    try {
      ents = fs.readdirSync(r, { withFileTypes: true });
    } catch {
      continue;
    }
    for (const ent of ents) {
      if (!ent.isDirectory()) continue;
      const tr = path.join(r, ent.name, ".system_generated", "logs", "transcript.jsonl");
      try {
        const st = fs.statSync(tr);
        if (st.size > 0) items.push({ fp: tr, mtimeMs: st.mtimeMs });
      } catch {}
    }
  }
  items.sort((a, b) => b.mtimeMs - a.mtimeMs);
  const wantCwd = normCwdForCompare(cwd);
  if (wantCwd) {
    for (const it of items.slice(0, 15)) {
      try {
        const sample = readTranscriptTextFast(it.fp).slice(0, 8192);
        if (normCwdForCompare(sample).includes(wantCwd)) return it.fp;
      } catch {}
    }
  }
  return items[0]?.fp || "";
}

function findLatestGeminiTranscript(cwd, homeDir) {
  const root = path.join(homeDir, ".gemini", "tmp");
  if (!fs.existsSync(root)) return "";
  const items = [];
  const walk = (dir, depth = 0) => {
    if (depth > 3) return;
    let ents = [];
    try {
      ents = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const ent of ents) {
      const full = path.join(dir, ent.name);
      if (ent.isDirectory()) walk(full, depth + 1);
      else if ((ent.name.endsWith(".jsonl") || ent.name.endsWith(".json")) && full.includes("chat")) {
        try {
          const st = fs.statSync(full);
          if (st.size > 0) items.push({ fp: full, mtimeMs: st.mtimeMs });
        } catch {}
      }
    }
  };
  walk(root, 0);
  items.sort((a, b) => b.mtimeMs - a.mtimeMs);
  return items[0]?.fp || "";
}

function findLatestDSHSessionFile(cwd, homeDir) {
  const dshRoot = process.env.DSH_HOME || path.join(homeDir, ".dsh");
  const projSessions = path.join(dshRoot, "storages", "session_projcache", "sessions");
  const wantCwd = normCwdForCompare(cwd);
  if (fs.existsSync(projSessions)) {
    const items = [];
    try {
      for (const f of fs.readdirSync(projSessions)) {
        if (!f.endsWith(".json")) continue;
        const fp = path.join(projSessions, f);
        try {
          const st = fs.statSync(fp);
          if (st.size > 0) items.push({ fp, mtimeMs: st.mtimeMs });
        } catch {}
      }
    } catch {}
    items.sort((a, b) => b.mtimeMs - a.mtimeMs);
    for (const it of items.slice(0, 20)) {
      if (!wantCwd) return { kind: "projcache", fp: it.fp, dshRoot };
      try {
        const j = JSON.parse(fs.readFileSync(it.fp, "utf8"));
        const scwd = j?.record?.rows?.workingDirectory?.val || j?.record?.identity?.cwd || "";
        if (scwd && normCwdForCompare(scwd) === wantCwd) {
          return { kind: "projcache", fp: it.fp, dshRoot };
        }
      } catch {}
    }
    if (items.length > 0) return { kind: "projcache", fp: items[0].fp, dshRoot };
  }
  return null;
}

function parseCLIArgs(argv) {
  const opts = {
    client: "",
    cwd: "",
    transcriptPath: "",
    generateAnchor: false,
    outPath: "",
    format: "", // "json" | "plain"
    force: false,
  };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    switch (a) {
      case "--client":
      case "-c":
        if (i + 1 < argv.length) opts.client = String(argv[++i] || "").trim().toLowerCase();
        break;
      case "--cwd":
        if (i + 1 < argv.length) opts.cwd = String(argv[++i] || "").trim();
        break;
      case "--transcript":
      case "-t":
        if (i + 1 < argv.length) opts.transcriptPath = String(argv[++i] || "").trim();
        break;
      case "--generate-anchor":
        opts.generateAnchor = true;
        break;
      case "--out":
        if (i + 1 < argv.length) opts.outPath = String(argv[++i] || "").trim();
        break;
      case "--json":
        opts.format = "json";
        break;
      case "--plain":
      case "--text":
        opts.format = "plain";
        break;
      case "--format":
        if (i + 1 < argv.length) opts.format = String(argv[++i] || "").trim().toLowerCase();
        break;
      case "--force":
        opts.force = true;
        break;
      default:
        break;
    }
  }
  return opts;
}

async function readStdinNonBlocking(timeoutMs = 400) {
  if (process.stdin.isTTY) return "";
  return new Promise((resolve) => {
    const chunks = [];
    let settled = false;
    const finish = () => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      process.stdin.removeAllListeners("data");
      process.stdin.removeAllListeners("end");
      process.stdin.removeAllListeners("error");
      try {
        process.stdin.pause();
      } catch {}
      resolve(Buffer.concat(chunks).toString("utf8"));
    };
    const timer = setTimeout(finish, timeoutMs);
    process.stdin.on("data", (c) => chunks.push(Buffer.isBuffer(c) ? c : Buffer.from(String(c))));
    process.stdin.on("end", finish);
    process.stdin.on("error", finish);
    process.stdin.resume();
  });
}

export async function runRehydrate(argv = process.argv.slice(2), stdinOverride = null) {
  const cli = parseCLIArgs(argv);
  const rawStdin = stdinOverride !== null ? stdinOverride : cli.client && !cli.format ? "" : await readStdinNonBlocking();
  let hookInput = null;
  if (rawStdin && rawStdin.trim().startsWith("{")) {
    try {
      hookInput = JSON.parse(rawStdin.trim());
    } catch {
      hookInput = null;
    }
  }

  const homeDir = os.homedir();
  const cwd = cli.cwd || hookInput?.cwd || process.cwd();
  let transcriptPath = cli.transcriptPath || hookInput?.transcript_path || "";
  const client = cli.client || (hookInput ? "claude" : "auto");

  let parsed = null;
  if (transcriptPath && fs.existsSync(transcriptPath)) {
    parsed = parseTranscriptText(readTranscriptTextFast(transcriptPath), cwd);
  } else if (client === "dsh") {
    const dshHit = findLatestDSHSessionFile(cwd, homeDir);
    if (dshHit) {
      parsed = parseDSHProjCacheSession(dshHit.fp, dshHit.dshRoot, cwd);
    }
  } else if (client === "antigravity" || client === "ag") {
    transcriptPath = findLatestAntigravityTranscript(cwd, homeDir);
    if (transcriptPath) parsed = parseTranscriptText(readTranscriptTextFast(transcriptPath), cwd);
  } else if (client === "gemini") {
    transcriptPath = findLatestGeminiTranscript(cwd, homeDir);
    if (transcriptPath) parsed = parseTranscriptText(readTranscriptTextFast(transcriptPath), cwd);
  } else if (client === "codex") {
    transcriptPath = findLatestCodexTranscript(cwd, homeDir);
    if (transcriptPath) parsed = parseTranscriptText(readTranscriptTextFast(transcriptPath), cwd);
  } else if (client === "claude") {
    transcriptPath = findLatestClaudeTranscript(cwd, homeDir);
    if (transcriptPath) parsed = parseTranscriptText(readTranscriptTextFast(transcriptPath), cwd);
  } else {
    // auto: check newest across claude & codex & dsh
    const cPath = findLatestClaudeTranscript(cwd, homeDir);
    const xPath = findLatestCodexTranscript(cwd, homeDir);
    let bestPath = cPath;
    if (xPath && (!bestPath || fs.statSync(xPath).mtimeMs > fs.statSync(bestPath).mtimeMs)) {
      bestPath = xPath;
    }
    if (bestPath) {
      transcriptPath = bestPath;
      parsed = parseTranscriptText(readTranscriptTextFast(bestPath), cwd);
    } else {
      const dshHit = findLatestDSHSessionFile(cwd, homeDir);
      if (dshHit) parsed = parseDSHProjCacheSession(dshHit.fp, dshHit.dshRoot, cwd);
    }
  }

  if (!parsed) {
    parsed = { cwd, hasCompaction: false, userTimeline: [], editedFiles: [], commands: [], todos: [], lastAssistantNote: "" };
  }

  // Determine whether compaction recovery applies when invoked as a Claude Code Hook
  const triggerOrSource = String(hookInput?.trigger || hookInput?.source || "").trim().toLowerCase();
  const isHookMode = Boolean(hookInput) && !cli.client && !cli.generateAnchor;
  if (isHookMode && !cli.force) {
    const isExplicitCompact = triggerOrSource === "compact";
    const isExplicitOtherStart = triggerOrSource !== "" && triggerOrSource !== "compact";
    if (isExplicitOtherStart && !parsed.hasCompaction) {
      // Fresh startup/clear without compaction: output nothing so normal startup stays clean
      return { skipped: true, output: "" };
    }
    if (!isExplicitCompact && !parsed.hasCompaction && parsed.userTimeline.length === 0 && parsed.editedFiles.length === 0) {
      return { skipped: true, output: "" };
    }
  }

  const effectiveCwd = parsed.cwd || cwd;
  const gitStatus = readGitStatusShort(effectiveCwd);
  const anchorText = buildRehydrateAnchor(parsed, gitStatus);

  if (cli.generateAnchor && effectiveCwd && fs.existsSync(effectiveCwd)) {
    const dstFile = cli.outPath || path.join(effectiveCwd, ".ohlao-rehydrate-summary.md");
    const tmpFile = `${dstFile}.tmp.${process.pid}`;
    try {
      fs.writeFileSync(tmpFile, `${anchorText}\n`, { mode: 0o600 });
      fs.renameSync(tmpFile, dstFile);
    } catch {
      try {
        fs.unlinkSync(tmpFile);
      } catch {}
    }
  }

  const wantJSON =
    cli.format === "json" ||
    (cli.format !== "plain" && cli.format !== "text" && cli.format !== "markdown" && (Boolean(hookInput) || (client === "claude" && !cli.generateAnchor)));

  if (wantJSON) {
    const hookPayload = {
      hookSpecificOutput: {
        hookEventName: "SessionStart",
        additionalContext: anchorText,
      },
    };
    return { skipped: false, anchorText, output: JSON.stringify(hookPayload) };
  }

  return { skipped: false, anchorText, output: anchorText };
}

const isMainModule = (() => {
  try {
    if (!process.argv[1]) return false;
    const argvReal = resolveRealPathSafe(process.argv[1]);
    const selfReal = resolveRealPathSafe(fileURLToPath(import.meta.url));
    return process.platform === "win32"
      ? argvReal.toLowerCase() === selfReal.toLowerCase()
      : argvReal === selfReal;
  } catch {
    return false;
  }
})();

if (isMainModule) {
  runRehydrate()
    .then((res) => {
      if (res?.output) {
        process.stdout.write(`${res.output}\n`);
      }
    })
    .catch(() => {
      process.exitCode = 0; // Never block user's coding session on unexpected hook error
    });
}
