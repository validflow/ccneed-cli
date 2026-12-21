import assert from 'node:assert/strict';
import test from 'node:test';
import { mkdirSync, mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { updaterMain } from '../../../scripts/npm/update.mjs';
import {
  buildUpdateGuidance,
  defaultUpdateStatePath,
  readUpdateState,
  writeUpdateState,
} from '../../../skills/ccneed/scripts/update-state.mjs';
import { handleHook } from '../../../hooks/acquisition.mjs';

test('defaultUpdateStatePath matches Go os.UserCacheDir conventions per platform', () => {
  assert.equal(defaultUpdateStatePath({ platform: 'darwin', home: '/Users/alice', env: {} }), '/Users/alice/Library/Caches/ccneed/update-state.json');
  assert.equal(defaultUpdateStatePath({ platform: 'linux', home: '/home/alice', env: {} }), '/home/alice/.cache/ccneed/update-state.json');
  assert.equal(defaultUpdateStatePath({ platform: 'linux', home: '/home/alice', env: { XDG_CACHE_HOME: '/var/cache/alice' } }), '/var/cache/alice/ccneed/update-state.json');
  assert.equal(defaultUpdateStatePath({ platform: 'win32', home: '/Users/alice', env: { LOCALAPPDATA: '/Users/alice/AppData/Local' } }), '/Users/alice/AppData/Local/ccneed/update-state.json');
});

test('updaterMain supports --skip, --auto-update and --check with Club fallback to npm', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'ccneed-update-test-'));
  const statePath = join(dir, 'update-state.json');
  const pkgRoot = join(dir, 'pkg');
  mkdirSync(pkgRoot, { recursive: true });
  writeFileSync(join(pkgRoot, 'package.json'), JSON.stringify({ name: '@validflow/ccneed-cli', version: '0.1.23' }));

  const skipOut = JSON.parse(await updaterMain(['--skip', 'v0.1.25'], { statePath, root: pkgRoot }));
  assert.deepEqual(skipOut, { status: 'skipped', skipped_version: '0.1.25' });

  const autoOut = JSON.parse(await updaterMain(['--auto-update', 'on'], { statePath, root: pkgRoot }));
  assert.deepEqual(autoOut, { status: 'updated_preference', auto_update: true });

  const calls = [];
  const fetchImpl = async url => {
    calls.push(url);
    if (url.includes('ccneed.ai')) {
      return { ok: true, text: async () => JSON.stringify({ latest_version: '0.1.25', min_version: '0.1.22' }) };
    }
    throw new Error('unexpected npm call');
  };
  const checkOut = JSON.parse(await updaterMain(['--check'], { statePath, root: pkgRoot, fetchImpl }));
  assert.equal(calls.length, 1);
  assert.deepEqual(checkOut, {
    status: 'update_available',
    current_version: '0.1.23',
    latest_version: '0.1.25',
    min_version: '0.1.22',
    upgrade_required: false,
    skipped: true,
    auto_update: true,
  });

  await assert.rejects(() => updaterMain(['--skip', 'not-a-version'], { statePath, root: pkgRoot }), /valid stable version/);
  await assert.rejects(() => updaterMain(['--auto-update', 'maybe'], { statePath, root: pkgRoot }), /Use update/);
});

test('updaterMain --agent reports restart_required accurately based on hook diff and plugin status', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'ccneed-apply-test-'));
  const statePath = join(dir, 'update-state.json');
  const globalRoot = join(dir, 'npm-global');
  const globalPkg = join(globalRoot, '@validflow', 'ccneed-cli');
  mkdirSync(join(globalPkg, 'hooks'), { recursive: true });
  mkdirSync(join(globalPkg, 'skills', 'ccneed', 'scripts'), { recursive: true });
  writeFileSync(join(globalPkg, 'package.json'), JSON.stringify({ name: '@validflow/ccneed-cli', version: '0.1.24' }));
  writeFileSync(join(globalPkg, 'hooks', 'codex.json'), '{"hooks":{"SessionStart":[]}}');
  writeFileSync(join(globalPkg, 'hooks', 'acquisition.mjs'), 'export const v = 1;');
  writeFileSync(join(globalPkg, 'skills', 'ccneed', 'scripts', 'acquisition.mjs'), 'export const h = 1;');
  writeFileSync(join(globalPkg, 'skills', 'ccneed', 'SKILL.md'), '# Skill');
  writeUpdateState(statePath, { skipped_version: '0.1.25', auto_update: true });

  const npm = async () => globalRoot + '\n';

  // Case 1: hooks unchanged -> restart_required: false
  const noHookChange = JSON.parse(await updaterMain(['--agent', 'codex'], {
    statePath,
    root: globalPkg,
    npm,
    runInstaller: async () => {
      writeFileSync(join(globalPkg, 'package.json'), JSON.stringify({ name: '@validflow/ccneed-cli', version: '0.1.25' }));
      return JSON.stringify({
        status: 'installed',
        version: '0.1.25',
        agents: ['codex'],
        plugins: [{ host: 'codex', plugin_id: 'ccneed@ccneed', version: '0.1.25', status: 'installed' }],
      });
    },
  }));
  assert.equal(noHookChange.status, 'updated');
  assert.equal(noHookChange.previous_version, '0.1.24');
  assert.equal(noHookChange.version, '0.1.25');
  assert.equal(noHookChange.hooks_changed, false);
  assert.equal(noHookChange.restart_required, false);
  assert.equal(noHookChange.skill_path, join(globalPkg, 'skills', 'ccneed', 'SKILL.md'));
  const saved = readUpdateState(statePath);
  assert.equal(saved.cli_version, '0.1.25');
  assert.equal(saved.skipped_version, '');
  assert.equal(saved.auto_update, true);

  // Case 2: hooks changed -> restart_required: true
  const withHookChange = JSON.parse(await updaterMain(['--agent', 'codex'], {
    statePath,
    root: globalPkg,
    npm,
    runInstaller: async () => {
      writeFileSync(join(globalPkg, 'package.json'), JSON.stringify({ name: '@validflow/ccneed-cli', version: '0.1.26' }));
      writeFileSync(join(globalPkg, 'hooks', 'codex.json'), '{"hooks":{"SessionStart":[{"changed":true}]}}');
      return JSON.stringify({
        status: 'installed',
        version: '0.1.26',
        agents: ['codex'],
        plugins: [{ host: 'codex', plugin_id: 'ccneed@ccneed', version: '0.1.26', status: 'installed' }],
      });
    },
  }));
  assert.equal(withHookChange.hooks_changed, true);
  assert.equal(withHookChange.restart_required, true);
});

test('buildUpdateGuidance and hooks handle ask, auto, skip, min_version, drift and 426', () => {
  const ask = buildUpdateGuidance({ host: 'codex', pluginVersion: '0.1.23', state: { latest_version: '0.1.25' } });
  assert.match(ask, /三选一/);
  assert.match(ask, /ccneed update --agent codex/);
  assert.match(ask, /ccneed update --skip 0.1.25/);

  const skipped = buildUpdateGuidance({ host: 'codex', pluginVersion: '0.1.23', state: { latest_version: '0.1.25', skipped_version: '0.1.25' } });
  assert.equal(skipped, '');

  const required = buildUpdateGuidance({ host: 'codex', pluginVersion: '0.1.23', state: { latest_version: '0.1.25', min_version: '0.1.24', skipped_version: '0.1.25' } });
  assert.match(required, /低于服务端最低兼容版本 0.1.24/);

  const auto = buildUpdateGuidance({ host: 'claude', pluginVersion: '0.1.23', state: { latest_version: '0.1.25', auto_update: true } });
  assert.match(auto, /已开启自动更新/);
  assert.match(auto, /ccneed update --agent claude/);

  const drift = buildUpdateGuidance({ host: 'codex', pluginVersion: '0.1.23', state: { latest_version: '0.1.24', cli_version: '0.1.24' } });
  assert.match(drift, /0.1.24/);

  const session = handleHook('codex', { hook_event_name: 'SessionStart' }, { pluginVersion: '0.1.23', updateState: { latest_version: '0.1.25' } });
  assert.match(session.hookSpecificOutput.additionalContext, /\[CCNeed 更新\]/);

  const post426 = handleHook('codex', {
    hook_event_name: 'PostToolUse',
    tool_input: { command: 'ccneed kb list' },
    tool_response: {
      exit_code: 1,
      stdout: JSON.stringify({
        error: { code: 'upgrade_required', http_status: 426 },
        upgrade: { min_version: '0.1.24', latest_version: '0.1.25', command: 'ccneed update' },
      }),
    },
  });
  assert.match(post426.hookSpecificOutput.additionalContext, /426/);
  assert.match(post426.hookSpecificOutput.additionalContext, /ccneed update --agent codex/);

  const openclawFallback = handleHook('openclaw', {
    hook_event_name: 'PostToolUse',
    tool_input: { command: 'ccneed kb list' },
    tool_response: JSON.stringify({ items: [] }),
  }, { pluginVersion: '0.1.23', updateState: { latest_version: '0.1.25' } });
  assert.match(openclawFallback.hookSpecificOutput.additionalContext, /ccneed update --agent openclaw/);
});

test('all 10 coding agent hosts propagate 426 upgrade_required and plugin version lookup works for Trae layout', async () => {
  const { readPluginVersion } = await import('../../../skills/ccneed/scripts/update-state.mjs');
  const { registerOpenClaw } = await import('../../../plugins/openclaw.mjs');
  const { default: registerPi } = await import('../../../plugins/pi.mjs');
  const { apply: applyDsh } = await import('../../../plugins/dsh/index.mjs');

  // Verify Trae standalone plugin manifest lookup without package.json.
  const traeRoot = mkdtempSync(join(tmpdir(), 'ccneed-trae-ver-'));
  mkdirSync(join(traeRoot, '.codex-plugin'), { recursive: true });
  mkdirSync(join(traeRoot, 'skills', 'ccneed', 'scripts'), { recursive: true });
  writeFileSync(join(traeRoot, '.codex-plugin', 'plugin.json'), JSON.stringify({ name: 'ccneed', version: '0.1.24' }));
  assert.equal(readPluginVersion(join(traeRoot, 'skills', 'ccneed', 'scripts')), '0.1.24');

  const payload426 = JSON.stringify({
    error: { code: 'upgrade_required', http_status: 426 },
    upgrade: { current_version: '0.1.23', min_version: '0.1.24', latest_version: '0.1.25', command: 'ccneed update' },
  });

  // Command-hook hosts (7 hosts).
  for (const host of ['claude', 'codex', 'workbuddy', 'kimi', 'zcode', 'qoder', 'trae']) {
    const res = handleHook(host, {
      hook_event_name: 'PostToolUse',
      tool_input: { command: 'ccneed kb list' },
      tool_response: { exit_code: 1, stdout: payload426 },
    });
    assert.match(res.hookSpecificOutput.additionalContext, new RegExp(`ccneed update --agent ${host}`), host);
  }

  // OpenClaw native event plugin on isError=true 426.
  const ocHandlers = new Map();
  registerOpenClaw({ on: (name, fn) => ocHandlers.set(name, fn) });
  const ocCtx = { sessionKey: 's1', workspaceDir: traeRoot };
  ocHandlers.get('before_tool_call')({ toolName: 'exec', toolCallId: 'c1', params: { command: 'ccneed kb list' } }, ocCtx);
  const ocRes = ocHandlers.get('tool_result_persist')({
    toolName: 'exec',
    toolCallId: 'c1',
    message: { isError: true, content: [{ type: 'text', text: payload426 }] },
  }, ocCtx);
  assert.match(ocRes.message.content.at(-1).text, /ccneed update --agent openclaw/);

  // Pi native event plugin on isError=true 426.
  const piHandlers = new Map();
  registerPi({ on: (name, fn) => piHandlers.set(name, fn) });
  const piRes = piHandlers.get('tool_result')({
    toolName: 'bash',
    isError: true,
    input: { command: 'ccneed kb list' },
    content: [{ type: 'text', text: payload426 }],
  }, { cwd: traeRoot, sessionManager: { getSessionId: () => 'pi-s1' } });
  assert.match(piRes.content.at(-1).text, /ccneed update --agent pi/);

  // DSH Cordis plugin on result.isError=true 426.
  const dshListeners = new Map();
  applyDsh({
    skills: { register() {} },
    tools: { guard() {} },
    workingDirectory: { get: () => traeRoot },
    on: (name, fn) => dshListeners.set(name, fn),
  });
  const dshRes = await dshListeners.get('tools/post-execute')(
    { name: 'bash', arguments: { command: 'ccneed kb list' }, agent: { id: 'a1', session: { id: 's1' } }, signal: new AbortController().signal },
    { isError: true, value: { stdout: { text: payload426 } }, content: [{ type: 'text', text: payload426 }] },
    async () => ({ kind: 'accept' }),
  );
  assert.match(dshRes.additionalContexts[0].content[0].text, /ccneed update --agent dsh/);
});
