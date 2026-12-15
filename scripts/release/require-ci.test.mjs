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
