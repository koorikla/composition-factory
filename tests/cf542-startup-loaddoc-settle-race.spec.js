// tests/cf542-startup-loaddoc-settle-race.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

test.beforeEach(async ({ request }) => {
  await resetDoc(request);
});

test('CF-542: canvasSettled waits for initial store.loadDoc() before resolving empty canvas frames', async ({ page }) => {
  let resolveBp;
  const bpPending = new Promise((r) => { resolveBp = r; });
  await page.route('**/api/blueprint', async (route) => {
    if (route.request().method() === 'GET') await bpPending;
    await route.continue();
  });

  try {
    await page.goto('/');
    let resolvedEarly = false;
    const settled = canvasSettled(page).then(() => { resolvedEarly = true; });

    await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(() => requestAnimationFrame(r)))))));
    expect(resolvedEarly).toBe(false);

    resolveBp();
    await settled;
    const hasDoc = await page.evaluate(() => Boolean(window.store && window.store.state && window.store.state.doc));
    expect(hasDoc).toBe(true);
  } finally {
    resolveBp();
  }
});
