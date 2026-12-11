// tests/cf556-render-warn-banner-overlap.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

test('CF-556: #render-warn-banner does not cover palette tabs, search inputs, or inspector header', async ({ page, request }) => {
  test.setTimeout(90000);
  await resetDoc(request);

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/');
  await canvasSettled(page);

  // Trigger Validate with an invalid raw expression (also works if Docker/crossplane is unavailable,
  // since either render error or unavailable diagnostic opens #render-warn-banner).
  const doc = await (await request.get('/api/blueprint')).json();
  doc.spec.resources.find((r) => r.name === 'dead-letter').fields.tags = {
    raw: '{purpose: {{ $spec.doesNotExist | quote }}}',
  };
  const put = await request.put('/api/blueprint', { data: doc });
  expect(put.ok()).toBeTruthy();

  await page.reload();
  await canvasSettled(page);

  await page.click('#drawer-min-btn');
  await page.click('#validateBtn');

  await expect(page.locator('#valid')).toContainText(/(?:validation|render) error|(?:validation|render) check unavailable/, { timeout: 90000 });
  const banner = page.locator('#render-warn-banner');
  await expect(banner).toBeVisible();

  const targets = [
    { name: 'Kinds tab', locator: page.locator('#rtabs button[data-r="kinds"]') },
    { name: 'Sources tab', locator: page.locator('#rtabs button[data-r="src"]') },
    { name: 'Palette search', locator: page.locator('#psearch') },
    { name: 'Inspector Manifest tab', locator: page.locator('#vseg button[data-view="manifest"]') },
    { name: 'Inspector Fields tab', locator: page.locator('#vseg button[data-view="fields"]') },
    { name: 'Inspector search', locator: page.locator('#insp-search') },
  ];

  const bannerBox = await banner.boundingBox();
  expect(bannerBox).toBeTruthy();

  for (const t of targets) {
    await expect(t.locator).toBeVisible();
    const box = await t.locator.boundingBox();
    expect(box, `${t.name} boundingBox`).toBeTruthy();
    expect(box.y, `${t.name} should start below #render-warn-banner`).toBeGreaterThanOrEqual(bannerBox.y + bannerBox.height - 1);

    const hitId = await t.locator.evaluate((el) => {
      const r = el.getBoundingClientRect();
      const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return hit ? (el.contains(hit) || hit === el ? 'OK' : (hit.id || hit.className)) : 'null';
    });
    expect(hitId, `${t.name} hit-test`).toBe('OK');
  }
});
