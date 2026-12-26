import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import { setTimeout as sleep } from 'node:timers/promises';
import { compareVersions, validateManifest } from './version.mjs';
import { extractChangelogSection } from './preflight.mjs';
import { verifyArtifacts } from './artifacts.mjs';
import { githubAPI, ensureTag } from './tag.mjs';
import { assertAssetMatches, uploadReleaseAsset } from './release-assets.mjs';
import { git } from './git.mjs';

/** publicationDecision 判断首次发布或可安全复用的 npm 版本，不接受覆盖和通道回退。
 * Args:
 *   desired: 本地已验证的包名、版本和 SHA-512 integrity。
 *   published: registry 已发布的同版本元数据，或 null。
 *   channel: 目标通道现有元数据，或 null。
 * Returns:
 *   publish 或 reuse。
 * Errors:
 *   内容不一致或通道比待发布版本更新时返回异常。
 */
export function publicationDecision(desired, published, channel) {
  if (channel && compareVersions(channel.version, desired.version) > 0) throw new Error('Refusing npm channel rollback');
  if (!published) return 'publish';
  if (published.name !== desired.name || published.version !== desired.version || published.dist?.integrity !== desired.integrity) throw new Error('Published npm integrity differs; use original artifacts or a new version');
  return 'reuse';
}

/** registry 查询固定官方 registry，不携带产品或 GitHub 凭证。
 * Args:
 *   name: 已校验包名。
 *   selector: 发行版本或稳定/预发布通道。
 * Returns:
 *   公开元数据；明确 404 返回 null。
 * Errors:
 *   网络、重定向、超限或其他状态码失败时返回异常，不能当作不存在。
 */
async function registry(name, selector) {
  const response = await fetch('https://registry.npmjs.org/' + encodeURIComponent(name) + '/' + selector, { redirect: 'error', signal: AbortSignal.timeout(15_000) });
  if (response.status === 404) return null;
  if (!response.ok) throw new Error('npm registry check failed');
  const chunks = [];
  let size = 0;
  for await (const bytes of response.body) {
    size += bytes.length;
    if (size > 1024 * 1024) throw new Error('npm registry response too large');
    chunks.push(bytes);
  }
  const metadata = JSON.parse(Buffer.concat(chunks).toString('utf8'));
  if (metadata.name !== name) throw new Error('npm package identity mismatch');
  return metadata;
}

/** command 执行可信发行工具，使用参数数组而非 shell 拼接。
 * Args:
 *   binary: gh 或 npm。
 *   args: 固定命令与经过校验的发行标识、文件路径。
 * Returns:
 *   标准输出文本。
 * Errors:
 *   命令失败或超时时返回异常。
 */
function command(binary, args) { return execFileSync(binary, args, { encoding: 'utf8', timeout: 120_000, stdio: ['ignore', 'pipe', 'pipe'] }); }

/** npmPublishArgs 将已校验的发行通道传给 npm，避免预发布误入 latest。
 * Args:
 *   tarball: 已构建并校验的 npm 包路径。
 *   channel: 正式版 latest 或候选版 next。
 * Returns:
 *   受信任发布命令参数；公开仓库的 provenance 由 npm 自动生成。
 * Errors:
 *   未知通道返回异常，不执行发布。
 */
export function npmPublishArgs(tarball, channel) {
  if (!['latest', 'next'].includes(channel)) throw new Error('Invalid npm release channel');
  return ['publish', tarball, '--access', 'public', '--tag', channel, '--ignore-scripts'];
}

/** findRelease 查找已发布发行版，也能通过授权列表找到按 tag 查询不可见的草稿。
 * Args:
 *   api: 当前仓库的受限 GitHub API 调用函数。
 *   tag: 已验证的发行标签。
 * Returns:
 *   精确匹配的 Release，或不存在时返回 null。
 * Errors:
 *   列表异常或超出有界查询范围时返回异常，不冒险创建重复草稿。
 */
async function findRelease(api, tag) {
  const result = await api('GET', '/releases/tags/' + tag, null, [200, 404]);
  if (result.status === 200) return result.body;
  for (let page = 1; page <= 10; page++) {
    const listed = await api('GET', '/releases?per_page=100&page=' + page);
    if (!Array.isArray(listed.body)) throw new Error('Invalid GitHub release listing');
    const match = listed.body.find((release) => release.tag_name === tag);
    if (match) return match;
    if (listed.body.length < 100) return null;
  }
  throw new Error('GitHub release listing exceeded safe lookup limit');
}

/** assertReleaseIdentity 阻止复用与当前 tag、提交或通道不一致的草稿。
 * Args:
 *   release: GitHub 返回的 Release 对象。
 *   identity: 当前 manifest 的发行身份。
 *   sha: 本次 main 提交 SHA。
 * Errors:
 *   发行身份不一致或元数据不完整时返回异常。
 */
function assertReleaseIdentity(release, identity, sha) {
  if (!Number.isSafeInteger(release?.id) || release.id <= 0 || release.tag_name !== identity.tag || release.target_commitish !== sha || release.prerelease !== (identity.channel !== 'latest') || !Array.isArray(release.assets)) {
    throw new Error('Existing GitHub release identity mismatch');
  }
}

/** publishGitHub 补齐草稿中缺失的同版本产物，校验现有字节后才公开 Release。
 * Args:
 *   identity: manifest 校验后的发行身份。
 *   sha: 已审查 main 提交。
 *   out: 已完成的产物目录。
 *   names: 必须齐全且不可覆盖的文件名。
 *   dependencies: 可注入的远程 API 和资产上传边界。
 * Errors:
 *   已有文件不一致、公开 Release 缺文件或 GH 请求失败时返回异常。
 */
export async function publishGitHub(identity, sha, out, names, { api = githubAPI(process.env.GH_TOKEN), upload = (id, name, file) => uploadReleaseAsset(process.env.GH_TOKEN, id, name, file), changelogPath = 'docs/en/CHANGELOG.md' } = {}) {
  let release = await findRelease(api, identity.tag);
  if (release) assertReleaseIdentity(release, identity, sha);
  await ensureTag(api, identity.tag, sha);
  if (!release) {
    const created = await api('POST', '/releases', {
      tag_name: identity.tag,
      target_commitish: sha,
      name: identity.tag,
      body: extractChangelogSection(readFileSync(changelogPath, 'utf8'), identity.version),
      draft: true,
      prerelease: identity.channel !== 'latest',
    }, [201, 422]);
    release = created.status === 201 ? created.body : await findRelease(api, identity.tag);
    if (!release) throw new Error('Existing GitHub release is not visible; retry without creating another draft');
  }
  assertReleaseIdentity(release, identity, sha);
  for (const name of names) {
    const existing = release.assets.find((asset) => asset.name === name);
    if (existing?.state === 'starter') {
      if (!release.draft || existing.size !== 0 || !Number.isSafeInteger(existing.id) || existing.id <= 0) throw new Error('Incomplete release reservation cannot be safely reconciled');
      await api('DELETE', '/releases/assets/' + existing.id, null, [204]);
      assertAssetMatches(await upload(release.id, name, join(out, name)), name, join(out, name));
    } else if (existing) {
      assertAssetMatches(existing, name, join(out, name));
    } else {
      if (!release.draft) throw new Error('Published GitHub release is missing required assets');
      assertAssetMatches(await upload(release.id, name, join(out, name)), name, join(out, name));
    }
  }
  if (release.draft) {
    const published = await api('PATCH', '/releases/' + release.id, { draft: false });
    if (published.body?.id !== release.id || published.body.draft !== false) throw new Error('GitHub release publication was not confirmed');
  }
}

/** waitForPublication 等待 npm 已接受的发布在版本查询和安装通道上同时可见。
 * Args:
 *   desired: 本次构建的包名、版本及 SHA-512 integrity。
 *   channel: latest 或 next。
 *   dependencies: 可注入的查询和等待边界，供时序测试使用。
 * Errors:
 *   发布内容不一致、通道倒退或有界等待后仍不可见时返回异常。
 */
export async function waitForPublication(desired, channel, { lookup = registry, delay = sleep, attempts = 19 } = {}) {
  for (let attempt = 0; attempt < attempts; attempt++) {
    const published = await lookup(desired.name, desired.version);
    const tagged = await lookup(desired.name, channel);
    publicationDecision(desired, published, tagged);
    if (published && tagged?.version === desired.version) return;
    if (attempt + 1 < attempts) await delay(10_000);
  }
  throw new Error('npm version or channel did not become visible after publish');
}

/** publish 完成 GitHub 产物与 npm 的顺序发布，重试不移动 tag 或覆盖既有内容。
 * Errors:
 *   任何校验、权限或出版失败返回异常；不谎报完成，不回退 latest。
 */
async function publish() {
  const out = resolve('dist');
  const manifest = JSON.parse(readFileSync(join(out, 'npm', 'package.json'), 'utf8'));
  const identity = validateManifest(manifest, process.env.RELEASE_TAG);
  const sha = process.env.GITHUB_SHA;
  if (!/^[a-f0-9]{40}$/.test(sha) || git(['rev-parse', 'HEAD']) !== sha || git(['status', '--porcelain'])) throw new Error('Release requires a clean exact main checkout');
  const tarball = 'ccneed-npm-' + identity.version + '.tgz';
  const bytes = readFileSync(join(out, tarball));
  const desired = { name: manifest.name, version: identity.version, integrity: 'sha512-' + createHash('sha512').update(bytes).digest('base64') };
  const existing = await registry(manifest.name, identity.version);
  publicationDecision(desired, existing, await registry(manifest.name, identity.channel));
  await publishGitHub(identity, sha, out, [...verifyArtifacts(out), 'checksums.json', tarball]);
  // 发布前再次核对通道；workflow 的全局 concurrency 串行化所有版本发行。
  const channel = await registry(manifest.name, identity.channel);
  const action = publicationDecision(desired, existing, channel);
  if (action === 'publish') command('npm', npmPublishArgs(join(out, tarball), identity.channel));
  else if (channel?.version !== identity.version) command('npm', ['dist-tag', 'add', manifest.name + '@' + identity.version, identity.channel]);
  await waitForPublication(desired, identity.channel);
  console.log('Verified release ' + identity.tag + ' and npm channel ' + identity.channel);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try { await publish(); } catch (error) { console.error('Release publication failed: ' + error.message); process.exitCode = 1; }
}
