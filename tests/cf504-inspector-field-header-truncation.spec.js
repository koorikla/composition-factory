// tests/cf504-inspector-field-header-truncation.spec.js
// CF-504 (issue #464) — Inspector field headers truncate trailing paths to spec.template…, hiding container vs initContainers

const { test, expect } = require('@playwright/test');
const { resetDoc, dropKind, guardPageErrors } = require('./helpers');

guardPageErrors();

/**
 * Extract the text inside `rootEl` that is actually visible (i.e. not clipped
 * outside any `overflow: hidden` ancestor's bounding box).
 */
async function visibleHeaderText(locator) {
  return locator.evaluate((rootEl) => {
    const clipBoxes = [];
    for (let el = rootEl; el && el.nodeType === 1; el = el.parentElement) {
      const cs = getComputedStyle(el);
      if (cs.overflow === 'hidden' || cs.overflowX === 'hidden' || cs.overflowY === 'hidden') {
        clipBoxes.push(el.getBoundingClientRect());
      }
      if (el.id === 'insp') break;
    }

    const walker = document.createTreeWalker(rootEl, NodeFilter.SHOW_TEXT);
    let out = '';
    let node;
    while ((node = walker.nextNode())) {
      const txt = node.nodeValue || '';
      const parentEl = node.parentElement;
      if (!parentEl) continue;
      const pcs = getComputedStyle(parentEl);
      if (pcs.display === 'none' || pcs.visibility === 'hidden') continue;

      const range = document.createRange();
      for (let i = 0; i < txt.length; i++) {
        range.setStart(node, i);
        range.setEnd(node, i + 1);
        const r = range.getBoundingClientRect();
        if (r.width === 0 && r.height === 0) continue;
        // Consider character visible if its center lies within every clipping box
        const cx = r.left + r.width / 2;
        const cy = r.top + r.height / 2;
        const inside = clipBoxes.every(
          (cb) => cx >= cb.left - 0.5 && cx <= cb.right + 0.5 && cy >= cb.top - 0.5 && cy <= cb.bottom + 0.5
        );
        if (inside) out += txt[i];
      }
    }
    return out.replace(/\s+/g, ' ').trim();
  });
}

test.describe('CF-504 — Inspector field headers distinguish deep paths without hovering', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request);
  });

  test('Deployment envFrom[0].secretRef.name matches display distinguishing segments and leaf without hovering', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/');
    await dropKind(page, 'Deployment', 'apps/v1', 400, 300);

    await page.click('.node[data-id="deployment"] .node-h');
    await page.click('#vseg button[data-view="fields"]');

    const insp = page.locator('#insp');
    await expect(insp).toBeVisible();

    await page.fill('#insp-search', 'envFrom[0].secretRef.name');

    const rows = page.locator('#insp > .fld');
    await expect(rows).toHaveCount(3);

    const expected = [
      {
        path: 'spec.template.spec.containers[0].envFrom[0].secretRef.name',
        segment: 'containers[0]',
        leaf: 'secretRef.name',
      },
      {
        path: 'spec.template.spec.ephemeralContainers[0].envFrom[0].secretRef.name',
        segment: 'ephemeralContainers[0]',
        leaf: 'secretRef.name',
      },
      {
        path: 'spec.template.spec.initContainers[0].envFrom[0].secretRef.name',
        segment: 'initContainers[0]',
        leaf: 'secretRef.name',
      },
    ];

    const visibleHeaders = [];
    const inspBox = await page.locator('#region-inspector').boundingBox();
    expect(inspBox).not.toBeNull();
    const panelRight = inspBox.x + inspBox.width;

    for (const item of expected) {
      const row = insp.locator(`.fld:has(button[data-m="w"][data-path="${item.path}"])`);
      await expect(row).toHaveCount(1);
      await expect(row).toBeVisible();

      const headerName = row.locator('.fld-h .n');
      await expect(headerName).toBeVisible();

      const vis = await visibleHeaderText(headerName);
      visibleHeaders.push(vis);

      expect(vis, `Visible header for ${item.path} was "${vis}"`).toContain(item.segment);
      expect(vis, `Visible header for ${item.path} was "${vis}"`).toContain(item.leaf);

      // Mode controls must stay inside the inspector panel
      const modesBox = await row.locator('.modes').boundingBox();
      expect(modesBox).not.toBeNull();
      expect(modesBox.x + modesBox.width).toBeLessThanOrEqual(panelRight + 1);
    }

    // All three visible headers must be pairwise distinct without hovering
    expect(new Set(visibleHeaders).size).toBe(3);

    // No horizontal scroll on #insp
    const scrollInfo = await insp.evaluate((el) => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
    }));
    expect(scrollInfo.scrollWidth).toBeLessThanOrEqual(scrollInfo.clientWidth + 1);
  });

  test('narrow inspector (260px) keeps distinguishing segments and leaf visible without clipping mode controls', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 720 });
    await page.goto('/');
    await dropKind(page, 'Deployment', 'apps/v1', 400, 300);

    await page.click('.node[data-id="deployment"] .node-h');
    await page.click('#vseg button[data-view="fields"]');

    const handle = page.locator('#col-resize-r');
    const hb = await handle.boundingBox();
    await page.mouse.move(hb.x + hb.width / 2, hb.y + 200);
    await page.mouse.down();
    await page.mouse.move(hb.x + hb.width / 2 + 80, hb.y + 200, { steps: 5 });
    await page.mouse.up();

    const insp = page.locator('#insp');
    await page.fill('#insp-search', 'envFrom[0].secretRef.name');

    const rows = page.locator('#insp > .fld');
    await expect(rows).toHaveCount(3);

    const expected = [
      { path: 'spec.template.spec.containers[0].envFrom[0].secretRef.name', segment: 'containers[0]', leaf: 'secretRef.name' },
      { path: 'spec.template.spec.ephemeralContainers[0].envFrom[0].secretRef.name', segment: 'ephemeralContainers[0]', leaf: 'secretRef.name' },
      { path: 'spec.template.spec.initContainers[0].envFrom[0].secretRef.name', segment: 'initContainers[0]', leaf: 'secretRef.name' },
    ];

    const inspBox = await page.locator('#region-inspector').boundingBox();
    const panelRight = inspBox.x + inspBox.width;
    const visibleHeaders = [];

    for (const item of expected) {
      const row = insp.locator(`.fld:has(button[data-m="w"][data-path="${item.path}"])`);
      const vis = await visibleHeaderText(row.locator('.fld-h .n'));
      visibleHeaders.push(vis);
      expect(vis, `Visible header (narrow) for ${item.path} was "${vis}"`).toContain(item.segment);
      expect(vis, `Visible header (narrow) for ${item.path} was "${vis}"`).toContain(item.leaf);

      const modesBox = await row.locator('.modes').boundingBox();
      expect(modesBox.x + modesBox.width).toBeLessThanOrEqual(panelRight + 1);
    }

    expect(new Set(visibleHeaders).size).toBe(3);

    const scrollInfo = await insp.evaluate((el) => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
    }));
    expect(scrollInfo.scrollWidth).toBeLessThanOrEqual(scrollInfo.clientWidth + 1);
  });
});
