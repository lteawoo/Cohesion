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
