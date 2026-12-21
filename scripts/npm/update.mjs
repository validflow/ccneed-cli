import { existsSync, lstatSync, readFileSync } from 'node:fs';
import { dirname, isAbsolute, join, parse } from 'node:path';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { packageRoot } from './install.mjs';
import { runNpm } from './setup.mjs';
import { parseAgents, supportedAgents } from './skills.mjs';
import { installationError } from './install-errors.mjs';
import {
  compareStable,
  defaultUpdateStatePath,
  isStable,
  newerStable,
  normalizeStable,
  readUpdateState,
  refreshUpdateState,
  writeUpdateState,
} from '../../skills/ccneed/scripts/update-state.mjs';

const exec = promisify(execFile);
const officialPackage = '@validflow/ccneed-cli';
const hookFilesByHost = {
  claude: ['hooks/claude.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  codex: ['hooks/codex.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  workbuddy: ['hooks/workbuddy.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  kimi: ['.kimi-plugin/plugin.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  zcode: ['hooks/zcode.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  qoder: ['hooks/qoder.json', 'hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  trae: ['plugins/trae/hooks/trae.json', 'plugins/trae/hooks/acquisition.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  openclaw: ['plugins/openclaw.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  pi: ['plugins/pi.mjs', 'skills/ccneed/scripts/acquisition.mjs'],
  dsh: ['plugins/dsh/index.mjs', 'plugins/dsh/cordis.patch.yml', 'skills/ccneed/scripts/acquisition.mjs'],
};

/** readHookSnapshot 读取指定宿主相关 Hook 与扩展入口原文，用于精确判断是否需要重启。
 * Args:
 *   root: 全局 npm 包根目录。
 *   agents: 已选宿主列表。
 * Returns:
 *   以相对路径为键的快照文本。
 */
export function readHookSnapshot(root, agents) {
  const snapshot = {};
  for (const host of agents) {
    for (const rel of hookFilesByHost[host] ?? []) {
      if (Object.hasOwn(snapshot, rel)) continue;
      try {
        const target = join(root, rel);
        const stat = lstatSync(target);
        snapshot[rel] = stat.isFile() && !stat.isSymbolicLink() && stat.size <= 1024 * 1024 ? readFileSync(target, 'utf8') : null;
      } catch {
        snapshot[rel] = null;
      }
    }
  }
  return JSON.stringify(snapshot);
}

/** runNpxInstall 拉起最新官方安装器完成全局 CLI 与同版本原生插件同步，不经过 shell。
 * Args:
 *   agents: 逗号分隔的已校验宿主标识。
 * Returns:
 *   最新安装器输出的 JSON 字符串。
 * Errors:
 *   npx 不可用、超时或安装失败返回脱敏异常。
 */
export async function runNpxInstall(agents) {
  let command = 'npx';
  let parameters = ['--yes', `${officialPackage}@latest`, 'install', '--agent', agents];
  try {
    if (process.platform === 'win32') {
      const candidates = [
        process.env.npm_execpath ? join(dirname(process.env.npm_execpath), 'npx-cli.js') : '',
        join(dirname(process.execPath), 'node_modules', 'npm', 'bin', 'npx-cli.js'),
      ];
      const script = candidates.find(candidate => candidate && isAbsolute(candidate) && candidate.endsWith('npx-cli.js') && existsSync(candidate));
      if (!script) throw Object.assign(new Error('npx launcher unavailable'), { code: 'ENOENT' });
      command = process.execPath;
      parameters = [script, ...parameters];
    }
    const result = await exec(command, parameters, { timeout: 240_000, maxBuffer: 2 * 1024 * 1024, windowsHide: true, shell: false });
    return result.stdout;
  } catch (error) {
    throw installationError(error, 'npx official installer');
  }
}

/** readInstalledVersion 读取当前全局包或当前运行包的版本号。
 * Args:
 *   root: 包根目录。
 * Returns:
 *   规范化稳定版本号，或原始 manifest 版本。
 */
function readInstalledVersion(root) {
  try {
    const manifest = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
    return normalizeStable(manifest.version) || String(manifest.version ?? '');
  } catch {
    return '';
  }
}

/** checkUpdateStatus 执行一次最新检查并返回结构化更新状态。
 * Args:
 *   options: 包根目录、状态路径及可注入的 fetch/时钟。
 * Returns:
 *   面向 Agent 和脚本的结构化检查结果。
 */
export async function checkUpdateStatus({ root = packageRoot, statePath = defaultUpdateStatePath(), now = () => Date.now(), fetchImpl = fetch } = {}) {
  const current = readInstalledVersion(root);
  const state = await refreshUpdateState({ statePath, force: true, now, fetchImpl, timeoutMs: 2000 });
  const latest = state.latest_version || current;
  const min = state.min_version || '';
  const available = newerStable(latest, current);
  const required = newerStable(min, current);
  const skipped = !required && available && Boolean(state.skipped_version) && compareStable(latest, state.skipped_version) === 0;
  return {
    status: available ? 'update_available' : 'up_to_date',
    current_version: current,
    latest_version: latest,
    min_version: min,
    upgrade_required: required,
    skipped,
    auto_update: state.auto_update === true,
  };
}

/** applyUpdate 委托最新官方包同步全局 CLI 与所选宿主插件，并精确判断是否需要重启。
 * Args:
 *   options: 宿主参数、包路径、状态路径及可替换的 npm/npx 边界。
 * Returns:
 *   升级结果、逐宿主状态、hooks_changed、restart_required 与 skill_path。
 * Errors:
 *   非法宿主、无效全局目录或最新安装器失败返回异常。
 */
export async function applyUpdate({
  agents,
  root = packageRoot,
  statePath = defaultUpdateStatePath(),
  npm = runNpm,
  runInstaller = runNpxInstall,
  now = () => Date.now(),
} = {}) {
  const selected = parseAgents(agents);
  const globalRoot = (await npm(['root', '--global'])).trim();
  if (!isAbsolute(globalRoot) || globalRoot === parse(globalRoot).root || /[\r\n]/.test(globalRoot)) {
    throw new Error('Invalid global npm directory');
  }
  const globalPackage = join(globalRoot, '@validflow', 'ccneed-cli');
  const previous = readInstalledVersion(globalPackage) || readInstalledVersion(root);
  const beforeHooks = readHookSnapshot(globalPackage, selected);
  const raw = await runInstaller(selected.join(','));
  const installed = JSON.parse(raw.replace(/^\uFEFF/, ''));
  const afterHooks = readHookSnapshot(globalPackage, selected);
  const hooksChanged = beforeHooks !== afterHooks;
  const plugins = Array.isArray(installed.plugins) ? installed.plugins : [];
  const allInstalled = plugins.length > 0 && plugins.every(plugin => plugin.status === 'installed');
  const targetVersion = normalizeStable(installed.version) || String(installed.version ?? '');
  const state = readUpdateState(statePath);
  try {
    writeUpdateState(statePath, {
      ...state,
      checked_at: new Date(now()).toISOString(),
      failed_at: '',
      cli_version: targetVersion,
      latest_version: newerStable(state.latest_version, targetVersion) ? state.latest_version : targetVersion,
      skipped_version: state.skipped_version && !newerStable(state.skipped_version, targetVersion) ? '' : state.skipped_version,
    });
  } catch { /* ignore cache write failures */ }
  const status = !allInstalled ? (installed.status || 'action_required') : (previous === targetVersion ? 'up_to_date' : 'updated');
  return {
    status,
    previous_version: previous,
    version: targetVersion,
    agents: selected,
    plugins,
    hooks_changed: hooksChanged,
    restart_required: hooksChanged || !allInstalled,
    skill_path: join(globalPackage, 'skills', 'ccneed', 'SKILL.md'),
  };
}

/** updaterMain 提供 ccneed update 统一子命令入口，输出结构化 JSON 或帮助文本。
 * Args:
 *   args: update 子命令后的参数数组。
 *   options: 测试可注入的状态路径、包路径与外部边界。
 * Returns:
 *   带换行符的 JSON 或离线帮助文本。
 * Errors:
 *   非法参数或非法版本号抛出异常。
 */
export async function updaterMain(args, options = {}) {
  const statePath = options.statePath ?? defaultUpdateStatePath();
  if (args.length === 0 || (args.length === 1 && ['--help', '-h'].includes(args[0]))) {
    return 'Check, skip, configure, or apply CCNeed CLI and native plugin updates.\n'
      + 'Usage:\n'
      + '  ccneed update --check\n'
      + '  ccneed update --agent <host>\n'
      + '  ccneed update --skip <version>\n'
      + '  ccneed update --auto-update on|off\n'
      + 'Hosts: ' + supportedAgents.join(', ') + '.\n';
  }
  if (args.length === 1 && args[0] === '--check') {
    return JSON.stringify(await checkUpdateStatus({ ...options, statePath })) + '\n';
  }
  if (args.length === 2 && args[0] === '--skip') {
    if (!isStable(args[1])) throw new Error('Specify a valid stable version for --skip, e.g. 0.1.25');
    const skipped = normalizeStable(args[1]);
    const state = readUpdateState(statePath);
    writeUpdateState(statePath, { ...state, skipped_version: skipped });
    return JSON.stringify({ status: 'skipped', skipped_version: skipped }) + '\n';
  }
  if (args.length === 2 && args[0] === '--auto-update' && ['on', 'off'].includes(args[1])) {
    const enabled = args[1] === 'on';
    const state = readUpdateState(statePath);
    writeUpdateState(statePath, { ...state, auto_update: enabled });
    return JSON.stringify({ status: 'updated_preference', auto_update: enabled }) + '\n';
  }
  if (args.length === 2 && args[0] === '--agent') {
    return JSON.stringify(await applyUpdate({ ...options, statePath, agents: args[1] })) + '\n';
  }
  throw new Error('Use update --check, --agent HOST, --skip VERSION, or --auto-update on|off; see update --help');
}
