const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

const IRSA_SKIP_LAYER_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf512-irsa' },
  spec: {
    sources: [
      { provider: 'ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0' },
    ],
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {
        providerName: { type: 'string', required: true },
        saName: { type: 'string', required: false, default: 'app-sa' },
      },
    },
    resources: [
      {
        name: 'role',
        kind: 'Queue',
        provider: 'ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0',
        fields: {},
      },
      {
        name: 'service-account',
        kind: 'ServiceAccount',
        provider: 'k8s',
        fields: {
          'metadata.name': { from: 'params.saName' },
        },
        annotations: {
          'eks.amazonaws.com/role-arn': { from: 'resources.role.status.atProvider.arn' },
        },
      },
    ],
  },
};

test.describe('CF-512 — Selected skip-layer wire delete button remains unoccluded and clickable', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request, IRSA_SKIP_LAYER_DOC);
  });

  test('skip-layer wire delete button is unoccluded and clickable without force', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/');
    await expect(page.locator('.node')).toHaveCount(3);
    await expect(page.locator('svg.wires path.wire-path')).toHaveCount(2);
    await canvasSettled(page);

    // Locate the skip-layer wire ($saName -> service-account.metadata.name)
    const skipWireSelector = 'svg.wires path.wire-path[title*="saName"][title*="service-account.metadata.name"]';
    await expect(page.locator(skipWireSelector)).toHaveCount(1);

    // Click the visible segment of the skip-layer wire (between XApp and role)
    const hitPt = await page.evaluate((sel) => {
      const p = document.querySelector(sel);
      if (!p) return null;
      const ctm = p.getScreenCTM();
      const len = p.getTotalLength();
      if (!ctm || !len) return null;
      for (let i = 1; i < 40; i++) {
        const frac = i / 40;
        const q = p.getPointAtLength(len * frac).matrixTransform(ctm);
        const x = Math.round(q.x);
        const y = Math.round(q.y);
        const el = document.elementFromPoint(x, y);
        if (el === p || (el && el.classList && el.classList.contains('wire-hit') && el.getAttribute('data-wire-idx') === p.getAttribute('data-wire-idx'))) {
          return { x, y };
        }
      }
      return null;
    }, skipWireSelector);

    expect(hitPt).not.toBeNull();
    await page.mouse.click(hitPt.x, hitPt.y);

    await expect(page.locator('svg.wires path.wire-path.wire-selected')).toHaveCount(1);
    const delBtn = page.locator('svg.wires .wire-del-btn');
    await expect(delBtn).toBeVisible();

    // Verify the center of .wire-del-btn hit-tests to the delete button itself, not a card behind/in front of it
    const hitCheck = await delBtn.evaluate((btn) => {
      const r = btn.getBoundingClientRect();
      const cx = r.left + r.width / 2;
      const cy = r.top + r.height / 2;
      const topEl = document.elementFromPoint(cx, cy);
      return {
        cx,
        cy,
        rect: { left: r.left, right: r.right, top: r.top, bottom: r.bottom },
        hitsButton: !!(topEl && topEl.closest && topEl.closest('.wire-del-btn') === btn),
        topTag: topEl ? topEl.tagName + '.' + (topEl.className && typeof topEl.className === 'string' ? topEl.className : '') : null,
      };
    });

    expect(hitCheck.hitsButton).toBe(true);

    // Click the delete button directly (no { force: true }) and verify wire deletion
    await delBtn.locator('circle').click();
    await expect(page.locator('svg.wires path.wire-path')).toHaveCount(1);
    await expect(page.locator(skipWireSelector)).toHaveCount(0);
    await expect(page.locator('svg.wires .wire-del-btn')).toHaveCount(0);
  });

  test('skip-layer wire delete button sits clear of intermediate card and supports undo', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/');
    await expect(page.locator('.node')).toHaveCount(3);
    await expect(page.locator('svg.wires path.wire-path')).toHaveCount(2);
    await canvasSettled(page);

    const skipWireSelector = 'svg.wires path.wire-path[title*="saName"][title*="service-account.metadata.name"]';
    const hitPt = await page.evaluate((sel) => {
      const p = document.querySelector(sel);
      if (!p) return null;
      const ctm = p.getScreenCTM();
      const len = p.getTotalLength();
      if (!ctm || !len) return null;
      for (let i = 1; i < 40; i++) {
        const frac = i / 40;
        const q = p.getPointAtLength(len * frac).matrixTransform(ctm);
        const x = Math.round(q.x);
        const y = Math.round(q.y);
        const el = document.elementFromPoint(x, y);
        if (el === p || (el && el.classList && el.classList.contains('wire-hit') && el.getAttribute('data-wire-idx') === p.getAttribute('data-wire-idx'))) {
          return { x, y };
        }
      }
      return null;
    }, skipWireSelector);

    expect(hitPt).not.toBeNull();
    await page.mouse.click(hitPt.x, hitPt.y);

    const delBtn = page.locator('svg.wires .wire-del-btn');
    await expect(delBtn).toBeVisible();

    // Verify .wire-del-btn does not overlap any .node card (e.g. intermediate role card)
    const placement = await delBtn.evaluate((btn) => {
      const br = btn.getBoundingClientRect();
      const nodes = Array.from(document.querySelectorAll('.node')).map((n) => {
        const r = n.getBoundingClientRect();
        return { id: n.getAttribute('data-id'), left: r.left, right: r.right, top: r.top, bottom: r.bottom };
      });
      const overlapping = nodes.filter((n) =>
        br.left < n.right && n.left < br.right && br.top < n.bottom && n.top < br.bottom
      );
      return {
        btn: { left: br.left, right: br.right, top: br.top, bottom: br.bottom },
        overlapping,
      };
    });

    expect(placement.overlapping).toEqual([]);

    // Click to delete and undo
    await delBtn.locator('circle').click();
    await expect.poll(async () => await page.locator('svg.wires path.wire-path').count()).toBe(1);
    await page.keyboard.press('ControlOrMeta+z');
    await expect.poll(async () => await page.locator('svg.wires path.wire-path').count()).toBe(2);
    await expect(page.locator(skipWireSelector)).toHaveCount(1);
  });
});
