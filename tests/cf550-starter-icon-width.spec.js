// tests/cf550-starter-icon-width.spec.js
const { test, expect } = require('@playwright/test');
const { guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

test('CF-550: Starter Blueprints modal .example-icon badges fit labels without horizontal clipping', async ({ page }) => {
  await page.goto('/');
  await canvasSettled(page);

  await page.locator('#examplesBtn').click();
  const modal = page.locator('#examplesModal');
  await expect(modal).toBeVisible();

  const cards = modal.locator('.example-card');
  await expect(cards.first()).toBeVisible();
  const count = await cards.count();
  expect(count).toBeGreaterThanOrEqual(11);

  const clipped = await modal.locator('.example-icon').evaluateAll((els) =>
    els
      .map((el) => ({
        text: (el.textContent || '').trim(),
        clientWidth: el.clientWidth,
        scrollWidth: el.scrollWidth,
      }))
      .filter((x) => x.scrollWidth > x.clientWidth)
  );
  expect(clipped).toEqual([]);
});
