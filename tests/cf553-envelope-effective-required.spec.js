// tests/cf553-envelope-effective-required.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');
const pristine = require('./fixtures/pristine-doc.json');

guardPageErrors();

test('CF-553: Canvas and Inspector mark active envelope fields required and warn on optional param wires', async ({ page, request }) => {
  const doc = JSON.parse(JSON.stringify(pristine));
  doc.spec.xrd.parameters.optProv = { type: 'string', required: false };
  doc.spec.xrd.parameters.optSecret = { type: 'string', required: false };
  const wq = doc.spec.resources.find((r) => r.name === 'work-queue');
  wq.envelope = {
    'providerConfigRef.name': { from: 'params.optProv' },
    'writeConnectionSecretToRef.name': { from: 'params.optSecret' },
  };
  await resetDoc(request, doc);

  await page.goto('/');
  await canvasSettled(page);

  const provPort = page.locator('.node[data-id="work-queue"] .port[data-path="envelope.providerConfigRef.name"]');
  await expect(provPort).toBeVisible();
  await expect(provPort).toHaveClass(/req/);
  await expect(provPort).toHaveClass(/port-opt-warn/);

  // Solo optional writeConnectionSecretToRef.name must NOT mark required or warn (CF-520)
  const secretPort = page.locator('.node[data-id="work-queue"] .port[data-path="envelope.writeConnectionSecretToRef.name"]');
  await expect(secretPort).toBeVisible();
  await expect(secretPort).not.toHaveClass(/\breq\b/);
  await expect(secretPort).not.toHaveClass(/\bport-opt-warn\b/);

  await page.click('.node[data-id="work-queue"] .node-h');
  await page.click('#vseg button[data-view="fields"]');
  const provRow = page.locator('#insp .insp-sec .fld').filter({ hasText: 'providerConfigRef.name' });
  await expect(provRow).toHaveCount(1);
  await expect(provRow.locator('.rq')).toHaveCount(1);
  await expect(provRow.locator('.wire-warn')).toHaveCount(1);
});
