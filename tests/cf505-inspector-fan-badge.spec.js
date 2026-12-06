// tests/cf505-inspector-fan-badge.spec.js
const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors } = require('./helpers');

guardPageErrors();

const BLANK_BLUEPRINT = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'blank' },
  spec: {
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {
        providerName: {
          type: 'string',
          required: true,
          description: 'Crossplane ProviderConfig name to use for managed resources',
        },
      },
    },
    resources: [],
  },
};

test('CF-505: XRD parameter wire-count badge stays aligned inside its parameter row and within Inspector bounds', async ({ page, request }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await resetDoc(request, BLANK_BLUEPRINT);
  await page.goto('/');

  await page.click('.node[data-id="xrd"] .node-h');

  const paramRow = page.locator('#insp .fld:has(input[data-pn="providerName"]) .frow').first();
  await expect(paramRow).toBeVisible();
  const fanBadge = paramRow.locator('.fan');
  await expect(fanBadge).toBeVisible();
  await expect(fanBadge).toHaveText('×0');

  const inspRect = await page.locator('#region-inspector').evaluate((el) => el.getBoundingClientRect());
  const rowRect = await paramRow.evaluate((el) => el.getBoundingClientRect());
  const fanRect = await fanBadge.evaluate((el) => el.getBoundingClientRect());

  expect(fanRect.top).toBeGreaterThanOrEqual(rowRect.top - 2);
  expect(fanRect.bottom).toBeLessThanOrEqual(rowRect.bottom + 2);
  expect(fanRect.left).toBeGreaterThanOrEqual(inspRect.left);
  expect(fanRect.right).toBeLessThanOrEqual(inspRect.right);
  expect(fanRect.right).toBeLessThanOrEqual(1440);
});
