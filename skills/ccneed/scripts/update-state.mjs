import { lstatSync, mkdirSync, readFileSync, renameSync, unlinkSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { dirname, isAbsolute, join, resolve } from 'node:path';
import { randomUUID } from 'node:crypto';

const stablePattern = /^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$/;
const refreshTTLMs = 4 * 60 * 60 * 1000;
const failureBackoffMs = 15 * 60 * 1000;
const clubReleaseURL = 'https://ccneed.ai/api/v1/client/cli-release';
const npmReleaseURL = 'https://registry.npmjs.org/@validflow/ccneed-cli/latest';
const maxResponseBytes = 64 * 1024;
const maxStateBytes = 8 * 1024;
const autoSyncHosts = new Set(['claude', 'codex']);

/** isStable 校验纯稳定 SemVer 版本号，排除开发版与预发布版。
 * Args:
 *   value: 候选版本字符串。
 * Returns:
 *   合法稳定版本时返回 true。
 */
export function isStable(value) {
  return typeof value === 'string' && stablePattern.test(value.trim());
}

/** normalizeStable 归一化稳定版本号，去除前导 v 与首尾空白。
 * Args:
 *   value: 候选版本字符串。
 * Returns:
 *   规范化的 x.y.z 版本号，非法时返回空字符串。
 */
export function normalizeStable(value) {
  if (typeof value !== 'string') return '';
  const match = stablePattern.exec(value.trim());
  return match ? `${match[1]}.${match[2]}.${match[3]}` : '';
}

/** compareStable 按主次修订号比较两个稳定版本。
 * Args:
 *   left: 左侧稳定版本。
 *   right: 右侧稳定版本。
 * Returns:
 *   left 更新返回 1，相等返回 0，更旧返回 -1，任一非法返回 0。
 */
export function compareStable(left, right) {
  const a = stablePattern.exec(typeof left === 'string' ? left.trim() : '');
  const b = stablePattern.exec(typeof right === 'string' ? right.trim() : '');
  if (!a || !b) return 0;
  for (let i = 1; i <= 3; i++) {
    const diff = BigInt(a[i]) - BigInt(b[i]);
    if (diff !== 0n) return diff > 0n ? 1 : -1;
  }
  return 0;
}

/** newerStable 判断候选版本是否严格高于当前版本。
 * Args:
 *   candidate: 候选版本。
 *   current: 当前版本。
 * Returns:
 *   两者皆合法稳定且 candidate 更新时返回 true。
 */
export function newerStable(candidate, current) {
  return isStable(candidate) && isStable(current) && compareStable(candidate, current) > 0;
}

/** defaultUpdateStatePath 与 Go os.UserCacheDir 对齐，返回共享更新状态文件路径。
 * Args:
 *   options: 可注入平台、环境变量与用户目录。
 * Returns:
 *   共享 update-state.json 绝对路径。
 */
export function defaultUpdateStatePath({ platform = process.platform, env = process.env, home = homedir() } = {}) {
  if (typeof env?.CCNEED_UPDATE_STATE_PATH === 'string' && isAbsolute(env.CCNEED_UPDATE_STATE_PATH)) {
    return resolve(env.CCNEED_UPDATE_STATE_PATH);
  }
  if (platform === 'darwin') return join(home, 'Library', 'Caches', 'ccneed', 'update-state.json');
  if (platform === 'win32') return join(env?.LOCALAPPDATA || join(home, 'AppData', 'Local'), 'ccneed', 'update-state.json');
  return join(env?.XDG_CACHE_HOME || join(home, '.cache'), 'ccneed', 'update-state.json');
}

/** readUpdateState 读取有界普通更新缓存，损坏或缺失返回空对象。
 * Args:
 *   path: update-state.json 绝对路径。
 * Returns:
 *   已校验的非敏感状态对象。
 */
export function readUpdateState(path = defaultUpdateStatePath()) {
  try {
    const stat = lstatSync(path);
    if (!stat.isFile() || stat.isSymbolicLink() || stat.size > maxStateBytes) return {};
    const raw = JSON.parse(readFileSync(path, 'utf8'));
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {};
    return {
      checked_at: typeof raw.checked_at === 'string' ? raw.checked_at : '',
      failed_at: typeof raw.failed_at === 'string' ? raw.failed_at : '',
      latest_version: normalizeStable(raw.latest_version),
      min_version: normalizeStable(raw.min_version),
      skipped_version: normalizeStable(raw.skipped_version),
      auto_update: raw.auto_update === true,
      cli_version: normalizeStable(raw.cli_version),
    };
  } catch {
    return {};
  }
}

/** writeUpdateState 原子替换更新缓存文件，仅保存非敏感版本与偏好字段。
 * Args:
 *   path: update-state.json 绝对路径。
 *   state: 待保存的更新状态。
 */
export function writeUpdateState(path, state) {
  const clean = {
    ...(state.checked_at ? { checked_at: state.checked_at } : {}),
    ...(state.failed_at ? { failed_at: state.failed_at } : {}),
    ...(normalizeStable(state.latest_version) ? { latest_version: normalizeStable(state.latest_version) } : {}),
    ...(normalizeStable(state.min_version) ? { min_version: normalizeStable(state.min_version) } : {}),
    ...(normalizeStable(state.skipped_version) ? { skipped_version: normalizeStable(state.skipped_version) } : {}),
    ...(state.auto_update === true ? { auto_update: true } : {}),
    ...(normalizeStable(state.cli_version) ? { cli_version: normalizeStable(state.cli_version) } : {}),
  };
  const directory = dirname(path);
  mkdirSync(directory, { recursive: true, mode: 0o700 });
  const temp = join(directory, `.update-state-${randomUUID()}.tmp`);
  try {
    writeFileSync(temp, JSON.stringify(clean), { flag: 'wx', mode: 0o600 });
    renameSync(temp, path);
  } finally {
    try { unlinkSync(temp); } catch (error) { if (error.code !== 'ENOENT') throw error; }
  }
}

/** fetchBoundedJSON 请求不带凭证的公开版本源，拒绝重定向和超大响应。
 * Args:
 *   address: 固定官方版本端点 URL。
 *   fetchImpl: 可注入的 fetch 实现。
 *   timeoutMs: 单次请求超时毫秒数。
 * Returns:
 *   解析后的 JSON 对象，失败时返回 null。
 */
async function fetchBoundedJSON(address, fetchImpl, timeoutMs) {
  try {
    const response = await fetchImpl(address, {
      method: 'GET',
      headers: { Accept: 'application/json' },
      redirect: 'manual',
      signal: AbortSignal.timeout(timeoutMs),
    });
    if (!response?.ok) return null;
    const text = await response.text();
    if (text.length > maxResponseBytes) return null;
    return JSON.parse(text);
  } catch {
    return null;
  }
}

/** fetchLatestRelease 优先查正式服公开版本清单，失败时回退官方 npm latest。
 * Args:
 *   options: 可注入 fetch 实现与超时毫秒数。
 * Returns:
 *   公开稳定版本号与可选最低兼容版本，全部失败返回 null。
 */
export async function fetchLatestRelease({ fetchImpl = fetch, timeoutMs = 2000 } = {}) {
  const club = await fetchBoundedJSON(clubReleaseURL, fetchImpl, timeoutMs);
  if (club && typeof club === 'object') {
    const latest = normalizeStable(club.latest_version);
    const min = normalizeStable(club.min_version);
    if (latest) return { latest_version: latest, min_version: min };
  }
  const npm = await fetchBoundedJSON(npmReleaseURL, fetchImpl, timeoutMs);
  if (npm && typeof npm === 'object' && npm.name === '@validflow/ccneed-cli') {
    const latest = normalizeStable(npm.version);
    if (latest) return { latest_version: latest, min_version: '' };
  }
  return null;
}

/** needsRefresh 判断缓存是否超过 4 小时且已脱离 15 分钟失败退避期。
 * Args:
 *   state: 当前本地更新状态。
 *   nowMs: 当前 UTC 毫秒时间戳。
 * Returns:
 *   需要刷新网络检查时返回 true。
 */
export function needsRefresh(state, nowMs = Date.now()) {
  if (state.failed_at) {
    const sinceFail = nowMs - Date.parse(state.failed_at);
    if (Number.isFinite(sinceFail) && sinceFail >= 0 && sinceFail < failureBackoffMs) return false;
  }
  if (!state.checked_at) return true;
  const age = nowMs - Date.parse(state.checked_at);
  return !Number.isFinite(age) || age < 0 || age >= refreshTTLMs;
}

/** refreshUpdateState 按需刷新本地共享缓存；失败时保留旧版本并记录短退避。
 * Args:
 *   options: 状态文件路径、强制刷新开关、时钟、fetch 与超时。
 * Returns:
 *   刷新或读取后的非敏感状态对象。
 */
export async function refreshUpdateState({ statePath = defaultUpdateStatePath(), force = false, now = () => Date.now(), fetchImpl = fetch, timeoutMs = 800 } = {}) {
  const current = readUpdateState(statePath);
  const nowMs = now();
  if (!force && !needsRefresh(current, nowMs)) return current;
  const release = await fetchLatestRelease({ fetchImpl, timeoutMs });
  if (!release) {
    const next = { ...current, failed_at: new Date(nowMs).toISOString() };
    try { writeUpdateState(statePath, next); } catch { /* ignore */ }
    return next;
  }
  const next = {
    ...current,
    checked_at: new Date(nowMs).toISOString(),
    failed_at: '',
    latest_version: release.latest_version,
    min_version: release.min_version || current.min_version || '',
  };
  try { writeUpdateState(statePath, next); } catch { /* ignore */ }
  return next;
}

/** readPluginVersion 读取当前运行插件所在包的版本号，避免子进程开销。
 * Args:
 *   startDir: 当前脚本所在目录。
 * Returns:
 *   规范化稳定版本号，开发包或读取失败返回空字符串。
 */
export function readPluginVersion(startDir) {
  const manifestPaths = [
    'package.json',
    '.claude-plugin/plugin.json',
    '.codex-plugin/plugin.json',
    '.codebuddy-plugin/plugin.json',
    '.kimi-plugin/plugin.json',
    '.zcode-plugin/plugin.json',
    '.qoder-plugin/plugin.json',
    'openclaw.plugin.json',
  ];
  for (const relative of ['../../..', '../../../..']) {
    for (const file of manifestPaths) {
      try {
        const manifest = JSON.parse(readFileSync(join(startDir, relative, file), 'utf8'));
        if (manifest.name === '@validflow/ccneed-cli' || manifest.name === 'ccneed' || manifest.id === 'ccneed') {
          const parsed = normalizeStable(manifest.version);
          if (parsed) return parsed;
        }
      } catch { /* try next candidate */ }
    }
  }
  return '';
}

/** buildUpdateGuidance 生成供宿主 Agent 消费的克制更新或漂移提示。
 * Args:
 *   options: 宿主名称、当前插件版本与本地共享状态。
 * Returns:
 *   需要提醒时的引导文本，否则返回空字符串。
 */
export function buildUpdateGuidance({ host, pluginVersion, state }) {
  const current = normalizeStable(pluginVersion);
  if (!current || !state || typeof state !== 'object') return '';
  const latest = normalizeStable(state.latest_version);
  const min = normalizeStable(state.min_version);
  const cli = normalizeStable(state.cli_version);
  const skipped = normalizeStable(state.skipped_version);
  const hasNewerRelease = newerStable(latest, current);
  const hasPluginDrift = newerStable(cli, current);
  if (!hasNewerRelease && !hasPluginDrift) return '';
  const target = newerStable(latest, cli) ? latest : (cli || latest);
  const required = newerStable(min, current);
  if (!required && !hasPluginDrift && skipped && compareStable(target, skipped) === 0) return '';
  if (required) {
    return `[CCNeed 更新] 当前版本 ${current} 低于服务端最低兼容版本 ${min}（最新 ${target}）。发起 CCNeed 任务前必须先向用户确认并执行 ccneed update --agent ${host} 升级；若返回 restart_required 为 false，直接读取返回的 skill_path 继续任务。`;
  }
  if (hasPluginDrift && !hasNewerRelease) {
    return `[CCNeed 插件同步] 检测到全局 CLI 已更新至 ${cli}，但当前 ${host} 插件仍为 ${current}。仅当用户发起新的 CCNeed 任务前，提醒或经确认后执行 ccneed update --agent ${host} 同步插件；无关代码对话与任务中途不打扰。`;
  }
  if (state.auto_update === true && autoSyncHosts.has(host)) {
    return `[CCNeed 更新] 检测到新版本 ${target}（当前 ${current}），用户已开启自动更新。仅当用户发起新的 CCNeed 任务前，先执行 ccneed update --agent ${host} 完成升级，若 restart_required 为 false 则读取 skill_path 原地继续，并在回复开头一句话报备已自动升级；无关对话与任务中途不打扰，升级失败时降级继续当前任务并轻提示。`;
  }
  return `[CCNeed 更新] 检测到新版本 ${target}（当前 ${current}）。仅当用户发起新的 CCNeed 任务前，先简短询问三选一：(1) 立即由我执行 ccneed update --agent ${host} 升级并继续 (2) 开启以后自动更新（先执行 ccneed update --auto-update on 再升级）(3) 跳过 ${target}（执行 ccneed update --skip ${target} 后继续）；无关代码对话与进行中的任务中途绝不打扰。`;
}
