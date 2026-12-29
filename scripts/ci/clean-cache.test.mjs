import assert from 'node:assert/strict';
import { execSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, dirname, join } from 'node:path';
import test from 'node:test';

test('clean:cache removes only build caches and can run twice', (t) => {
  const root = mkdtempSync(join(tmpdir(), 'cohesion-cache-'));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const project = join(import.meta.dirname, '../..');
  copyFileSync(join(project, 'package.json'), join(root, 'package.json'));
  const caches = ['.turbo', 'apps/frontend/.turbo', 'apps/backend/.turbo', 'apps/backend/tmp/gocache'];
  const keep = [
    'apps/frontend/dist/index.html', 'apps/backend/dist/web/index.html',
    'apps/backend/dist/main.exe', 'apps/backend/tmp/main.exe', 'apps/backend/tmp/logs/app.log',
    'apps/backend/config/dist/data/cohesion_dev.db', 'apps/backend/config/secrets/key',
    'apps/backend/dist/data/system-status.json', 'dist/release/checksums.txt',
  ];
  for (const name of [...caches.map(dir => join(dir, 'entry')), ...keep]) {
    const file = join(root, name);
    mkdirSync(dirname(file), { recursive: true });
    writeFileSync(file, name);
  }

  const env = { ...process.env, PATH: join(project, 'node_modules/.bin') + delimiter + process.env.PATH };
  for (let run = 0; run < 2; run++) {
    execSync('pnpm run clean:cache', { cwd: root, env });
    for (const dir of caches) assert.ok(!existsSync(join(root, dir)), dir);
    for (const name of keep) assert.equal(readFileSync(join(root, name), 'utf8'), name);
  }
});
