import assert from 'node:assert/strict';
import test from 'node:test';
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import {
  validateLock,
  preflight,
  assertPublicDistribution,
  extractChangelogSection,
  versionedPluginManifests,
  versionedMarketplaceManifests,
} from '../../../scripts/release/preflight.mjs';

const repoRoot = fileURLToPath(new URL('../../../', import.meta.url));

/** writePreflightFixture 创建完整的发行预检测试目录。
 * Args:
 *   version: 全部清单与变更日志同步使用的版本号。
 * Returns:
 *   临时目录路径。
 */
function writePreflightFixture(version = '0.1.0') {
  const root = mkdtempSync(join(tmpdir(), 'ccneed-preflight-ready-'));
  const manifest = { name: '@validflow/ccneed-cli', version, private: false, license: 'MIT' };
  writeFileSync(join(root, 'package.json'), JSON.stringify(manifest));
  writeFileSync(join(root, 'package-lock.json'), JSON.stringify({ ...manifest, packages: { '': manifest } }));
  for (const file of versionedPluginManifests) {
    mkdirSync(dirname(join(root, file)), { recursive: true });
    writeFileSync(join(root, file), JSON.stringify({ name: 'ccneed', version }));
  }
  for (const file of versionedMarketplaceManifests) {
    mkdirSync(dirname(join(root, file)), { recursive: true });
    writeFileSync(join(root, file), JSON.stringify({ name: 'ccneed', plugins: [{ name: 'ccneed', source: './', version }] }));
  }
  mkdirSync(join(root, 'skills', 'ccneed'), { recursive: true });
  mkdirSync(join(root, 'docs', 'en'), { recursive: true });
  mkdirSync(join(root, 'docs', 'zh'), { recursive: true });
  writeFileSync(join(root, 'LICENSE'), 'fixture license');
  writeFileSync(join(root, 'skills', 'ccneed', 'SKILL.md'), 'fixture skill');
  writeFileSync(join(root, 'docs', 'en', 'CHANGELOG.md'), `# Changelog\n\n## ${version}\n\n- English release note.\n\n## 0.0.9\n\n- Older note.\n`);
  writeFileSync(join(root, 'docs', 'zh', 'CHANGELOG.md'), `# 更新记录\n\n## ${version}\n\n- 中文发布说明。\n\n## 0.0.9\n\n- 更早记录。\n`);
  return root;
}

test('public npm publication requires publicly downloadable GitHub release assets', () => {
  assert.doesNotThrow(() => assertPublicDistribution('false'));
  for (const value of ['true', '', undefined]) assert.throws(() => assertPublicDistribution(value), /public GitHub repository/);
});

test('lock version and package name must match at both root levels', () => {
  const manifest = { name: '@validflow/ccneed-cli', version: '0.1.0' };
  const lock = { ...manifest, packages: { '': { ...manifest } } };
  validateLock(manifest, lock);
  for (const broken of [null, { ...lock, version: '0.2.0' }, { ...lock, packages: { '': { ...manifest, name: '@other/cli' } } }]) assert.throws(() => validateLock(manifest, broken), /lockfile/);
});

test('development scaffold fixture cannot pass a publish preflight', () => {
  const root = mkdtempSync(join(tmpdir(), 'ccneed-preflight-'));
  writeFileSync(join(root, 'package.json'), JSON.stringify({ version: '0.0.0', private: true }));
  assert.throws(() => preflight(root, 'v0.0.0'), /placeholder/);
});

test('ready release requires matching lockfile, all 12 manifests, Skill, and EN/ZH changelogs', () => {
  const root = writePreflightFixture('0.1.0');
  preflight(root, 'v0.1.0');

  for (const file of ['LICENSE', 'skills/ccneed/SKILL.md', 'docs/en/CHANGELOG.md', 'docs/zh/CHANGELOG.md']) {
    const backup = file.endsWith('CHANGELOG.md')
      ? `# Changelog\n\n## 0.1.0\n\n- Release note.\n`
      : 'fixture material';
    writeFileSync(join(root, file), '');
    assert.throws(() => preflight(root, 'v0.1.0'), /empty/i, file);
    writeFileSync(join(root, file), backup);
  }
});

test('preflight fails when any plugin or marketplace manifest drifts from package.json', () => {
  for (const file of versionedPluginManifests) {
    const root = writePreflightFixture('0.1.26');
    writeFileSync(join(root, file), JSON.stringify({ name: 'ccneed', version: '0.1.25' }));
    assert.throws(() => preflight(root, 'v0.1.26'), /Manifest version mismatch/, file);
  }
  for (const file of versionedMarketplaceManifests) {
    const root = writePreflightFixture('0.1.26');
    writeFileSync(join(root, file), JSON.stringify({ name: 'ccneed', plugins: [{ name: 'ccneed', source: './', version: '0.1.25' }] }));
    assert.throws(() => preflight(root, 'v0.1.26'), /Marketplace manifest version mismatch/, file);
  }
});

test('preflight fails when EN or ZH changelog lacks a non-empty matching version section', () => {
  for (const file of ['docs/en/CHANGELOG.md', 'docs/zh/CHANGELOG.md']) {
    const missing = writePreflightFixture('0.1.26');
    writeFileSync(join(missing, file), '# Changelog\n\n## 0.1.25\n\n- Old entry.\n');
    assert.throws(() => preflight(missing, 'v0.1.26'), /Missing changelog section/, file);

    const empty = writePreflightFixture('0.1.26');
    writeFileSync(join(empty, file), '# Changelog\n\n## 0.1.26\n\n## 0.1.25\n\n- Old entry.\n');
    assert.throws(() => preflight(empty, 'v0.1.26'), /Empty changelog section/, file);
  }
});

test('extractChangelogSection isolates only the requested version section', () => {
  const md = '# Changelog\r\n\r\n## 0.1.26\r\n\r\n- Added update command.\r\n- Fixed deleted KB watch.\r\n\r\n## 0.1.25\r\n\r\n- Older entry.\r\n';
  const latest = extractChangelogSection(md, '0.1.26');
  assert.equal(latest, '## 0.1.26\n\n- Added update command.\n- Fixed deleted KB watch.\n');
  assert.doesNotMatch(latest, /0\.1\.25|Older entry/);

  const oldest = extractChangelogSection(md, '0.1.25');
  assert.equal(oldest, '## 0.1.25\n\n- Older entry.\n');

  assert.throws(() => extractChangelogSection(md, '0.1.99'), /Missing changelog section/);
  assert.throws(() => extractChangelogSection('## 0.1.26\n\n   \n## 0.1.25\n- ok\n', '0.1.26'), /Empty changelog section/);
});

test('real repository manifests, lockfile, and EN/ZH changelogs pass preflight parity', () => {
  assert.doesNotThrow(() => preflight(repoRoot));
});
