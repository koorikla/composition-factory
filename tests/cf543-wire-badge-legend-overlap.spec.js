// tests/cf543-wire-badge-legend-overlap.spec.js
// CF-543 (issue #534) — Selected wire badge (#wire-badge) overlaps bottom-left canvas legend (.legend).

const { test, expect } = require('@playwright/test');
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, clickWire } = require('./helpers');

guardPageErrors();

function rectsOverlap(a, b) {
  return a.left < b.right && a.right > b.left && a.top < b.bottom && a.bottom > b.top;
}

async function selectWireByTitle(page, titleText) {
  const idx = await page.evaluate((t) => {
    const paths = [...document.querySelectorAll('svg.wires path.wire-path')];
    return paths.findIndex((p) => (p.getAttribute('title') || '') === t);
  }, titleText);
  expect(idx, `wire "${titleText}" not found`).toBeGreaterThanOrEqual(0);
  await clickWire(page, idx);
}

test.describe('CF-543 — Wire badge does not overlap canvas legend', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request);
    const loadRes = await request.post(ENGINE + '/api/examples/irsa/load');
    expect(loadRes.ok()).toBeTruthy();
  });

  test('selecting wire-status on irsa at 1280x720 does not overlap .legend or #zoom-bar and stays untruncated', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.goto('/');

    const overlay = page.locator('#examplesOverlay');
    if (await overlay.isVisible().catch(() => false)) {
      await page.click('#examplesCloseBtn');
      await expect(overlay).toBeHidden();
    }
    await canvasSettled(page);

    const expectedBinding = 'role.status.atProvider.id \u2192 role-policy.role';
    await selectWireByTitle(page, expectedBinding);

    const badge = page.locator('#wire-badge');
    const legend = page.locator('.legend');
    const zoomBar = page.locator('#zoom-bar');
    await expect(badge).toBeVisible();
    await expect(legend).toBeVisible();
    await expect(badge).toHaveText(expectedBinding);

    const metrics = await page.evaluate(() => {
      const cw = document.getElementById('cw').getBoundingClientRect().toJSON();
      const badgeEl = document.getElementById('wire-badge');
      const legendEl = document.querySelector('.legend');
      const zoomEl = document.getElementById('zoom-bar');
      return {
        cw,
        badge: badgeEl.getBoundingClientRect().toJSON(),
        badgeOverflow: {
          scrollWidth: badgeEl.scrollWidth,
          clientWidth: badgeEl.clientWidth,
          scrollHeight: badgeEl.scrollHeight,
          clientHeight: badgeEl.clientHeight,
        },
        legend: legendEl.getBoundingClientRect().toJSON(),
        zoom: zoomEl ? zoomEl.getBoundingClientRect().toJSON() : null,
      };
    });

    expect(rectsOverlap(metrics.badge, metrics.legend),
      `#wire-badge ${JSON.stringify(metrics.badge)} overlaps .legend ${JSON.stringify(metrics.legend)}`
    ).toBe(false);

    if (metrics.zoom) {
      expect(rectsOverlap(metrics.badge, metrics.zoom),
        `#wire-badge ${JSON.stringify(metrics.badge)} overlaps #zoom-bar ${JSON.stringify(metrics.zoom)}`
      ).toBe(false);
    }

    expect(metrics.badge.left).toBeGreaterThanOrEqual(metrics.cw.left);
    expect(metrics.badge.right).toBeLessThanOrEqual(metrics.cw.right);
    expect(metrics.badge.top).toBeGreaterThanOrEqual(metrics.cw.top);
    expect(metrics.badge.bottom).toBeLessThanOrEqual(metrics.cw.bottom);
    expect(metrics.badgeOverflow.scrollWidth).toBeLessThanOrEqual(metrics.badgeOverflow.clientWidth);
    expect(metrics.badgeOverflow.scrollHeight).toBeLessThanOrEqual(metrics.badgeOverflow.clientHeight);
  });

  test('long status wire binding at narrow desktop width (960x720) wraps cleanly without overlapping .legend', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.goto('/');

    const overlay = page.locator('#examplesOverlay');
    if (await overlay.isVisible().catch(() => false)) {
      await page.click('#examplesCloseBtn');
      await expect(overlay).toBeHidden();
    }
    await canvasSettled(page);

    const longBinding = 'role.status.atProvider.arn \u2192 sa.annotations.eks.amazonaws.com/role-arn';
    await selectWireByTitle(page, longBinding);

    await page.setViewportSize({ width: 960, height: 720 });
    await canvasSettled(page);

    const badge = page.locator('#wire-badge');
    const legend = page.locator('.legend');
    await expect(badge).toBeVisible();
    await expect(legend).toBeVisible();
    await expect(badge).toHaveText(longBinding);

    const metrics = await page.evaluate(() => {
      const cw = document.getElementById('cw').getBoundingClientRect().toJSON();
      const badgeEl = document.getElementById('wire-badge');
      const legendEl = document.querySelector('.legend');
      const zoomEl = document.getElementById('zoom-bar');
      return {
        cw,
        badge: badgeEl.getBoundingClientRect().toJSON(),
        badgeOverflow: {
          scrollWidth: badgeEl.scrollWidth,
          clientWidth: badgeEl.clientWidth,
          scrollHeight: badgeEl.scrollHeight,
          clientHeight: badgeEl.clientHeight,
        },
        legend: legendEl.getBoundingClientRect().toJSON(),
        zoom: zoomEl ? zoomEl.getBoundingClientRect().toJSON() : null,
      };
    });

    expect(rectsOverlap(metrics.badge, metrics.legend),
      `#wire-badge ${JSON.stringify(metrics.badge)} overlaps .legend ${JSON.stringify(metrics.legend)}`
    ).toBe(false);

    if (metrics.zoom) {
      expect(rectsOverlap(metrics.badge, metrics.zoom),
        `#wire-badge ${JSON.stringify(metrics.badge)} overlaps #zoom-bar ${JSON.stringify(metrics.zoom)}`
      ).toBe(false);
    }

    expect(metrics.badge.left).toBeGreaterThanOrEqual(metrics.cw.left);
    expect(metrics.badge.right).toBeLessThanOrEqual(metrics.cw.right);
    expect(metrics.badge.top).toBeGreaterThanOrEqual(metrics.cw.top);
    expect(metrics.badge.bottom).toBeLessThanOrEqual(metrics.cw.bottom);
    expect(metrics.badgeOverflow.scrollWidth).toBeLessThanOrEqual(metrics.badgeOverflow.clientWidth);
    expect(metrics.badgeOverflow.scrollHeight).toBeLessThanOrEqual(metrics.badgeOverflow.clientHeight);
  });
});
