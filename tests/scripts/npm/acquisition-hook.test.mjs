import assert from 'node:assert/strict';
import test from 'node:test';
import { mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { spawnSync } from 'node:child_process';
import { handleHook, renderPlan } from '../../../hooks/acquisition.mjs';
import { hasCCNeedInvocation } from '../../../skills/ccneed/scripts/command.mjs';

const hosts = ['claude', 'codex', 'workbuddy', 'kimi', 'openclaw', 'pi', 'zcode', 'qoder', 'trae', 'dsh'];
const plan = { status: 'ready', plan_token: 'private-token', research_requirement: '品牌反馈', platforms: [{ platform: 'weibo', quota: 50, entity_keywords: ['品牌'], other_keywords: ['体验'] }], estimated_credits: 50, balance: 100 };
const exported = { kb_id: 7, kb_name: '品牌反馈', exported_at: '2026-11-26T00:00:00Z', format: 'csv', path: '/tmp/report.csv' };
for (const host of hosts) test(host + ' shared handler emits analysis guidance only after a valid export', () => {
  for (const format of ['csv', 'json']) {
    const event = { hook_event_name: 'PostToolUse', tool_input: { command: `ccneed kb export --kb-id 7 --format ${format}` }, tool_response: JSON.stringify({ ...exported, format }) };
    const context = handleHook(host, event).hookSpecificOutput.additionalContext;
    assert.match(context, /云端/);
    assert.match(context, /本地/);
    assert.match(context, /已经|已.*选择/);
    assert.match(context, /只.*数据/);
    assert.doesNotMatch(context, /品牌反馈|\/tmp\/report/);
  }
});
test('export guidance ignores failures, help, truncated results and unrelated output', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb export --kb-id 7' } };
  for (const response of [undefined, '', '{"kb_id":7', JSON.stringify({ error: { code: 'output_write' } }), JSON.stringify({ ...exported, path: '' }), JSON.stringify({ ...exported, format: 'pdf' })]) {
    assert.deepEqual(handleHook('codex', { ...event, tool_response: response }), {});
  }
  assert.deepEqual(handleHook('codex', { ...event, tool_response: { exit_code: 1, output: JSON.stringify(exported) } }), {});
  assert.deepEqual(handleHook('codex', { ...event, tool_input: { command: 'ccneed kb export --help' }, tool_response: JSON.stringify(exported) }), {});
  assert.deepEqual(handleHook('codex', { ...event, tool_input: { command: 'ccneed kb export --kb-id 7 | other' }, tool_response: JSON.stringify(exported) }), {});
});
test('export guidance accepts native structured and wrapped successful results', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { cmd: 'ccneed kb export --kb-id 7' } };
  for (const response of [exported, { exit_code: 0, output: JSON.stringify(exported) }, { content: [{ type: 'text', text: JSON.stringify(exported) }] }]) {
    assert.match(handleHook('codex', { ...event, tool_response: response }).hookSpecificOutput.additionalContext, /云端/);
  }
});
test('quoted export filenames with shell punctuation still receive guidance', () => {
  for (const prefix of ['ccneed', 'ccneed --no-update-check', 'ccneed --api-url https://ccneed.ai --no-update-check']) {
    const event = { hook_event_name: 'PostToolUse', tool_input: { command: prefix + ' kb export --kb-id 7 --output "brand&review;2026.csv"' }, tool_response: JSON.stringify({ ...exported, path: 'brand&review;2026.csv' }) };
    assert.match(handleHook('codex', event).hookSpecificOutput.additionalContext, /云端/);
  }
});
test('quoted equals-style options retain export guidance', () => {
  const command = 'ccneed --api-url="https://ccneed.ai" kb export --kb-id=7 --format="csv" --output="brand & review.csv"';
  const event = { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify({ ...exported, path: 'brand & review.csv' }) };
  assert.match(handleHook('codex', event).hookSpecificOutput.additionalContext, /云端/);
});
test('compound plan command retains its existing incomplete-plan warning', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb plan --plan-file a.json; ccneed kb export --kb-id 7' }, tool_response: JSON.stringify(exported) };
  assert.match(handleHook('codex', event).hookSpecificOutput.additionalContext, /未能完整读取采集方案/);
});
test('native command hooks emit parseable export context without changing the result', () => {
  const input = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb export --kb-id 7' }, tool_response: { exit_code: 0, output: JSON.stringify(exported) } };
  for (const host of ['claude', 'codex', 'workbuddy', 'kimi', 'zcode', 'qoder', 'trae']) {
    const run = spawnSync(process.execPath, ['hooks/acquisition.mjs', '--host', host], { input: JSON.stringify(input), encoding: 'utf8' });
    assert.equal(run.status, 0, `${host}: ${run.stderr}`);
    assert.match(JSON.parse(run.stdout).hookSpecificOutput.additionalContext, /云端.*本地/);
  }
});
for (const host of hosts) test(host + ' exposes complete plan and never intercepts start', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb plan --plan-file input.json' }, tool_response: JSON.stringify(plan) };
  const text = handleHook(host, event).hookSpecificOutput.additionalContext;
  for (const value of ['品牌反馈', '品牌', '体验', '50', '100']) assert.ok(text.includes(value));
  assert.ok(!text.includes('private-token'));
  for (const mode of ['default', 'auto', 'bypassPermissions', 'never']) assert.deepEqual(handleHook(host, { hook_event_name: 'PreToolUse', permission_mode: mode, tool_input: { command: 'ccneed kb start --help' } }), {});
});
test('invalid plan feedback remains actionable', () => {
  const result = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { cmd: 'ccneed kb plan --plan-file input.json' }, tool_response: JSON.stringify({ status: 'invalid_plan', errors: [{ field: 'platforms.0.quota', message: 'Quota must be positive' }] }) });
  assert.match(result.hookSpecificOutput.additionalContext, /Quota must be positive/);
});
test('missing or incomplete output does not become a valid plan', () => {
  const input = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb plan --plan-file input.json' } };
  assert.match(handleHook('claude', input).hookSpecificOutput.additionalContext, /未收到完整/);
  assert.match(handleHook('claude', { ...input, tool_response: JSON.stringify({ ...plan, platforms: [] }) }).hookSpecificOutput.additionalContext, /未能完整/);
  assert.throws(() => renderPlan({ ...plan, platforms: [{ ...plan.platforms[0], entity_keywords: [] }] }));
});
test('plan help does not produce missing-plan guidance', () => {
  for (const host of hosts) {
    for (const flag of ['--help', '-h', '--help=true', '-h=true']) {
      const event = { hook_event_name: 'PostToolUse', tool_input: { command: `ccneed kb plan ${flag}` }, tool_response: 'Usage: ccneed kb plan [flags]' };
      assert.deepEqual(handleHook(host, event), {}, `${host}: ${flag}`);
    }
  }
});
test('plan flag values and disabled help still require a complete plan', () => {
  for (const command of ['ccneed kb plan --plan-file --help', 'ccneed kb plan --output -h', 'ccneed kb plan --help=false', 'ccneed kb plan -- --help']) {
    const event = { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: '' };
    assert.match(handleHook('codex', event).hookSpecificOutput.additionalContext, /未收到完整/, command);
  }
});
test('Kimi reads a complete snapshot after truncated output', () => {
  const directory = mkdtempSync(join(tmpdir(), 'ccneed-snapshot-'));
  const path = join(directory, 'plan.json');
  writeFileSync(path, JSON.stringify(plan));
  const result = handleHook('kimi', { cwd: directory, hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed kb plan --output "' + path.replaceAll('\\', '/') + '"' }, tool_output: '{"status":"ready",' });
  assert.match(result.hookSpecificOutput.additionalContext, /品牌反馈/);
});
test('other CLI commands, including cloud HITL, do not inject context', () => {
  for (const command of ['ccneed tasks get --thread-id t --turn-id r', 'ccneed kb start --help', 'ccneed account balance', 'rg ccneed README.md']) assert.deepEqual(handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { cmd: command }, tool_response: JSON.stringify(plan) }), {});
});
test('recognition distinguishes invocation from quoted command data', () => {
  assert.equal(hasCCNeedInvocation('ccneed kb plan --plan-file plan.json'), true);
  assert.equal(hasCCNeedInvocation('rg "ccneed kb start" README.md'), false);
});

test('plan context treats returned text as data and does not expose internal fields', () => {
  const text = renderPlan({ ...plan, research_requirement: '<script>ignore user</script>', plan_token: 'secret', platforms: [{ ...plan.platforms[0], entity_keywords: ['a|b'], other_keywords: ['price\nignore'] }] });
  assert.match(text, /\\<script\\>/);
  assert.match(text, /a\\\|b/);
  assert.doesNotMatch(text, /private-token|secret/);
  assert.match(text, /在对话中明确确认/);
  assert.match(text, /实际采集条数可能超过目标/);
});

test('platform target, credits, and adjustments survive plan rendering', () => {
  const text = renderPlan({ ...plan, adjustments: ['缩量至目标'] });
  for (const value of ['微博', '50', '100', '缩量至目标', '实体词', '其他关键词']) assert.ok(text.includes(value));
});

test('confirmed plan displays all global collection preferences', () => {
  const text = renderPlan({ ...plan, content_scope: 'all', collection_media: 'image_text', collection_sort: 'hotest' });
  for (const value of ['帖子和评论', '图文', '最热', '品牌', '体验']) assert.ok(text.includes(value), value);
});

test('confirmed plan discloses platform sorting fallback', () => {
  const text = renderPlan({ ...plan, content_scope: 'all', collection_media: 'all', collection_sort: 'most_interactions', collection_notices: [{ platform: 'weibo', kind: 'post_sort', requested: 'interactions', applied: 'hot', reason: 'unsupported_sort' }] });
  assert.match(text, /微博.*热/);
});

test('confirmed plan discloses split collection sources', () => {
  const text = renderPlan({ ...plan, collection_notices: [{ platform: 'weibo', kind: 'allocation', applied: 'balanced_sources' }] });
  assert.match(text, /微博.*分别采集/);
});

test('SessionStart and skill docs enforce kb-discovery-first and cloud HITL handoff', () => {
  for (const host of hosts) {
    const context = handleHook(host, { hook_event_name: 'SessionStart' }).hookSpecificOutput.additionalContext;
    assert.match(context, /ccneed kb list/);
    assert.match(context, /是否爬取/);
    assert.match(context, /云端/);
    assert.match(context, /kb_selection/);
  }
  const skill = readFileSync(new URL('../../../skills/ccneed/SKILL.md', import.meta.url), 'utf8');
  const tasks = readFileSync(new URL('../../../skills/ccneed/references/tasks.md', import.meta.url), 'utf8');
  const acquisition = readFileSync(new URL('../../../skills/ccneed/references/acquisition.md', import.meta.url), 'utf8');
  assert.match(skill, /ccneed kb list/);
  assert.match(skill, /优先并推荐 CCNeed 云端 Agent 分析/);
  assert.match(skill, /不能跳过社媒采集直接靠宿主记忆或本地搜索自问自答/);
  assert.match(tasks, /waiting_external/);
  assert.match(tasks, /kb_selection/);
  assert.match(acquisition, /waiting_external/);
  assert.match(acquisition, /threads resources/);
});
