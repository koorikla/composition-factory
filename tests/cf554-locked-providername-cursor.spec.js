// tests/cf554-locked-providername-cursor.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

test('CF-554: locked providerName type select emits single style attribute with cursor not-allowed', async ({ page, request }) => {
  await resetDoc(request);
  await page.goto('/');
  await canvasSettled(page);
  await page.click('.node[data-id="xrd"] .node-h');
  const sel = page.locator('#insp select[data-pt="providerName"]');
  await expect(sel).toBeDisabled();
  const cursor = await sel.evaluate((el) => getComputedStyle(el).cursor);
  expect(cursor).toBe('not-allowed');
});
