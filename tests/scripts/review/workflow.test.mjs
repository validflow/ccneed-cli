import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const workflow = readFileSync(new URL('../../../.github/workflows/cx-review.yml', import.meta.url), 'utf8');
const quality = readFileSync(new URL('../../../.github/workflows/quality.yml', import.meta.url), 'utf8');
const runner = readFileSync(new URL('../../../scripts/review/run.py', import.meta.url), 'utf8');

test('CX Review enforces fork safety, opt-in public gate, collaborator /cx-review, and workflow_dispatch', () => {
  const review = workflow.split('\n  review:')[1]?.split('\n  post-review:')[0];
  assert.ok(review, 'review job is required');
  assert.match(workflow, /pull_request:/);
  assert.doesNotMatch(workflow, /pull_request_target:/);
  assert.match(workflow, /issue_comment:/);
  assert.match(workflow, /workflow_dispatch:/);
  assert.match(review, /vars\.CCNEED_CX_REVIEW_ENABLED == 'true'/);
  assert.match(review, /github\.event\.pull_request\.head\.repo\.full_name == github\.repository/);
  assert.match(review, /contains\(fromJSON\('\["OWNER","MEMBER","COLLABORATOR"\]'\), github\.event\.comment\.author_association\)/);
  assert.match(review, /startsWith\(github\.event\.comment\.body, '\/cx-review'\)/);
  assert.match(review, /Refusing to review fork PR/);
});

test('CX Review uses shallow fetch, fail-closed trusted tooling, pinned model, and isolated posting job', () => {
  const review = workflow.split('\n  review:')[1]?.split('\n  post-review:')[0];
  const post = workflow.split('\n  post-review:')[1];
  const codex = review?.split('      - name: Run isolated CX Review')[1]?.split('      - name: Upload review report artifact')[0];
  assert.ok(review, 'review job is required');
  assert.ok(post, 'posting job is required');
  assert.ok(codex, 'Codex invocation step is required');

  assert.match(review, /pull-requests:\s*read/);
  assert.doesNotMatch(review, /pull-requests:\s*write|issues:\s*write/);
  assert.doesNotMatch(review, /fetch-depth:\s*0/);
  assert.match(review, /fetch-depth:\s*1/);
  assert.match(review, /persist-credentials:\s*false/);
  assert.match(review, /gh pr diff/);
  assert.match(review, /default branch does not yet contain scripts\/review\/run\.py and \.github\/REVIEW\.md/);

  assert.doesNotMatch(codex, /GH_TOKEN:|GITHUB_TOKEN:/);
  assert.match(codex, /CODEX_REVIEW_MODEL: \$\{\{ vars\.CODEX_REVIEW_MODEL \|\| 'gpt-6\.1-terra' \}\}/);
  assert.match(codex, /CODEX_AUTH_JSON/);
  assert.match(codex, /skipping CX Review cleanly/);

  assert.match(post, /pull-requests:\s*write/);
  assert.match(post, /issues:\s*write/);
  assert.match(post, /actions\/download-artifact@/);
  assert.match(post, /--publish-file review-output\/review-report\.md/);

  assert.match(runner, /--ignore-user-config/);
  assert.match(runner, /--ignore-rules/);
  assert.match(runner, /"--method",\s*"PATCH"/);
});

test('Quality workflow includes docs-only detect, pinned gitleaks 8.24.2, Node 24, preflight, cross-compile, and race coverage', () => {
  assert.match(quality, /\n  detect:/);
  assert.match(quality, /\n  secret-scan:/);
  assert.match(quality, /GITLEAKS_VERSION: "8\.24\.2"/);
  assert.match(quality, /GITLEAKS_SHA256: "fa0500f6b7e41d28791ebc680f5dd9899cd42b58629218a5f041efa899151a8e"/);
  assert.match(quality, /node-version: '24'/);
  assert.match(quality, /node scripts\/release\/preflight\.mjs --check-only/);
  assert.match(quality, /GOOS=linux GOARCH=amd64 go build \.\/\.\.\./);
  assert.match(quality, /GOOS=darwin GOARCH=arm64 go build \.\/\.\.\./);
  assert.match(quality, /GOOS=windows GOARCH=amd64 go build \.\/\.\.\./);
  assert.match(quality, /go test -race -count=1 -coverpkg=\.\/\.\.\. -coverprofile=coverage\.out -covermode=atomic \.\/\.\.\./);
  assert.match(quality, /needs: \[detect, secret-scan, platform, checks\]/);
});
