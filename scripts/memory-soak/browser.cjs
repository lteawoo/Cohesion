const assert = require('node:assert/strict');
const { spawn, execFileSync } = require('node:child_process');
const { randomBytes } = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: sleep } = require('node:timers/promises');
const { chromium } = require('playwright');

const output = process.argv[2];
const short = process.argv.includes('--short');
const previewMode = process.argv.find(arg => arg.startsWith('--preview-'));
const secret = () => randomBytes(24).toString('hex');
const report = data => console.log(JSON.stringify({ at: new Date(), ...data }));

async function run() {
  assert(output && !output.startsWith('-'), 'Specify a new output directory');
  if (previewMode) assert(['--preview-esc', '--preview-click'].includes(previewMode) && !short);
  fs.mkdirSync(output, { mode: 0o700 });
  const root = fs.mkdtempSync(path.join(os.tmpdir(), 'cohesion-memory-'));
  const space = path.join(root, 'shared');
  const state = path.join(root, 'state');
  const port = execFileSync('python3', ['-c',
    'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])',
  ], { encoding: 'utf8' }).trim();
  const origin = 'http://127.0.0.1:' + port;
  const password = secret();
  let browser, server;
  try {
    fs.mkdirSync(path.join(space, 'probeFolder'), { recursive: true });
    fs.mkdirSync(path.join(state, 'config'), { recursive: true });
    const config = fs.readFileSync('apps/backend/config/config.prod.yaml', 'utf8');
    fs.writeFileSync(path.join(state, 'config/config.prod.yaml'), config.replace('port: "3000"', 'port: "' + port + '"'));
    const binary = path.resolve('apps/backend/dist/main.exe');
    fs.accessSync(binary, fs.constants.X_OK);
    server = spawn(binary, [], {
      env: { ...process.env, COHESION_STATE_ROOT: state, COHESION_JWT_SECRET: secret(),
        COHESION_ADMIN_USER: 'setup', COHESION_ADMIN_PASSWORD: password },
      stdio: 'ignore',
    });
    browser = await chromium.launch({ args: ['--disable-background-timer-throttling', '--disable-renderer-backgrounding'] });
    const clip = await browser.newPage({ viewport: { width: 320, height: 240 }, recordVideo: { dir: root } });
    const video = clip.video();
    await clip.setContent('<body style="background:teal">Cohesion</body>');
    await clip.screenshot({ path: path.join(space, 'probe.png') });
    await sleep(1100);
    await clip.close();
    await video.saveAs(path.join(space, 'probe.webm'));
    const listener = execFileSync('lsof', ['-nP', '-a', '-p', String(server.pid), '-iTCP:' + port, '-sTCP:LISTEN', '-t']);
    assert.equal(listener.toString().trim(), String(server.pid));
    const page = await browser.newPage({ viewport: { width: 1440, height: 960 }, locale: 'en-US' });
    page.setDefaultTimeout(20000);
    for (const [url, data] of [
      ['auth/login', { username: 'setup', password }],
      ['spaces', { space_name: 'Memory409', space_path: space }],
    ]) {
      const res = await page.request.post(origin + '/api/' + url, { data, headers: { Origin: origin } });
      assert(res.ok(), url + ' returned ' + res.status());
    }
    await page.goto(origin);
    await page.getByText('Memory409', { exact: true }).first().click();
    await page.getByText('probe.png', { exact: true }).first().waitFor();
    await workload(page);
  } finally {
    await browser?.close();
    if (server?.exitCode === null && server.signalCode === null) {
      const exited = new Promise(resolve => server.once('exit', resolve));
      server.kill();
      await Promise.race([exited, sleep(3000)]);
      if (server.exitCode === null && server.signalCode === null) {
        server.kill('SIGKILL');
        await exited;
      }
    }
    fs.rmSync(root, { recursive: true, force: true });
  }
}

async function workload(page) {
  const cdp = await page.context().newCDPSession(page);
  const file = name => page.locator('[data-explorer-item="' + name + '"]');
  const panel = page.locator('.file-preview-panel');
  const trigger = page.getByTestId('transfer-center-trigger');
  const stats = { folders: 0, images: 0, videos: 0, blocked: 0, errors: 0 };
  page.on('pageerror', err => { stats.errors++; console.error(err.message); });
  await page.route('**/files/upload', route => {
    stats.blocked++;
    return route.fulfill({ status: 500, json: { message: 'probe' } });
  });

  async function preview(video) {
    await file(video ? 'probe.webm' : 'probe.png').dblclick();
    await page.waitForFunction(isVideo => {
      const el = document.querySelector('.file-preview-panel ' + (isVideo ? 'video' : 'img'));
      return isVideo ? el?.readyState >= 1 : el?.naturalWidth > 0;
    }, video);
    stats[video ? 'videos' : 'images']++;
    if (previewMode === '--preview-click') {
      await panel.locator('.file-preview-header button').first().click();
    } else {
      await page.keyboard.press('Escape');
    }
    await panel.waitFor({ state: 'detached' });
  }

  if (previewMode) {
    for (let i = 1; i <= 100; i++) {
      await preview(false);
      if (![10, 50, 100].includes(i)) continue;
      await sleep(500);
      await cdp.send('HeapProfiler.collectGarbage');
      await snapshot(cdp, i);
      report({ i, previewMode, sets: countSets(i), ...await cdp.send('Memory.getDOMCounters') });
    }
    assert.equal(stats.errors, 0);
    return;
  }

  const records = () => JSON.parse(sessionStorage.getItem('cohesion-transfer-center-v1')).state.transfers.length;
  const start = Date.now();
  const loops = short ? 2 : 500;
  for (let i = 0; i < loops; i++) {
    if (!short) await sleep(Math.max(0, start + i * 7200 - Date.now()));
    await file('probeFolder').dblclick();
    await page.locator('.folder-toolbar-parent').waitFor();
    await page.locator('.space-nav-label').filter({ hasText: 'Memory409' }).first().click();
    await file('probe.png').waitFor();
    stats.folders += 2;
    await preview(false);
    if (i % 5 === 0) await preview(true);
    const files = [0, 1].map(j => ({ name: 'probe-' + i + '-' + j + '.txt', mimeType: 'text/plain', buffer: Buffer.from('a') }));
    await page.locator('input[type=file]').first().setInputFiles(files);
    await page.waitForFunction(names => {
      const items = JSON.parse(sessionStorage.getItem('cohesion-transfer-center-v1') || '{}').state?.transfers;
      return names.every(name => items?.some(item => item.name === name && item.status === 'failed'));
    }, files.map(f => f.name));
    if (await trigger.getAttribute('aria-expanded') === 'true') await trigger.click();
    if ((i + 1) % 10 && !short) continue;
    await sleep(short ? 300 : 3700);
    await cdp.send('HeapProfiler.collectGarbage');
    report({ i: i + 1, ...stats, transfers: await page.evaluate(records),
      ...await cdp.send('Memory.getDOMCounters'), ...await cdp.send('Runtime.getHeapUsage') });
    if ([50, 250, 500].includes(i + 1)) await snapshot(cdp, i + 1);
  }
  if (!short) await sleep(Math.max(0, start + 3600000 - Date.now()));
  report({ duration: Date.now() - start });
  assert.equal(stats.blocked, loops * 2);
  assert.equal(stats.errors, 0);
  assert.equal(await page.evaluate(records), Math.min(24, loops * 2));
}

function countSets(step) {
  const { snapshot, nodes, strings } = JSON.parse(fs.readFileSync(path.join(output, 'heap-' + step + '.heapsnapshot'), 'utf8'));
  const { node_fields: fields, node_types: types } = snapshot.meta;
  const name = fields.indexOf('name');
  const type = fields.indexOf('type');
  let count = 0;
  for (let i = 0; i < nodes.length; i += fields.length) {
    if (types[type][nodes[i + type]] === 'object' && strings[nodes[i + name]] === 'Set') count++;
  }
  return count;
}

async function snapshot(cdp, step) {
  const fd = fs.openSync(path.join(output, 'heap-' + step + '.heapsnapshot'), 'wx', 0o600);
  const write = event => fs.writeSync(fd, event.chunk);
  cdp.on('HeapProfiler.addHeapSnapshotChunk', write);
  try {
    await cdp.send('HeapProfiler.takeHeapSnapshot', { reportProgress: false });
  } finally {
    cdp.off('HeapProfiler.addHeapSnapshotChunk', write);
    fs.closeSync(fd);
  }
}

run().catch(error => { console.error(error); process.exitCode = 1; });
