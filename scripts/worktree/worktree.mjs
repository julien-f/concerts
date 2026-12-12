#!/usr/bin/env node
// template-CLAUDE.md extras/worktree/worktree.mjs @ 681ddca7e9ae
// Worktrees for parallel sessions and agents (hook, create, unhook, land, gc); usage and config: README.md beside it in the template named below.

import { spawnSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { git, gitEnv, log, readConfig } from './ports.mjs';

const PROC = '/proc';

class Refusal extends Error {}
const refuse = (message, outcome = 'refused') => {
  throw Object.assign(new Refusal(message), { outcome });
};
const tryGit = (cwd, ...args) => {
  const r = spawnSync('git', args, { cwd, env: gitEnv(), encoding: 'utf8' });
  return { ok: r.status === 0, out: (r.stdout ?? '').trim(), err: (r.stderr ?? '').trim() };
};

// `git worktree list --porcelain` as [{ path, head, branch, detached, locked }], the main checkout first.
export function worktrees(cwd) {
  return git(cwd, 'worktree', 'list', '--porcelain', '-z')
    .split('\0\0')
    .filter(Boolean)
    .map((block) => {
      const w = {};
      for (const line of block.split('\0')) {
        const [k, ...v] = line.split(' ');
        const value = v.join(' ');
        if (k === 'worktree') w.path = value;
        else if (k === 'HEAD') w.head = value;
        else if (k === 'branch') w.branch = value.replace(/^refs\/heads\//, '');
        else if (k === 'detached') w.detached = true;
        else if (k === 'locked') w.locked = value;
        else if (k === 'prunable') w.prunable = true;
      }
      return w;
    });
}

// stat(pid): { ppid, start, comm } from /proc, or undefined when it isn't running (or there is no /proc).
function stat(pid) {
  try {
    const s = fs.readFileSync(`${PROC}/${pid}/stat`, 'utf8');
    const f = s.slice(s.lastIndexOf(') ') + 2).split(' '); // comm may hold spaces and parentheses
    return { ppid: Number(f[1]), start: f[19], comm: s.slice(s.indexOf('(') + 1, s.lastIndexOf(') ')) };
  } catch {
    return undefined;
  }
}

// This process and its ancestors' pids.
function ancestors() {
  const pids = new Set();
  for (let p = process.pid; p > 1 && !pids.has(p); p = stat(p)?.ppid ?? 0) pids.add(p);
  return pids;
}

// The nearest Claude Code process above this one, { pid, start }: native installs are named claude, npm ones run node.
function claudeSession() {
  for (let p = stat(process.pid)?.ppid; p > 1; ) {
    const s = stat(p);
    if (!s) return undefined;
    if (s.comm === 'claude') return { pid: p, start: s.start };
    if (s.comm === 'node') {
      let argv = [];
      try {
        argv = fs.readFileSync(`${PROC}/${p}/cmdline`, 'utf8').split('\0');
      } catch {}
      if (argv.some((a) => /claude-code\/cli\.m?js$|(^|\/)claude$/.test(a))) return { pid: p, start: s.start };
    }
    p = s.ppid;
  }
  return undefined;
}

// The lock reason leftovers.sh parses, as Claude Code writes it.
const lockReason = (name, { pid, start }) => `claude session ${name} (pid ${pid} start ${start})`;
const parseLock = (reason) => {
  const m = /^claude session .*\(pid (\d+)(?: start (\d+))?\)/.exec(reason ?? '');
  return m && { pid: Number(m[1]), start: m[2] };
};
// A process with that pid (and start time, when known) is running.
function alive({ pid, start }) {
  const s = stat(pid);
  if (s) return start === undefined || s.start === start;
  if (fs.existsSync(`${PROC}/self`)) return false;
  try {
    process.kill(pid, 0);
    return true;
  } catch (e) {
    return e.code === 'EPERM';
  }
}
// Why a worktree's lock keeps others out, or undefined: a live Claude session other than this process's own.
function foreignLock(w, mine = ancestors()) {
  if (w.locked === undefined) return undefined;
  const holder = parseLock(w.locked);
  if (!holder) return `locked: ${w.locked || 'no reason given'}`;
  if (alive(holder) && !mine.has(holder.pid)) return `in use by Claude session pid ${holder.pid}`;
  return undefined;
}

const INSTALLERS = [
  ['pnpm-lock.yaml', 'pnpm install --frozen-lockfile'],
  ['package-lock.json', 'npm ci --no-audit --no-fund'],
  ['uv.lock', 'uv sync --frozen'],
];

// create(name, cwd, command): the worktree's realpath, made ready to run; the rest goes to stderr.
function create(name, cwd, fields) {
  if (!name || name.startsWith('-') || name.split('/').includes('..')) refuse(`invalid worktree name: ${name}`);
  fields.name = name;
  const root = worktrees(cwd)[0].path;
  const cfg = readConfig(root);
  const dir = path.join(root, '.claude', 'worktrees', name.replaceAll('/', '+'));
  const lock = () => {
    const session = claudeSession();
    if (session) git(root, 'worktree', 'lock', '--reason', lockReason(name, session), dir);
    fields.locked = Boolean(session);
  };
  const existing = worktrees(root).find((w) => w.path === dir);
  if (existing) {
    const why = foreignLock(existing);
    if (why) refuse(`${dir}: ${why}`);
    if (existing.locked !== undefined) git(root, 'worktree', 'unlock', dir);
    lock();
    fields.outcome = 'existing';
    return fs.realpathSync(dir);
  }
  const branch = name.startsWith('worktree-') ? name : `worktree-${name}`;
  const base = git(cwd, 'rev-parse', '--verify', `${cfg.base ?? 'HEAD'}^{commit}`);
  const existed = fs.existsSync(dir);
  const reused = tryGit(root, 'show-ref', '--verify', '-q', `refs/heads/${branch}`).ok; // its worktree was removed
  // --no-track: a branch tracking a remote ref refuses `git branch -d` until its merge is pushed
  const add = reused
    ? tryGit(root, 'worktree', 'add', '-q', dir, branch)
    : tryGit(root, 'worktree', 'add', '-q', '--no-track', '-b', branch, dir, base);
  if (!add.ok) {
    if (!existed && fs.existsSync(dir)) fs.rmSync(dir, { recursive: true, force: true });
    tryGit(root, 'worktree', 'prune');
    if (!reused) tryGit(root, 'update-ref', '-d', `refs/heads/${branch}`, base);
    refuse(`git worktree add failed: ${add.err}`, 'add_failed');
  }
  lock();
  for (const [key, put] of [
    ['link', (src, dst) => fs.symlinkSync(src, dst)],
    ['copy', (src, dst) => fs.cpSync(src, dst, { recursive: true, verbatimSymlinks: true })],
  ]) {
    for (const p of cfg[key] ?? []) {
      const src = path.join(root, p);
      const dst = path.join(dir, p);
      if (!fs.existsSync(src) || fs.existsSync(dst)) continue;
      fs.mkdirSync(path.dirname(dst), { recursive: true });
      put(src, dst);
    }
  }
  const install = cfg.install ?? INSTALLERS.find(([lock]) => fs.existsSync(path.join(dir, lock)))?.[1];
  if (install) {
    process.stderr.write(`${dir}: ${install}\n`);
    fields.installed = spawnSync('sh', ['-c', install], { cwd: dir, env: gitEnv(), stdio: ['ignore', 2, 2] }).status === 0;
    if (!fields.installed) process.stderr.write(`warning: \`${install}\` failed in ${dir}: run it there\n`);
  }
  fields.outcome = 'created';
  return fs.realpathSync(dir);
}

// Synchronous wait, between git commands.
const pause = (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);

// The branch land and gc work against: the config's target, else the main checkout's.
function targetOf(root, cfg) {
  const t = cfg.target ?? worktrees(root)[0].branch;
  if (!t) refuse('the main checkout has no branch checked out: set target in .claude/worktree.json');
  return t;
}

const ownerOf = (dir) => {
  try {
    return fs.readFileSync(path.join(dir, 'owner'), 'utf8');
  } catch {
    return undefined;
  }
};
// Removes the lock dir if owner still holds it; moved aside first, as a takeover may replace it at any time.
function dropLock(dir, owner) {
  const aside = `${dir}.aside-${process.pid}-${crypto.randomUUID()}`;
  try {
    fs.renameSync(dir, aside);
  } catch {
    return;
  }
  if (ownerOf(aside) === owner) return fs.rmSync(aside, { recursive: true, force: true });
  try {
    fs.renameSync(aside, dir);
  } catch (e) {
    if (!['ENOTEMPTY', 'EEXIST'].includes(e.code)) throw e;
    fs.rmSync(aside, { recursive: true, force: true }); // a newer lock took its place
  }
}

// The land lock: a directory holding its owner, put in place by rename so it's never seen ownerless; returns its release.
export function acquireLock(common) {
  const dir = path.join(common, 'worktree-land.lock');
  const mine = `${dir}.${process.pid}`;
  const owner = `${process.pid} ${stat(process.pid)?.start ?? ''}\n`;
  fs.rmSync(mine, { recursive: true, force: true });
  let told = false;
  for (;;) {
    fs.mkdirSync(mine);
    fs.writeFileSync(path.join(mine, 'owner'), owner);
    try {
      fs.renameSync(mine, dir);
      return () => dropLock(dir, owner);
    } catch (e) {
      fs.rmSync(mine, { recursive: true, force: true });
      if (!['ENOTEMPTY', 'EEXIST'].includes(e.code)) throw e;
    }
    const seen = ownerOf(dir);
    if (seen === undefined) continue; // released meanwhile
    const [pid, start] = seen.trim().split(' ');
    const holder = { pid: Number(pid), start: start || undefined };
    if (!alive(holder)) {
      dropLock(dir, seen); // only if that dead holder still holds it
      continue;
    }
    if (!told) process.stderr.write(`waiting for the land lock held by pid ${holder.pid}\n`);
    told = true;
    pause(50);
  }
}

// A worktree rebasing or merging, as a reason, or undefined.
function pending(w) {
  for (const p of ['rebase-merge', 'rebase-apply', 'MERGE_HEAD', 'CHERRY_PICK_HEAD', 'REVERT_HEAD']) {
    const f = git(w.path, 'rev-parse', '--path-format=absolute', '--git-path', p);
    if (fs.existsSync(f)) return `a ${p.replace('_HEAD', '').replace('-', ' ').toLowerCase()} in progress`;
  }
  return undefined;
}
// The branch a worktree is rebasing (worktree list shows it detached meanwhile), or undefined.
function rebasing(w) {
  for (const p of ['rebase-merge/head-name', 'rebase-apply/head-name']) {
    try {
      const f = git(w.path, 'rev-parse', '--path-format=absolute', '--git-path', p);
      return fs.readFileSync(f, 'utf8').trim().replace(/^refs\/heads\//, '');
    } catch {}
  }
  return undefined;
}

// Moves the target from base to sha: fast-forwarded where it's checked out, else the ref; refuses with nothing moved.
function moveTarget(root, target, base, sha, mine) {
  const all = worktrees(root);
  const busy = all.find((w) => w.detached && rebasing(w) === target);
  if (busy) refuse(`${busy.path} is rebasing ${target}: nothing moved`, 'target_busy');
  const at = all.find((w) => w.branch === target);
  if (!at) {
    git(root, 'update-ref', `refs/heads/${target}`, sha, base);
    return;
  }
  const why = foreignLock(at, mine) ?? pending(at);
  if (why) refuse(`${at.path}: ${why}; nothing moved`, 'target_busy');
  for (let i = 0; ; i++) {
    const r = tryGit(at.path, 'merge', '--ff-only', '-q', sha);
    if (r.ok) return;
    // Another session's git command holds the index: wait for it
    if (!r.err.includes('index.lock') || i >= 10) {
      refuse(`${at.path} couldn't fast-forward ${target}: ${r.err}\nnothing moved`, 'target_busy');
    }
    pause(1000);
  }
}

// land <branch> [-m why]: rebases the branch onto the target in its worktree, runs the check, then moves the target.
function land(args, fields) {
  let branch;
  let message;
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '-m') message = args[++i];
    else branch = args[i];
  }
  if (!branch) refuse('usage: worktree.mjs land <branch> [-m why]', 'usage');
  Object.assign(fields, { branch, commits: 0, attempts: 0, conflicts: 0 });
  const all = worktrees(process.cwd());
  const root = all[0].path;
  const cfg = readConfig(root);
  const target = targetOf(root, cfg);
  const common = git(root, 'rev-parse', '--path-format=absolute', '--git-common-dir');
  const mine = ancestors();
  if (branch === target) refuse(`${branch} is the target`);
  const wt = all.find((w) => w.branch === branch);
  if (!wt) refuse(`${branch} has no worktree: land rebases it in its own`);
  const lock = foreignLock(wt, mine);
  if (lock) refuse(`${wt.path}: ${lock}`);
  if (git(wt.path, 'status', '--porcelain', '--untracked-files=no')) refuse(`${wt.path} has uncommitted changes: commit them first`);
  const ahead = Number(git(root, 'rev-list', '--count', `refs/heads/${target}..refs/heads/${branch}`));
  if (ahead > 1 && message === undefined) {
    refuse(`${branch} has ${ahead} commits: land it with -m '<why>', merged as "Merge ${branch}: <why>"`);
  }
  for (let attempt = 1; attempt <= 3; attempt++) {
    fields.attempts = attempt;
    const base = git(root, 'rev-parse', `refs/heads/${target}`);
    if (!tryGit(root, 'merge-base', '--is-ancestor', base, `refs/heads/${branch}`).ok) {
      const r = tryGit(wt.path, 'rebase', '-q', base);
      if (!r.ok) {
        const files = git(wt.path, 'diff', '--name-only', '--diff-filter=U').split('\n').filter(Boolean);
        tryGit(wt.path, 'rebase', '--abort');
        fields.conflicts = files.length;
        refuse(
          `rebasing ${branch} onto ${target} failed${files.length ? `, conflicts in ${files.join(', ')}` : `: ${r.err}`}; nothing moved.\n` +
            `Rebase by hand in ${wt.path} (git rebase ${target}), then rerun land.`,
          'conflict',
        );
      }
    }
    const tip = git(root, 'rev-parse', `refs/heads/${branch}`);
    const n = Number(git(root, 'rev-list', '--count', `${base}..${tip}`));
    fields.commits = n;
    if (n === 0) refuse(`${branch} has nothing to land on ${target}`, 'nothing');
    if (n > 1 && message === undefined) refuse(`${branch} has ${n} commits after the rebase: land it with -m '<why>'`);
    if (cfg.check) {
      const c = spawnSync('sh', ['-c', cfg.check], { cwd: wt.path, env: gitEnv(), stdio: ['ignore', 2, 2] });
      if (c.status !== 0) refuse(`the check failed in ${wt.path} (above): nothing moved`, 'check_failed');
    }
    const release = acquireLock(common);
    try {
      if (git(root, 'rev-parse', `refs/heads/${target}`) !== base) {
        process.stderr.write(`${target} moved during the check: rebasing again\n`);
        continue;
      }
      if (git(root, 'rev-parse', `refs/heads/${branch}`) !== tip) {
        process.stderr.write(`${branch} moved during the check: checking again\n`);
        continue;
      }
      const sha = n === 1 ? tip : git(root, 'commit-tree', `${tip}^{tree}`, '-p', base, '-p', tip, '-m', `Merge ${branch}: ${message}`);
      moveTarget(root, target, base, sha, mine);
      fields.outcome = 'landed';
      const short = sha.slice(0, 12);
      console.log(
        `landed ${branch} on ${target} (${n === 1 ? 'fast-forward' : `merge of ${n} commits`}, ${short}); ` +
          `undo: git revert ${n === 1 ? '' : '-m 1 '}${short}`,
      );
      return;
    } finally {
      release();
    }
  }
  refuse(`${target} or ${branch} kept moving: nothing landed after 3 attempts`, 'moving');
}

// Ignored files an install, a build or a test run makes again.
const REGENERABLE = ['node_modules', '.venv', 'dist', 'build', 'test-results', 'playwright-report', '__pycache__', '.pytest_cache', '.ruff_cache', '.mypy_cache'];

// dst holds the same as src: a link to it, or a copy with the same content.
function sameAs(src, dst) {
  try {
    const d = fs.lstatSync(dst);
    if (d.isSymbolicLink()) return fs.realpathSync(dst) === fs.realpathSync(src);
    const s = fs.lstatSync(src);
    if (d.isFile() && s.isFile()) return fs.readFileSync(src).equals(fs.readFileSync(dst));
    if (d.isDirectory() && s.isDirectory()) {
      const names = fs.readdirSync(src).sort();
      return names.join('\0') === fs.readdirSync(dst).sort().join('\0') && names.every((n) => sameAs(path.join(src, n), path.join(dst, n)));
    }
  } catch {}
  return false;
}

// The worktree's ignored files nothing regenerates; link/copy paths count only when they differ from the main checkout's.
function ignoredLeft(w, root, cfg) {
  const regenerable = new Set([...REGENERABLE, ...(cfg.regenerable ?? [])]);
  const shared = [...(cfg.link ?? []), ...(cfg.copy ?? [])];
  const under = (e, p) => e === p || e.startsWith(`${p}/`);
  // --directory collapses an ignored dir into one entry: open those holding a shared or regenerable path.
  const nested = [...shared, ...[...regenerable].filter((r) => r.includes('/'))];
  const expand = (e) => {
    if (!nested.some((p) => p.startsWith(`${e}/`))) return [e];
    let names;
    try {
      names = fs.readdirSync(path.join(w.path, e));
    } catch {
      return [e];
    }
    return names.flatMap((n) => expand(`${e}/${n}`));
  };
  return git(w.path, 'ls-files', '-z', '--others', '--ignored', '--exclude-standard', '--directory')
    .split('\0')
    .filter(Boolean)
    .flatMap((e) => expand(e.replace(/\/$/, '')))
    .filter(
      (e) =>
        !e.split('/').some((c) => regenerable.has(c)) &&
        ![...regenerable].some((r) => under(e, r)) &&
        !shared.some((p) => under(e, p) && sameAs(path.join(root, p), path.join(w.path, p))),
    );
}

const DAY = 24 * 3600 * 1000;

// ref => whether it's merged: in the target or origin's default branch, as leftovers.sh counts it.
function mergedTest(root, target) {
  const bases = [`refs/heads/${target}`];
  const origin = tryGit(root, 'symbolic-ref', '-q', 'refs/remotes/origin/HEAD');
  if (origin.ok) bases.push(origin.out);
  return (ref) => bases.some((b) => tryGit(root, 'merge-base', '--is-ancestor', ref, b).ok);
}

// gc [--dry-run]: removes merged worktrees with their branches, and merged worktree-* branches left without one.
function gc(args, fields) {
  const dry = args.includes('--dry-run');
  const all = worktrees(process.cwd());
  const root = all[0].path;
  const cfg = readConfig(root);
  const target = targetOf(root, cfg);
  const mine = ancestors();
  const here = fs.realpathSync(process.cwd());
  const inside = (dir, p) => p === dir || p.startsWith(dir + path.sep);
  const merged = mergedTest(root, target);
  Object.assign(fields, { dry_run: dry, removed: 0, kept: 0, branches: 0 });
  const verb = (v) => (dry ? `would ${v}` : v.replace(/e?$/, 'ed'));

  // Why w stays, or undefined when it can go.
  const keep = (w) => {
    if (w.prunable) return 'its directory is gone (git worktree prune)';
    // A locked worktree is never prunable
    if (!fs.existsSync(w.path)) return 'its directory is gone: unlock, then git worktree prune';
    if (inside(fs.realpathSync(w.path), here)) return 'the current directory';
    if (!w.branch) return 'detached HEAD';
    if (!merged(`refs/heads/${w.branch}`)) return `not merged into ${target}`;
    const lock = foreignLock(w, mine);
    if (lock) return lock;
    const reflog = tryGit(root, 'reflog', 'show', '--format=%H', `refs/heads/${w.branch}`).out.split('\n').filter(Boolean);
    const gitDir = git(w.path, 'rev-parse', '--path-format=absolute', '--git-dir');
    const age = Date.now() - fs.statSync(path.join(gitDir, 'commondir')).mtimeMs;
    if (reflog.length <= 1 && age < DAY) return 'no commits yet, made less than a day ago';
    const changes = git(w.path, 'status', '--porcelain', '-z').split('\0').filter(Boolean).length;
    if (changes) return `uncommitted changes (${changes} files)`;
    const ignored = ignoredLeft(w, root, cfg);
    if (ignored.length) return `ignored files nothing regenerates: ${ignored.slice(0, 5).join(', ')}${ignored.length > 5 ? ', …' : ''}`;
    return undefined;
  };

  for (const w of all.slice(1)) {
    if (!inside(path.join(root, '.claude', 'worktrees'), w.path)) continue;
    const why = keep(w);
    if (why) {
      fields.kept++;
      console.log(`kept ${w.path}: ${why}`);
      continue;
    }
    if (!dry) {
      const tip = git(root, 'rev-parse', `refs/heads/${w.branch}`);
      if (w.locked !== undefined) git(root, 'worktree', 'unlock', w.path);
      git(root, 'worktree', 'remove', '--force', w.path);
      git(root, 'update-ref', '-d', `refs/heads/${w.branch}`, tip);
    }
    fields.removed++;
    console.log(`${verb('remove')} ${w.path} (${w.branch})`);
  }
  const checkedOut = new Set((dry ? all : worktrees(root)).flatMap((w) => [w.branch, rebasing(w)]));
  const refs = git(root, 'for-each-ref', '--format=%(refname:lstrip=2) %(objectname)', 'refs/heads/worktree-*');
  for (const [b, sha] of refs.split('\n').filter(Boolean).map((l) => l.split(' '))) {
    if (checkedOut.has(b) || b === target || !merged(sha)) continue;
    if (!dry) git(root, 'update-ref', '-d', `refs/heads/${b}`, sha);
    fields.branches++;
    console.log(`${verb('delete')} branch ${b}`);
  }
  fields.outcome = 'ok';
  console.log(`${fields.removed} ${dry ? 'to remove' : 'removed'}, ${fields.kept} kept, ${fields.branches} branches ${dry ? 'to delete' : 'deleted'}`);
}

// unhook: unlocks, as a locked worktree refuses `remove --force`; the branch goes only if merged (Claude Code never deletes it).
function unhook(fields) {
  const { worktree_path: p } = JSON.parse(fs.readFileSync(0, 'utf8'));
  fields.name = path.basename(p ?? '');
  if (!p || !fs.existsSync(p)) {
    fields.outcome = 'gone';
    return;
  }
  const all = worktrees(p);
  const root = all[0].path;
  const real = fs.realpathSync(p);
  const w = all.slice(1).find((x) => fs.existsSync(x.path) && fs.realpathSync(x.path) === real);
  if (!w) refuse(`${p} isn't a worktree of ${root}: left in place`);
  if (w.locked !== undefined && !parseLock(w.locked)) refuse(`${p} is locked (${w.locked || 'no reason given'}): left in place`);
  const busy = foreignLock(w);
  if (busy) refuse(`${p}: ${busy}; left in place`);
  const cfg = readConfig(root);
  // Claude Code asks about uncommitted changes, not ignored files, and git-guard never sees this removal.
  const ignored = ignoredLeft(w, root, cfg);
  if (ignored.length) refuse(`${p}: ignored files nothing regenerates: ${ignored.join(', ')}; left in place`);
  if (w.locked !== undefined) git(root, 'worktree', 'unlock', w.path);
  const tip = w.branch && git(root, 'rev-parse', `refs/heads/${w.branch}`);
  const target = cfg.target ?? all[0].branch;
  const merged = target && mergedTest(root, target);
  git(root, 'worktree', 'remove', '--force', w.path);
  fields.outcome = 'removed';
  if (!w.branch) return;
  if (merged?.(tip)) {
    git(root, 'update-ref', '-d', `refs/heads/${w.branch}`, tip);
    fields.branch = 'deleted';
  } else {
    fields.branch = 'kept';
    const why = merged ? 'not merged' : 'no target to check it against (the main checkout is detached: set target in .claude/worktree.json)';
    process.stderr.write(`kept branch ${w.branch}: ${why}\n`);
  }
}

function main() {
  const t0 = Date.now();
  const [command, ...args] = process.argv.slice(2);
  const fields = { command, outcome: 'error' };
  let logName = 'worktree';
  try {
    if (command === 'hook') {
      const { name, cwd } = JSON.parse(fs.readFileSync(0, 'utf8'));
      process.stdout.write(create(name, cwd, fields) + '\n');
    } else if (command === 'create') {
      process.stdout.write(create(args[0], process.cwd(), fields) + '\n');
    } else if (command === 'unhook') {
      unhook(fields);
    } else if (command === 'land') {
      logName = 'land';
      land(args, fields);
    } else if (command === 'gc') {
      logName = 'gc';
      gc(args, fields);
    } else {
      refuse('usage: worktree.mjs hook|unhook|create <name>|land <branch> [-m why]|gc [--dry-run]', 'usage');
    }
  } catch (e) {
    if (e instanceof Refusal) fields.outcome = e.outcome;
    process.stderr.write(`worktree ${command ?? ''}: ${e instanceof Refusal ? e.message : e.stderr?.toString().trim() || e.stack}\n`);
    process.exitCode = 1;
  } finally {
    log(logName, fields, t0);
  }
}

if (process.argv[1] && fs.realpathSync(process.argv[1]) === fs.realpathSync(fileURLToPath(import.meta.url))) main();
