import assert from 'node:assert/strict';
import test from 'node:test';
import { spawnSync } from 'node:child_process';

const run = input => {
  const result = spawnSync(process.execPath, ['hooks/acquisition.mjs', '--host', 'kimi'], { input: JSON.stringify(input), encoding: 'utf8' });
  assert.equal(result.status, 0, result.stderr);
  return JSON.parse(result.stdout);
};
const event = (command, output) => ({ hook_event_name: 'PostToolUse', tool_input: { command }, tool_output: output });
const exported = JSON.stringify({ kb_id: 7, format: 'csv', path: '/tmp/report.csv' });
const plan = JSON.stringify({ status: 'ready', research_requirement: '品牌反馈', platforms: [{ platform: 'weibo', quota: 50, entity_keywords: ['品牌'], other_keywords: ['体验'] }], estimated_credits: 50, balance: 100 });

test('Kimi preserves the original export result and appends analysis guidance', () => {
  const result = run(event('ccneed kb export --kb-id 7', exported));
  assert.ok(result.hookSpecificOutput.updatedToolOutput.startsWith(exported));
  assert.match(result.hookSpecificOutput.updatedToolOutput, /云端.*本地/);
});

test('Kimi preserves the original plan and appends complete confirmation guidance', () => {
  const result = run(event('ccneed kb plan --plan-file plan.json', plan));
  assert.ok(result.hookSpecificOutput.updatedToolOutput.startsWith(plan));
  for (const value of ['品牌反馈', '品牌', '体验', '50', '100']) assert.ok(result.hookSpecificOutput.updatedToolOutput.includes(value));
});

test('Kimi does not replace truncated, unknown, failed, or unrelated tool output', () => {
  const atLimit = exported.padEnd(2000, ' ');
  for (const input of [event('ccneed kb export --kb-id 7', atLimit), event('ccneed kb export --kb-id 7', undefined), event('ccneed kb export --kb-id 7', '{"error":"failed"}'), event('ccneed account balance', exported)]) assert.deepEqual(run(input), {});
  const complete = exported.padEnd(1999, ' ');
  assert.ok(run(event('ccneed kb export --kb-id 7', complete)).hookSpecificOutput.updatedToolOutput.startsWith(complete));
});

test('Kimi SessionStart keeps the original context format', () => {
  const result = run({ hook_event_name: 'SessionStart' });
  assert.match(result.hookSpecificOutput.additionalContext, /--agent kimi/);
});
