import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { validateManifest } from './version.mjs';

export const versionedPluginManifests = [
  'openclaw.plugin.json',
  '.claude-plugin/plugin.json',
  '.codex-plugin/plugin.json',
  '.codebuddy-plugin/plugin.json',
  '.kimi-plugin/plugin.json',
  '.qoder-plugin/plugin.json',
  '.zcode-plugin/plugin.json',
  'plugins/trae/.codex-plugin/plugin.json',
];

export const versionedMarketplaceManifests = [
  'marketplace.json',
  '.claude-plugin/marketplace.json',
  '.codebuddy-plugin/marketplace.json',
];

export const changelogFiles = [
  'docs/en/CHANGELOG.md',
  'docs/zh/CHANGELOG.md',
];

/** escapeRegExp 转义正则表达式元字符，确保版本号按字面精确匹配。
 * Args:
 *   value: 原始版本号字符串。
 * Returns:
 *   转义后的正则片段。
 */
function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** extractChangelogSection 从变更日志中仅提取指定版本的二级章节。
 * Args:
 *   markdown: 完整的 CHANGELOG.md 文本。
 *   version: 经过校验的目标版本号，不含 v 前缀。
 * Returns:
 *   仅包含该版本标题与正文的 Markdown 文本。
 * Errors:
 *   缺少目标版本章节或章节正文为空时返回异常。
 */
export function extractChangelogSection(markdown, version) {
  const normalized = String(markdown ?? '').replace(/\r\n/g, '\n');
  const heading = new RegExp(`^## ${escapeRegExp(version)}[ \\t]*$`, 'm');
  const match = heading.exec(normalized);
  if (!match) throw new Error('Missing changelog section for ' + version);
  const start = match.index + match[0].length;
  const rest = normalized.slice(start);
  const nextHeading = /\n## [^\n]+/.exec(rest);
  const body = (nextHeading ? rest.slice(0, nextHeading.index) : rest).trim();
  if (!body) throw new Error('Empty changelog section for ' + version);
  return `## ${version}\n\n${body}\n`;
}

/** validateLock 校验锁文件与根包说明书版本和身份同步。
 * Args:
 *   manifest: 根 package.json。
 *   lock: 对应 package-lock.json。
 * Errors:
 *   缺失、身份或版本不一致返回异常。
 */
export function validateLock(manifest, lock) {
  const root = lock?.packages?.[''];
  if (lock?.name !== manifest.name || lock.version !== manifest.version || root?.name !== manifest.name || root.version !== manifest.version) throw new Error('npm lockfile identity/version mismatch');
}

/** validatePluginManifestVersions 校验全部宿主插件及市场清单版本与根包一致。
 * Args:
 *   root: 可信的仓库根目录。
 *   version: 期望同步的发行版本号。
 * Errors:
 *   任一清单缺失、JSON 非法或版本号不一致时返回异常。
 */
export function validatePluginManifestVersions(root, version) {
  for (const file of versionedPluginManifests) {
    const parsed = JSON.parse(readFileSync(join(root, file), 'utf8'));
    if (parsed?.version !== version) throw new Error('Manifest version mismatch: ' + file);
  }
  for (const file of versionedMarketplaceManifests) {
    const parsed = JSON.parse(readFileSync(join(root, file), 'utf8'));
    if (!Array.isArray(parsed?.plugins) || parsed.plugins.length === 0 || !parsed.plugins.every((plugin) => plugin?.version === version)) {
      throw new Error('Marketplace manifest version mismatch: ' + file);
    }
  }
}

/** validateChangelogs 校验中英文变更日志均包含非空的当前版本章节。
 * Args:
 *   root: 可信的仓库根目录。
 *   version: 期望包含的发行版本号。
 * Errors:
 *   任一语言变更日志缺失目标版本或内容为空时返回异常。
 */
export function validateChangelogs(root, version) {
  for (const file of changelogFiles) {
    const text = readFileSync(join(root, file), 'utf8');
    if (!text.trim()) throw new Error('Release material is empty: ' + file);
    try {
      extractChangelogSection(text, version);
    } catch (error) {
      throw new Error(`${file}: ${error.message}`);
    }
  }
}

/** assertPublicDistribution 阻止公开 npm 包引用私有仓库的不可下载二进制。
 * Args:
 *   repositoryPrivate: GitHub push 事件提供的仓库私有状态字符串。
 * Errors:
 *   仓库仍私有或事件状态缺失时返回异常，不进入 tag 创建与发布。
 */
export function assertPublicDistribution(repositoryPrivate) {
  if (repositoryPrivate !== 'false') throw new Error('npm publication requires a public GitHub repository');
}

/** preflight 在写 tag 前确认产品 Skill、许可、全部版本清单及中英文变更日志已准备好。
 * Args:
 *   root: 可信的仓库根目录。
 *   tag: 可选待发行 tag；省略时仅校验仓库内部一致性。
 * Errors:
 *   任何发行材料不完整或版本漂移时返回异常，禁止创建 tag。
 */
export function preflight(root, tag) {
  const manifest = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
  validateManifest(manifest, tag);
  validateLock(manifest, JSON.parse(readFileSync(join(root, 'package-lock.json'), 'utf8')));
  validatePluginManifestVersions(root, manifest.version);
  for (const file of ['LICENSE', 'skills/ccneed/SKILL.md']) {
    if (!readFileSync(join(root, file), 'utf8').trim()) throw new Error('Release material is empty: ' + file);
  }
  validateChangelogs(root, manifest.version);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const checkOnly = process.argv.includes('--check-only');
    if (!checkOnly) assertPublicDistribution(process.env.REPOSITORY_PRIVATE);
    preflight(process.cwd(), checkOnly ? undefined : process.env.RELEASE_TAG);
  } catch (error) { console.error(error.message); process.exitCode = 1; }
}
