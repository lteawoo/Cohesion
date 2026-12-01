const assert = require('node:assert/strict');
const { createInterface } = require('node:readline');
const { chromium } = require('playwright');

async function main() {
  const [base, fixture, space, expectedBytes, delay] = process.argv.slice(2);
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({ locale: 'ko-KR' });
    page.setDefaultTimeout(15_000);
    const sessionRequest = /\/files\/upload-sessions(?:\?|$)/;
    let interrupt = false;
    await page.route(sessionRequest, async route => {
      const request = route.request();
      if (request.method() === 'PATCH') {
        if (interrupt && Number(request.headers()['upload-offset']) > 0) {
          await route.abort();
          return;
        }
        if (Number(delay)) {
          await new Promise(resolve => setTimeout(resolve, Number(delay)));
        }
      }
      await route.continue();
    });
    await page.goto(base);
    await page.getByPlaceholder('아이디', { exact: true }).fill('soak-writer');
    await page.getByPlaceholder('비밀번호', { exact: true }).fill(process.env.TRANSFER_SOAK_PASSWORD);
    await page.getByRole('button', { name: '로그인', exact: true }).click();
    await page.getByRole('treeitem', { name: space, exact: true }).click();
    const picker = page.locator('input[type=file][multiple]').first();
    await picker.waitFor({ state: 'attached' });
    console.log(JSON.stringify({ ready: true }));

    for await (const message of createInterface({ input: process.stdin })) {
      if (message === 'stop') break;
      await page.reload();
      await page.getByRole('treeitem', { name: space, exact: true }).click();
      await picker.waitFor({ state: 'attached' });
      const isSession = response => sessionRequest.test(new URL(response.url()).pathname);
      if (message === 'quota' || message === 'interrupt') {
        interrupt = message === 'interrupt';
        const admission = page.waitForResponse(response => {
          if (!isSession(response) || response.request().method() !== 'POST') return false;
          return response.request().postDataJSON()?.conflictPolicy === 'overwrite';
        });
        const firstChunk = interrupt ? page.waitForResponse(response =>
          isSession(response) && response.request().method() === 'PATCH') : null;
        await picker.setInputFiles(fixture);
        const conflict = page.getByRole('dialog').filter({ hasText: '업로드 충돌 처리' });
        await conflict.getByRole('button', { name: '적용', exact: true }).click();
        const response = await admission;
        if (interrupt) {
          assert.equal(response.status(), 200);
          const part = await firstChunk;
          assert.equal(part.status(), 200);
          const result = await part.json();
          assert.equal(result.offset, 4 * 1024 * 1024);
          console.log(JSON.stringify({ id: result.id, offset: result.offset }));
        } else {
          assert.equal(response.status(), 507);
          console.log(JSON.stringify({ status: response.status() }));
        }
        continue;
      }
      assert.equal(message, 'upload');
      interrupt = false;
      const complete = page.waitForResponse(response => {
        const url = new URL(response.url());
        return isSession(response) && url.searchParams.has('id') &&
          response.request().method() === 'POST';
      }, { timeout: 180_000 });
      await picker.setInputFiles(fixture);
      const response = await complete;
      assert.equal(response.status(), 200);
      const result = await response.json();
      assert.equal(result.status, 'uploaded');
      assert.equal(result.offset, Number(expectedBytes));
      await page.getByText('browser.bin', { exact: true }).first().waitFor();
      console.log(JSON.stringify({ uploaded: result.offset }));
    }
  } finally {
    await browser.close();
  }
}

main().catch(error => {
  // Keep request URLs, upload session IDs, and form values out of the evidence.
  console.error(error.name, error.message.split('\n')[0]);
  process.exitCode = 1;
});
