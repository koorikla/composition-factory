// tests/cf515-canvas-fan-badge.spec.js
// CF-515 (issue #479) — Canvas XRD/Env card fan-out badge (.port .fan) must stay
// clear of .port .ty and inside card bounds while keeping .d.out interactive.

const { test, expect } = require('@playwright/test');
const { resetDoc, canvasSettled, guardPageErrors } = require('./helpers');

guardPageErrors();

const LONG_PARAM = 'veryLongDatabaseParameterNameForTruncationCheck';

const FAN_BLUEPRINT = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf515-fan-badge' },
  spec: {
    sources: [],
    xrd: {
      group: 'platform.example.org',
      kind: 'XPostgresInstance',
      plural: 'xpostgresinstances',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {
        dbName: { type: 'string', required: true },
        [LONG_PARAM]: { type: 'integer', default: '5432' },
      },
    },
    environment: {
      sharedEnvRegion: { type: 'string', default: 'eu-north-1' },
    },
    resources: [
      {
        name: 'cm-a',
        kind: 'ConfigMap',
        provider: 'k8s',
        fields: {
          'data[DB_NAME]': { from: 'params.dbName' },
          'data[DB_PORT]': { from: `params.${LONG_PARAM}` },
          'data[ENV_REGION]': { from: 'env.sharedEnvRegion' },
        },
      },
      {
        name: 'cm-b',
        kind: 'ConfigMap',
        provider: 'k8s',
        fields: {
          'data[DB_NAME]': { from: 'params.dbName' },
          'data[DB_PORT]': { from: `params.${LONG_PARAM}` },
          'data[ENV_REGION]': { from: 'env.sharedEnvRegion' },
        },
      },
    ],
  },
};

async function measurePortGeometry(card, path) {
  return card.locator(`.port[data-path="${path}"]`).evaluate((port) => {
    const cardEl = port.closest('.node');
    const nm = port.querySelector('.nm');
    const ty = port.querySelector('.ty');
    const fan = port.querySelector('.fan');
    const dot = port.querySelector('.d.out');

    const cardRect = cardEl.getBoundingClientRect();
    const portRect = port.getBoundingClientRect();
    const nmRect = nm.getBoundingClientRect();
    const tyRect = ty.getBoundingClientRect();
    const fanRect = fan.getBoundingClientRect();
    const dotRect = dot.getBoundingClientRect();

    const dotCx = dotRect.left + dotRect.width / 2;
    const dotCy = dotRect.top + dotRect.height / 2;
    const hitAtDot = document.elementFromPoint(dotCx, dotCy);

    return {
      cardRect: cardRect.toJSON(),
      portRect: portRect.toJSON(),
      nmRect: nmRect.toJSON(),
      tyRect: tyRect.toJSON(),
      fanRect: fanRect.toJSON(),
      dotRect: dotRect.toJSON(),
      fanText: fan.textContent,
      hitIsDot: hitAtDot === dot || (hitAtDot !== null && dot.contains(hitAtDot)),
      hitClass: hitAtDot ? hitAtDot.className : null,
    };
  });
}

test.describe('CF-515 — Canvas XRD/Env fan-out badge (.port .fan) layout and dot interactivity', () => {
  test('XRD and EnvironmentConfig .port .fan badges clear .port .ty, stay inside card bounds, and keep .d.out interactive', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await resetDoc(page, FAN_BLUEPRINT);

    const xrdCard = page.locator('.node[data-id="xrd"]');
    const envCard = page.locator('.node[data-id="environment"]');
    await expect(xrdCard).toBeVisible();
    await expect(envCard).toBeVisible();

    for (const [card, path, label] of [
      [xrdCard, 'dbName', 'XRD dbName (string)'],
      [xrdCard, LONG_PARAM, `XRD ${LONG_PARAM} (integer)`],
      [envCard, 'sharedEnvRegion', 'Env sharedEnvRegion (string)'],
    ]) {
      const port = card.locator(`.port[data-path="${path}"]`);
      await expect(port.locator('.fan')).toBeVisible();
      await expect(port.locator('.fan')).toHaveText('×2');

      const g = await measurePortGeometry(card, path);

      // .fan must be visually clear of .ty (no horizontal overlap)
      expect(g.fanRect.left, `${label}: .fan left must be right of .ty right`).toBeGreaterThanOrEqual(g.tyRect.right + 1);

      // .nm must not overlap .ty (even when parameter name is long)
      expect(g.tyRect.left, `${label}: .ty left must be right of .nm right`).toBeGreaterThanOrEqual(g.nmRect.right);

      // .fan must stay inside the card's border and its port row
      expect(g.fanRect.left, `${label}: .fan inside card left`).toBeGreaterThanOrEqual(g.cardRect.left);
      expect(g.fanRect.right, `${label}: .fan inside card right`).toBeLessThanOrEqual(g.cardRect.right);
      expect(g.fanRect.top, `${label}: .fan inside port top`).toBeGreaterThanOrEqual(g.portRect.top - 2);
      expect(g.fanRect.bottom, `${label}: .fan inside port bottom`).toBeLessThanOrEqual(g.portRect.bottom + 2);

      // .fan must stay clear of .d.out and leave .d.out as the top hit target
      expect(g.fanRect.right, `${label}: .fan left of .d.out`).toBeLessThanOrEqual(g.dotRect.left);
      expect(g.hitIsDot, `${label}: elementFromPoint at .d.out center hit ${g.hitClass}`).toBe(true);
    }

    // Verify dragging from the fanned-out XRD .d.out dot opens the wire field picker
    const xrdDot = xrdCard.locator('.port[data-path="dbName"] .d.out');
    const targetNode = page.locator('.node[data-id="cm-a"] .node-h');
    await expect(targetNode).toBeVisible();

    const xrdDotBox = await xrdDot.boundingBox();
    const targetBox = await targetNode.boundingBox();
    await page.mouse.move(xrdDotBox.x + xrdDotBox.width / 2, xrdDotBox.y + xrdDotBox.height / 2);
    await page.mouse.down();
    await page.mouse.move(targetBox.x + targetBox.width / 2, targetBox.y + targetBox.height / 2, { steps: 5 });
    await page.mouse.up();

    const picker = page.locator('#wire-picker');
    await expect(picker).toBeVisible({ timeout: 3000 });
    await page.keyboard.press('Escape');
    await expect(picker).toBeHidden();

    // Verify dragging from the fanned-out EnvironmentConfig .d.out dot also opens the wire field picker
    await canvasSettled(page);
    const envDot = envCard.locator('.port[data-path="sharedEnvRegion"] .d.out');
    const envDotBox = await envDot.boundingBox();
    const targetBox2 = await targetNode.boundingBox();
    await page.mouse.move(envDotBox.x + envDotBox.width / 2, envDotBox.y + envDotBox.height / 2);
    await page.mouse.down();
    await page.mouse.move(targetBox2.x + targetBox2.width / 2, targetBox2.y + targetBox2.height / 2, { steps: 5 });
    await page.mouse.up();

    await expect(picker).toBeVisible({ timeout: 3000 });
    await page.keyboard.press('Escape');
    await expect(picker).toBeHidden();
  });
});
