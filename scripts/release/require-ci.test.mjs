import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

test('release checks the checked-out revision before installing dependencies and before publishing', () => {
  const yaml = readFileSync(new URL('../../.github/workflows/release.yml', import.meta.url), 'utf8');
  const gate = 'node scripts/release/require-ci.mjs';
  assert.ok(yaml.includes(gate), 'release workflow has no main CI check');
  assert.ok(yaml.indexOf(gate) < yaml.indexOf('pnpm install'));
  assert.ok(yaml.lastIndexOf(gate) > yaml.indexOf('Run backend tests'));
  assert.ok(yaml.lastIndexOf(gate) < yaml.indexOf('goreleaser/goreleaser-action'));
  assert.match(yaml, /actions: read/);
});

import { checkRelease } from './require-ci.mjs';

const sha = 'a'.repeat(40);
const ok = { head_sha: sha, head_branch: 'main', event: 'push', status: 'completed', conclusion: 'success' };
const opts = { sha, repo: 'owner/project', tag: 'v1.2.3' };
for (const [name, runs] of Object.entries({
  missing: [], pending: [{ ...ok, status: 'in_progress' }], cancelled: [{ ...ok, conclusion: 'cancelled' }],
  failed: [{ ...ok, conclusion: 'failure' }, ok], mismatch: [{ ...ok, head_sha: 'b'.repeat(40) }],
  branch: [{ ...ok, head_branch: 'feature' }], pr: [{ ...ok, event: 'pull_request' }],
})) {
  test('blocks ' + name + ' without tagging', () => {
    const calls = [];
    assert.throws(() => checkRelease({ ...opts, execute(command) {
      calls.push(command);
      return JSON.stringify({ workflow_runs: runs });
    } }), /main CI/);
    assert.deepEqual(calls, ['gh']);
  });
}

test('API errors block release', () => {
  assert.throws(() => checkRelease({ ...opts, execute() { throw Error('offline'); } }), /offline/);
});

test('only the requested tag on the verified revision is created', () => {
  const calls = [];
  const execute = (...args) => {
    calls.push(args);
    return JSON.stringify({ workflow_runs: [ok] });
  };
  checkRelease({ ...opts, execute, tag: undefined });
  assert.equal(calls.length, 1);
  assert.match(calls[0][2], /ci\.yml\/runs\?event=push&branch=main&head_sha=a{40}&per_page=1$/);
  checkRelease({ ...opts, execute });
  assert.deepEqual(calls[2], ['git', 'tag', '-a', opts.tag, sha, '-m', opts.tag]);
});

test('정식 태그와 일치하는 요약 파일만 GoReleaser 헤더로 전달한다', { skip: process.platform === 'win32' }, async (t) => {
  const { execFileSync } = await import('node:child_process');
  const { mkdtempSync, mkdirSync, rmSync, writeFileSync } = await import('node:fs');
  const { tmpdir } = await import('node:os');
  const { join } = await import('node:path');
  const dir = mkdtempSync(join(tmpdir(), 'release-header-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const workflow = readFileSync(new URL('../../.github/workflows/release.yml', import.meta.url), 'utf8');
  const script = workflow.split('id: notes')[1].split('run: |')[1].split('\n      - name:')[0];
  const output = join(dir, 'output');
  const notes = '.github/release-notes/v1.2.3.md';
  mkdirSync(join(dir, '.github/release-notes'), { recursive: true });
  writeFileSync(join(dir, notes), '## Changes');
  for (const tag of ['v1.2.3', 'v1.2.4', 'v1.2.3-rc', '../v1.2.3']) {
    writeFileSync(output, '');
    execFileSync('bash', ['-eu', '-c', script], {
      cwd: dir, env: { GITHUB_REF_NAME: tag, GITHUB_OUTPUT: output },
    });
    assert.equal(readFileSync(output, 'utf8').trim(), tag === 'v1.2.3' ? 'args=--release-header ' + notes : '');
  }
});
