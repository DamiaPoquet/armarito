// Optional browser regressions. Run after make build, with Playwright installed.
// Use a private, disposable database per browser, never a personal pantry.
const assert = require('node:assert/strict');
const { spawn } = require('node:child_process');
const { once } = require('node:events');
const { mkdtemp, rm } = require('node:fs/promises');
const net = require('node:net');
const os = require('node:os');
const path = require('node:path');
const { setTimeout: delay } = require('node:timers/promises');
const { chromium, webkit } = require('playwright');

async function demo(run) {
  const local = net.createServer();
  local.listen(0, '127.0.0.1');
  await once(local, 'listening');
  const addr = '127.0.0.1:' + local.address().port;
  await new Promise(resolve => local.close(resolve));
  const folder = await mkdtemp(path.join(os.tmpdir(), 'armarito-ui-'));
  const server = spawn(path.join(__dirname, '../bin/armarito'), [
    'serve', '--demo', '--auth-mode', 'disabled', '--addr', addr,
    '--db', path.join(folder, 'kitchen.db'), '--media-dir', path.join(folder, 'media')
  ], { cwd: folder, stdio: 'ignore' });
  const closed = once(server, 'close');
  try {
    await once(server, 'spawn');
    const base = 'http://' + addr;
    for (let tries = 0; tries < 80; tries++) {
      if (server.exitCode !== null) throw new Error('Demo exited before startup');
      if (await fetch(base).then(r => r.ok, () => false)) return await run(base);
      await delay(50);
    }
    throw new Error('Demo failed to start');
  } finally {
    server.kill();
    await closed.catch(() => {});
    await rm(folder, {recursive: true, force: true});
  }
}

async function check(browser, baseURL, phone) {
  const context = await browser.newContext({
    baseURL, locale: phone ? 'es-ES' : 'en-US',
    viewport: phone ? {width: 390, height: 844} : {width: 1440, height: 940},
    isMobile: phone, hasTouch: phone, reducedMotion: 'reduce'
  });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', err => errors.push(err.message));
  page.setDefaultTimeout(7000);
  const click = selector => page.locator(selector).first().click();
  const stockChange = selector => Promise.all([
    page.waitForResponse(r => r.url().includes('/pantry/rows') && r.ok()), click(selector)
  ]);
  const spinach = '.stock-row[data-product-id="3"]';
  await page.goto('/');
  await click('.quick.review');
  assert.ok(await page.isVisible('#check-date'));
  assert.equal(await page.inputValue('#c-amt'), '');
  await click('#dlg-consume [command=close]');
  await click('#start-purchase');
  await page.selectOption('#p-prod', '3');
  const date = await page.inputValue('#p-due');
  await click('#dlg-purchase [data-date-days="30"]');
  assert.notEqual(await page.inputValue('#p-due'), date);
  await click('#dlg-purchase [data-date-days=""]');
  assert.equal(await page.inputValue('#p-due'), date);
  await page.fill('#p-amt', '125');
  await stockChange('#dlg-purchase [data-repeat]');
  await page.locator(spinach + '[data-available="325"]').waitFor({state: 'attached'});
  await stockChange('#repeat-status button');
  await page.locator(spinach + '[data-available="200"]').waitFor({state: 'attached'});
  await click('#dlg-purchase .dialog-head button');

  await click('[data-filter=soon]');
  await click('#soon-recipes');
  await page.fill('[data-find]', 'spinach');
  assert.equal(await page.locator('.recipe-card:visible').count(), 2);
  await page.goto('/recipes?filter=ready');
  assert.equal(await page.locator('.recipe-card:visible .recipe-status .over').count(), 0);
  await page.goto('/products/4');
  assert.match(await page.innerText('.related-recipes'), /Greek Yogurt/);
  await click('[commandfor=dlg-p-use]');
  assert.equal(await page.inputValue('#pd-amount'), '');
  await page.goto('/recipes/3/cook');
  assert.ok(await page.isVisible('#cook-warning'));
  await page.fill('#cook-servings', '1');
  assert.equal(await page.isVisible('#cook-ready'), false);
  await page.goto('/recipes/2/cook?servings=3');
  await click('.cook-step');
  assert.equal(await page.locator('.cook-step[aria-pressed=true]').count(), 1);
  await click('#reset-steps');
  assert.equal(await page.locator('.cook-step[aria-pressed=true]').count(), 0);
  await click('[commandfor=dlg-plan-recipe]');
  assert.equal(await page.inputValue('#pr-serv'), '3');

  await page.goto('/shopping');
  await page.fill('#shop-query', 'yog');
  await click('#shop-suggestions [role=option]');
  assert.equal(await page.inputValue('#shop-quantity'), '');
  await page.fill('#shop-quantity', '150');
  await click('#shop-entry button[type=submit]');
  await page.locator('.shop-row[data-product-name="Greek Yogurt"][data-amount="150"]').waitFor();
  await click('button[commandfor=new-list]');
  await page.fill('#list-name', 'Weekend');
  await click('#new-list button[type=submit]');
  await page.waitForURL('**/shopping/2');
  await page.goto('/meal-plan');
  await click('[data-action=meal-add-missing]');
  await click('#choose-list .dialog-head button');
  await click('[data-action=meal-add-missing]');
  await click('[data-destination="2"]');
  await click('.meal-needs a[href$="/shopping/2"]');
  assert.equal(await page.getAttribute('.shop-row[data-product-name="Baby Spinach"]', 'data-amount'), '20');

  // Emulate an interruption even when the browser's service worker owns the page.
  await page.goto('/shopping/1?mode=shop');
  await page.evaluate(() => {
    window.originalFetch = window.fetch;
    window.fetch = (url, opts) => opts?.method === 'PATCH'
      ? Promise.resolve(new Response('Offline', {status: 503})) : window.originalFetch(url, opts);
  });
  await click('.shop-check[data-product]');
  await page.locator('#retry-sync').waitFor();
  await page.evaluate(() => { window.fetch = window.originalFetch; });
  await click('#retry-sync');
  await page.locator('#offline-banner').waitFor({state: 'hidden'});
  await page.reload();
  await page.locator('.is-done input:checked').waitFor();
  await click('.is-done input');
  await page.locator('.shop-row.is-done').waitFor({state: 'detached'});
  assert.equal(await page.innerText('#shop-total'), '0 / 3');
  await page.goto('/meal-plan');
  await click('.meal-detail a[href*="/recipes/2/cook?entry="]');
  const scheduledUrl = page.url();
  await page.fill('#cook-servings', '1');
  await click('[data-action=cook-recipe]');
  await page.waitForURL('**/meal-plan?from=*');
  await page.locator('.meal:has(a[href*="/recipes/2/cook"]) .badge-fresh').waitFor();
  assert.match(await page.locator('.meal:has(a[href*="/recipes/2/cook"]) small').innerText(), phone ? /1 ración$/ : /1 serving$/);
  await page.goto(scheduledUrl);
  assert.equal(await page.inputValue('#cook-servings'), '1');
  assert.equal(await page.locator('[data-action=cook-recipe]').count(), 0);
  await page.goto('/');
  assert.equal(await page.getAttribute(spinach, 'data-available'), '140');
  assert.deepEqual(errors, []);
  await context.close();
}

(async () => {
  for (const [engine, executablePath] of [[chromium, process.env.CHROMIUM_PATH], [webkit, process.env.WEBKIT_PATH]]) {
    const browser = await engine.launch({executablePath});
    try {
      await demo(base => check(browser, base, engine === webkit));
      console.log(engine.name(), 'passed');
    } finally {
      await browser.close();
    }
  }
})().catch(err => { console.error(err); process.exitCode = 1; });
