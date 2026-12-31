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
const paymentGuide = { status: 'payment_guide', pricing_url: 'https://ccneed.ai/pricing', instruction: 'Open the CCNeed pricing page to continue.' };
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
test('payment command gives every host a pricing-page opening instruction', () => {
  for (const host of hosts) {
    for (const command of ['ccneed payment', 'ccneed pay', 'ccneed --no-update-check payment']) {
      const event = { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(paymentGuide) };
      const context = handleHook(host, event).hookSpecificOutput.additionalContext;
      assert.match(context, /https:\/\/ccneed\.ai\/pricing/);
      assert.match(context, /直接打开/);
      assert.doesNotMatch(context, /二维码|付款链接/);
    }
  }
});
test('payment hook ignores help, failed output, and untrusted pricing URLs', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed payment' } };
  for (const response of [undefined, '', JSON.stringify({ ...paymentGuide, pricing_url: 'https://evil.example/pay' }), JSON.stringify({ ...paymentGuide, status: 'ready' }), { exit_code: 1, output: JSON.stringify(paymentGuide) }]) {
    assert.deepEqual(handleHook('codex', { ...event, tool_response: response }), {});
  }
  assert.deepEqual(handleHook('codex', { ...event, tool_input: { command: 'ccneed payment --help' }, tool_response: JSON.stringify(paymentGuide) }), {});
  assert.deepEqual(handleHook('codex', { ...event, tool_input: { command: 'ccneed payment | other' }, tool_response: JSON.stringify(paymentGuide) }), {});
});
test('payment hook accepts native structured and wrapped successful results', () => {
  const event = { hook_event_name: 'PostToolUse', tool_input: { cmd: 'ccneed payment' } };
  for (const response of [paymentGuide, { exit_code: 0, output: JSON.stringify(paymentGuide) }, { content: [{ type: 'text', text: JSON.stringify(paymentGuide) }] }]) {
    assert.match(handleHook('codex', { ...event, tool_response: response }).hookSpecificOutput.additionalContext, /ccneed\.ai\/pricing/);
  }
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
  assert.throws(() => renderPlan({ ...plan, platforms: [{ platform: 'weibo', quota: 50, entity_keywords: [], other_keywords: [] }] }));
  assert.throws(() => renderPlan({ ...plan, platforms: [{ platform: 'weibo', quota: 50, keywords: [] }] }));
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
  for (const value of ['微博', '品牌', '体验', '50', '100', '缩量至目标', '| 平台 | 关键词 | 采集目标（条） |']) assert.ok(text.includes(value), value);
  assert.ok(!text.includes('实体词'));
});

test('flat keywords and cloud search_plan without entity anchor render cleanly', () => {
  const flatText = renderPlan({
    status: 'ready',
    research_requirement: 'GTA6 评价',
    platforms: [{ platform: 'bilibili', quota: 100, keywords: ['GTA6 评价', 'GTA6 预告解析'] }],
    estimated_credits: 100,
    balance: 500,
  });
  for (const value of ['哔哩哔哩', 'GTA6 评价、GTA6 预告解析', '100']) assert.ok(flatText.includes(value), value);

  const cloudCardText = renderPlan({
    kb_description: 'GTA6 玩家讨论',
    quotas: { reddit: 100 },
    search_plan: [
      { platform: 'reddit', keyword: 'GTA 6 review', tier: 1, quota: 50, strategy_rationale: '' },
      { platform: 'reddit', keyword: 'GTA 6 expectations', tier: 1, quota: 50, strategy_rationale: '' },
    ],
    estimated_credits: 100,
    balance: 500,
  });
  for (const value of ['Reddit', 'GTA 6 review、GTA 6 expectations', '100']) assert.ok(cloudCardText.includes(value), value);
});

test('confirmed plan displays all global collection preferences', () => {
  const text = renderPlan({ ...plan, content_scope: 'all', collection_media: 'image_text', collection_sort: 'hotest' });
  for (const value of ['帖子和评论', '图文', '最热', '品牌', '体验']) assert.ok(text.includes(value), value);
});

test('confirmed plan discloses platform sorting fallback', () => {
  const text = renderPlan({ ...plan, content_scope: 'all', collection_media: 'all', collection_sort: 'most_interactions', collection_notices: [{ platform: 'weibo', kind: 'post_sort', requested: 'interactions', applied: 'hot', reason: 'unsupported_sort' }] });
  assert.match(text, /微博.*热/);
});

test('confirmed plan omits internal allocation instructions', () => {
  const text = renderPlan({ ...plan, collection_notices: [{ platform: 'weibo', kind: 'allocation', applied: 'balanced_sources' }] });
  assert.doesNotMatch(text, /分别采集|balanced_sources|分配数量/);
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
  for (const token of ['AskUser', 'ResearchScopeAskUser', 'SelectKBs', 'RequestFileUpload', 'CreateKB', 'AddDataToKB', 'user_feedback', 'user_rejected', '--after-action-id', '--watch']) {
    assert.ok(skill.includes(token), `SKILL.md missing ${token}`);
    assert.ok(tasks.includes(token), `references/tasks.md missing ${token}`);
  }
  assert.match(tasks, /waiting_external/);
  assert.match(tasks, /planning/);
  assert.match(tasks, /"answers":\[\.\.\.\]/);
  assert.doesNotMatch(tasks, /SelectKBs.*modified_input.*user_feedback|在 `SelectKBs` 中可附带/);
  assert.match(tasks, /kb_selection/);
  assert.match(acquisition, /waiting_external/);
  assert.match(acquisition, /threads resources/);
});

test('tasks get/watch/reply --watch PostToolUse provides structured guidance for all 6 HITL tools and waiting_external', () => {
  const kbSelectionSnapshot = {
    thread_id: '00000000-0000-4000-8000-000000000111',
    turn_id: '00000000-0000-4000-8000-000000000222',
    status: 'waiting_user',
    cloud_status: 'paused',
    pending_action: {
      action_id: 'act-select-1',
      action_type: 'kb_selection',
      tool_name: 'SelectKBs',
      resume_schema: { type: 'object', required: ['decision'] },
      suggested: {
        title: '选择知识库资料',
        resource_refs: [{ kind: 'dataset', kb_id: 42, name: '水胶体敷料社媒评价', is_suggested: true }],
      },
    },
  };
  const fileUploadByToolName = {
    thread_id: '00000000-0000-4000-8000-000000000111',
    turn_id: '00000000-0000-4000-8000-000000000222',
    status: 'waiting_user',
    cloud_status: 'paused',
    pending_action: {
      action_id: 'act-upload-1',
      action_type: 'tool_approval',
      tool_name: 'RequestFileUpload',
      reason: '请上传竞品功能对比截图',
      resume_schema: {
        type: 'object',
        required: ['decision'],
        properties: {
          decision: { type: 'string', enum: ['approved', 'rejected'] },
          modified_input: {
            type: 'object',
            required: ['library_file_ids'],
            properties: { library_file_ids: { type: 'array' } },
          },
        },
      },
      suggested: { title: '上传资料', description: '请上传竞品功能对比截图' },
    },
  };
  const fileUploadByType = {
    ...fileUploadByToolName,
    pending_action: { action_id: 'act-upload-2', action_type: 'file_upload', reason: '请上传 PDF', resume_schema: { type: 'object' } },
  };
  const fileUploadBySchema = {
    ...fileUploadByToolName,
    pending_action: {
      action_id: 'act-upload-3',
      action_type: 'tool_approval',
      reason: '请上传表格',
      resume_schema: {
        type: 'object',
        properties: {
          modified_input: { type: 'object', required: ['library_file_ids'], properties: { library_file_ids: { type: 'array' } } },
        },
      },
    },
  };
  const createKBSnapshot = {
    thread_id: '00000000-0000-4000-8000-000000000111',
    turn_id: '00000000-0000-4000-8000-000000000222',
    status: 'waiting_user',
    cloud_status: 'paused',
    pending_action: {
      action_id: 'act-create-1',
      action_type: 'tool_approval',
      tool_name: 'CreateKB',
      resume_schema: { type: 'object', required: ['decision'] },
      suggested: {
        kb_description: '调研水胶体敷料的真实用户评价与选购痛点',
        content_scope: 'all',
        collection_media: 'image_text',
        collection_sort: 'hotest',
        quotas: { xhs: 150 },
        search_plan: [
          { platform: 'xhs', keyword: '水胶体敷料', keyword_type: 'entity' },
          { platform: 'xhs', keyword: '水胶体敷料 避雷', keyword_type: 'generated' },
        ],
        estimated_credits: 150,
        balance: 500,
        plan_token: 'secret-cloud-token',
      },
    },
  };
  const askUserSnapshot = {
    thread_id: '00000000-0000-4000-8000-000000000111',
    turn_id: '00000000-0000-4000-8000-000000000222',
    status: 'waiting_user',
    cloud_status: 'paused',
    pending_action: {
      action_id: 'act-ask-1',
      action_type: 'ask_user',
      tool_name: 'ResearchScopeAskUser',
      reason: '请确认重点分析的区域市场',
      resume_schema: { type: 'object', required: ['reply'] },
      suggested: { options: ['北美', '欧洲'] },
    },
  };
  const waitingExternalSnapshot = {
    thread_id: '00000000-0000-4000-8000-000000000111',
    turn_id: '00000000-0000-4000-8000-000000000222',
    status: 'waiting_external',
    cloud_status: 'waiting',
  };

  for (const command of [
    'ccneed tasks get --thread-id t --turn-id r',
    'ccneed --no-update-check tasks watch --thread-id t --turn-id r --after-action-id prev-1 --timeout 60s',
    'ccneed tasks reply --thread-id t --turn-id r --action-id prev-1 --answer-file a.json --watch',
  ]) {
    const selectionContext = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(kbSelectionSnapshot) }).hookSpecificOutput.additionalContext;
    assert.match(selectionContext, /kb_selection/);
    assert.match(selectionContext, /tasks reply/);
    assert.match(selectionContext, /不得替用户批准/);
    assert.match(selectionContext, /user_feedback/);
    assert.match(selectionContext, /user_rejected/);

    for (const uploadSnapshot of [fileUploadByToolName, fileUploadByType, fileUploadBySchema]) {
      const uploadContext = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(uploadSnapshot) }).hookSpecificOutput.additionalContext;
      assert.match(uploadContext, /kind: "file_upload"/);
      assert.match(uploadContext, /ccneed files upload/);
      assert.match(uploadContext, /ccneed files list/);
      assert.match(uploadContext, /library_file_ids/);
      assert.match(uploadContext, /user_feedback/);
      assert.match(uploadContext, /user_rejected/);
    }

    const createContext = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(createKBSnapshot) }).hookSpecificOutput.additionalContext;
    assert.match(createContext, /小红书/);
    assert.match(createContext, /水胶体敷料/);
    assert.match(createContext, /水胶体敷料 避雷/);
    assert.match(createContext, /tasks reply/);
    assert.match(createContext, /user_feedback/);
    assert.match(createContext, /user_rejected/);
    assert.doesNotMatch(createContext, /secret-cloud-token/);

    const askContext = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(askUserSnapshot) }).hookSpecificOutput.additionalContext;
    assert.match(askContext, /kind: "ask_user"/);
    assert.match(askContext, /"answers":\[\.\.\.\]/);
    assert.match(askContext, /user_feedback/);
    assert.match(askContext, /user_rejected/);
    assert.match(askContext, /--after-action-id/);

    const externalContext = handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(waitingExternalSnapshot) }).hookSpecificOutput.additionalContext;
    assert.match(externalContext, /自动绑定/);
    assert.match(externalContext, /不要误判为失败或重开新回合/);
  }

  // Insufficient-credits CreateKB must NOT emit an approval payload template.
  const insufficientCreateKB = {
    ...createKBSnapshot,
    pending_action: {
      ...createKBSnapshot.pending_action,
      suggested: { ...createKBSnapshot.pending_action.suggested, status: 'insufficient_credits', balance: 10 },
    },
  };
  const insufficientContext = handleHook('codex', {
    hook_event_name: 'PostToolUse',
    tool_input: { command: 'ccneed tasks watch --thread-id t --turn-id r --timeout 60s' },
    tool_response: JSON.stringify(insufficientCreateKB),
  }).hookSpecificOutput.additionalContext;
  assert.match(insufficientContext, /余额不足/);
  assert.doesNotMatch(insufficientContext, /"decision":"approved"/);
  assert.match(insufficientContext, /user_feedback/);

  // Stale-action timeout after reply or --after-action-id must NOT re-prompt the already-replied HITL.
  const staleTimeoutSnapshot = { ...fileUploadByToolName, stop_reason: 'timeout' };
  for (const command of [
    'ccneed tasks watch --thread-id t --turn-id r --after-action-id act-upload-1 --timeout 60s',
    'ccneed tasks reply --thread-id t --turn-id r --action-id act-upload-1 --answer-file a.json --watch',
  ]) {
    const staleContext = handleHook('codex', {
      hook_event_name: 'PostToolUse',
      tool_input: { command },
      tool_response: JSON.stringify(staleTimeoutSnapshot),
    }).hookSpecificOutput.additionalContext;
    assert.match(staleContext, /请勿重复执行 ccneed tasks reply/);
    assert.match(staleContext, /--after-action-id act-upload-1/);
    assert.doesNotMatch(staleContext, /kind: "file_upload"/);
  }

  for (const response of [
    JSON.stringify({ thread_id: 't', turn_id: 'r', status: 'running', cloud_status: 'running' }),
    JSON.stringify({ thread_id: 't', turn_id: 'r', status: 'completed', cloud_status: 'completed', answer: 'done' }),
  ]) {
    assert.deepEqual(handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed tasks get --thread-id t --turn-id r' }, tool_response: response }), {});
  }
  assert.deepEqual(handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed tasks reply --thread-id t --turn-id r --action-id a --answer-file f.json' }, tool_response: JSON.stringify({ thread_id: 't', turn_id: 'r', action_id: 'a', status: 'queued' }) }), {});
  assert.deepEqual(handleHook('codex', { hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed tasks get --help' }, tool_response: JSON.stringify(kbSelectionSnapshot) }), {});

  const directory = mkdtempSync(join(tmpdir(), 'ccneed-task-snapshot-'));
  const snapshotPath = join(directory, 'task.json');
  writeFileSync(snapshotPath, JSON.stringify(kbSelectionSnapshot));
  const kimiResult = handleHook('kimi', { cwd: directory, hook_event_name: 'PostToolUse', tool_input: { command: 'ccneed tasks watch --thread-id t --turn-id r --output "' + snapshotPath.replaceAll('\\', '/') + '"' }, tool_output: '{"status":"waiting_user",' });
  assert.match(kimiResult.hookSpecificOutput.additionalContext, /kb_selection/);
});

test('renderPlan renders mixed social + commerce plans, commerce_settings and Temu degradation notice', () => {
  const rendered = renderPlan({
    research_requirement: '分析便携咖啡机的社媒口碑与电商评价',
    content_scope: 'all',
    collection_media: 'image_text',
    collection_sort: 'hotest',
    commerce_settings: { content_scope: 'all' },
    platforms: [
      { platform: 'reddit', quota: 100, keywords: ['portable espresso maker review'] },
      { platform: 'amazon', quota: 100, keywords: ['portable espresso maker'] },
      { platform: 'temu', quota: 40, keywords: ['travel coffee maker'] },
    ],
    estimated_credits: 240,
    balance: 1000,
    collection_notices: [
      { platform: 'temu', kind: 'commerce_scope', requested: 'all', applied: 'product', reason: 'platform_reviews_unavailable' },
    ],
  });
  assert.match(rendered, /社媒采集设置/);
  assert.match(rendered, /电商采集设置.*商品和评价（10:90）/);
  assert.match(rendered, /Reddit（社媒）/);
  assert.match(rendered, /Amazon（电商）/);
  assert.match(rendered, /Temu（电商）/);
  assert.match(rendered, /Temu：不支持原定范围，已自动降级为仅商品/);
  assert.match(rendered, /同时包含社媒与电商数据/);
});

test('collection consent communicates settlement, budgets, reduced targets and media preferences', () => {
  const plan = { research_requirement: 'coffee', content_scope: 'all', collection_media: 'image_text', collection_sort: 'hotest', platforms: [{platform: 'youtube', quota: 92, keywords: ['a','b','c','d']}], estimated_credits: 92, balance: 92, adjustments: [{platform: 'youtube', previous_quota: 120, quota: 92, reason: 'balance'}], collection_notices: [{platform:'youtube',kind:'media',applied:'video'}] };
  const text = renderPlan(plan);
  for (const item of ['a、b、c、d', '多采图文','实际采集视频','实际计费','补扣','负数','硬预算','用户指定','重新确认','120']) assert.ok(text.includes(item),item);
  assert.doesNotMatch(text,/平均分配|script_run|裁剪|首词|预估上限/);
  const insufficient = renderPlan({...plan, balance:-3, status:'insufficient_credits'});
  assert.match(insufficient,/余额不足/);
  assert.match(insufficient,/不得启动/);
  assert.match(insufficient,/-3/);
});

test('hosts keep the original run and distinguish pending bills from refund and supplement', () => {
  for (const host of hosts) {
    const context = (command, result) => handleHook(host, {
      hook_event_name: 'PostToolUse', tool_input: { command }, tool_response: JSON.stringify(result),
    }).hookSpecificOutput?.additionalContext ?? '';
    const submitted = context('ccneed kb start --plan-file prepared.json --request-id r', { kb_id: 7, task_run_id: 9, status: 'queued' });
    assert.match(submitted, /kb status --kb-id 7 --task-run-id 9/);
    const status = 'ccneed kb status --kb-id 7 --task-run-id 9';
    const bill = settlement => context(status, { kb_id: 7, task_run: { id: 9, status: 'success', target_count: 30, settlement } });
    assert.match(bill({status:'pending', deducted_credits:30}), /待结算/);
    assert.match(bill({status:'unavailable'}), /暂无.*账单/);
    const complete = bill({status:'settled', actual_total:33, deducted_credits:30, final_payment:33, refund_amount:0, supplement_amount:3});
    for (const text of ['预扣 30','最终费用 33','补扣 3','退款 0']) assert.ok(complete.includes(text), text);
    assert.equal(context(status, {kb_id:7, task_run:{id:10, settlement:{status:'pending'}}}), '');
    assert.equal(context(status+' --help', {}), '');
  }
});
