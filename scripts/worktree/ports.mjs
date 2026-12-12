#!/usr/bin/env node
// template-CLAUDE.md extras/worktree/ports.mjs @ 681ddca7e9ae
// Each local server's port, so servers in parallel worktrees don't collide; usage, algorithm and test vectors: README.md beside it in the template named below.

import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const FIRST = 20000; // below Linux's ephemeral range (32768+), above the usual dev servers
const LAST = 29999;
const BLOCK_FILE = 'worktree-port-block'; // in the worktree's git dir: the block start, kept for its life

// Run from a git hook, GIT_DIR & co. would override every `cwd`.
export const gitEnv = () => Object.fromEntries(Object.entries(process.env).filter(([k]) => !k.startsWith('GIT_')));
export const git = (cwd, ...args) =>
  execFileSync('git', args, { cwd, env: gitEnv(), encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();

// <root>/.claude/worktree.json, every key optional.
export function readConfig(root) {
  try {
    return JSON.parse(fs.readFileSync(path.join(root, '.claude', 'worktree.json'), 'utf8'));
  } catch (e) {
    if (e.code === 'ENOENT') return {};
    throw e;
  }
}

// One JSON line per run in ${CLAUDE_LOG_DIR:-~/.claude/logs}/<name>.jsonl, as user/lib/log.sh writes them; never throws.
export function log(name, fields, t0) {
  try {
    const dir = process.env.CLAUDE_LOG_DIR || path.join(os.homedir(), '.claude', 'logs');
    let repo = '';
    try {
      repo = path.basename(path.dirname(git(process.cwd(), 'rev-parse', '--path-format=absolute', '--git-common-dir')));
    } catch {}
    fs.mkdirSync(dir, { recursive: true });
    const ts = new Date().toISOString().replace(/\.\d+Z$/, 'Z');
    const line = { ts, duration_ms: Date.now() - t0, repo, ...fields };
    fs.appendFileSync(path.join(dir, `${name}.jsonl`), JSON.stringify(line) + '\n');
  } catch {}
}

// The block a path hashes to, as its first port.
export function hashedBlock(realpath, blockSize) {
  const n = Math.floor((LAST - FIRST + 1) / blockSize);
  return FIRST + (crypto.createHash('sha256').update(realpath).digest().readUInt32BE(0) % n) * blockSize;
}

// Worktrees oldest first, aged by commondir's mtime: written once, while the directory's change with every index write.
function siblings(common) {
  const dir = path.join(common, 'worktrees');
  let ids = [];
  try {
    ids = fs.readdirSync(dir);
  } catch {}
  return ids
    .flatMap((id) => {
      const gitDir = path.join(dir, id);
      try {
        const wt = path.dirname(fs.readFileSync(path.join(gitDir, 'gitdir'), 'utf8').trim());
        return [{ id, gitDir, path: fs.realpathSync(wt), age: fs.statSync(path.join(gitDir, 'commondir')).mtimeMs }];
      } catch {
        return []; // its directory is gone: it holds no block
      }
    })
    .sort((a, b) => a.age - b.age || (a.id < b.id ? -1 : 1));
}

// A worktree's block start: the stored one, else the first from its hashed one free of reserved ports and older siblings.
function blockOf(i, all, cfg, memo) {
  if (memo.has(i)) return memo.get(i);
  const size = cfg.blockSize ?? 10;
  const reserved = cfg.reserved ?? [];
  let start;
  try {
    start = Number(fs.readFileSync(path.join(all[i].gitDir, BLOCK_FILE), 'utf8'));
  } catch {}
  if (!Number.isInteger(start)) {
    const n = Math.floor((LAST - FIRST + 1) / size);
    const h = (hashedBlock(all[i].path, size) - FIRST) / size;
    for (let k = 0; k < n && start === undefined; k++) {
      const s = FIRST + ((h + k) % n) * size;
      if (reserved.some((p) => p >= s && p < s + size)) continue;
      if (all.slice(0, i).some((_, j) => blockOf(j, all, cfg, memo) === s)) continue;
      start = s;
    }
    if (start === undefined) throw new Error('no free port block left');
  }
  memo.set(i, start);
  return start;
}

export function portOf(service, cwd = process.cwd(), env = process.env) {
  const top = git(cwd, 'rev-parse', '--show-toplevel');
  const cfg = readConfig(top);
  const svc = cfg.ports?.[service];
  if (!svc) throw new Error(`unknown service ${service}: add it to .claude/worktree.json's ports`);
  const key = `${service.toUpperCase().replace(/[^A-Z0-9]/g, '_')}_PORT`;
  if (env[key]) return Number(env[key]);
  const gitDir = git(cwd, 'rev-parse', '--path-format=absolute', '--git-dir');
  const common = git(cwd, 'rev-parse', '--path-format=absolute', '--git-common-dir');
  // --git-dir, not .git being a file: a submodule's .git is a file too
  if (gitDir === common || env.CI) return svc.base;
  const offset = svc.offset ?? 0;
  if (offset >= (cfg.blockSize ?? 10)) throw new Error(`${service}'s offset ${offset} is outside its block (blockSize)`);
  const all = siblings(common);
  const i = all.findIndex((w) => w.gitDir === fs.realpathSync(gitDir));
  if (i < 0) throw new Error(`${gitDir} isn't among ${common}/worktrees`);
  const start = blockOf(i, all, cfg, new Map());
  const file = path.join(gitDir, BLOCK_FILE);
  if (!fs.existsSync(file)) fs.writeFileSync(file, `${start}\n`);
  return start + offset;
}

if (process.argv[1] && fs.realpathSync(process.argv[1]) === fs.realpathSync(fileURLToPath(import.meta.url))) {
  const t0 = Date.now();
  const service = process.argv[2];
  try {
    if (!service) throw new Error('usage: node ports.mjs <service>');
    const port = portOf(service);
    console.log(port);
    log('ports', { outcome: 'ok', service, port }, t0);
  } catch (e) {
    console.error(`ports: ${e.message}`);
    log('ports', { outcome: 'error', service }, t0);
    process.exitCode = 1;
  }
}
