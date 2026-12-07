// tests/cf507-long-node-header-overflow.spec.js
// CF-507 (issue #468) — Long resource kinds/names overflow .node-h, pushing Duplicate/Remove buttons past card's right border.

const { test, expect } = require('@playwright/test');
const { resetDoc, dropKind, canvasSettled, guardPageErrors } = require('./helpers');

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
        providerName: { type: 'string', required: true },
      },
    },
    resources: [],
  },
};

test.describe('CF-507 — Long node header stays within card bounds with single-line ellipsis', () => {
  test('BucketServerSideEncryptionConfiguration card keeps .sw, .k, .nm, and Duplicate/Remove buttons inside 340px card with single-line ellipsis', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await resetDoc(request, BLANK_BLUEPRINT);
    const addRes = await request.post('/api/providers', {
      data: { ref: 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0' },
    });
    expect(addRes.ok()).toBe(true);

    await page.goto('/');
    const overlay = page.locator('#examplesOverlay');
    await expect(overlay).toBeVisible({ timeout: 5000 });
    await page.click('#examplesCloseBtn');
    await expect(overlay).toBeHidden();
    await canvasSettled(page);

    await dropKind(page, 'BucketServerSideEncryptionConfiguration', 's3.aws.m.upbound.io', 360, 200);

    const card = page.locator('.node[data-id="bucket-server-side-encryption-configuration"]');
    await expect(card).toBeVisible();
    await card.locator('.node-h').click();
    await expect(card).toHaveClass(/sel/);
    await canvasSettled(page);

    const dupBtn = card.locator('button[data-act="duplicate"]');
    const delBtn = card.locator('button[data-act="delete"]');
    await expect(dupBtn).toBeVisible();
    await expect(delBtn).toBeVisible();

    const metrics = await card.evaluate((node) => {
      const hdr = node.querySelector('.node-h');
      const sw = hdr.querySelector('.sw');
      const k = hdr.querySelector('.k');
      const nm = hdr.querySelector('.nm');
      const dup = hdr.querySelector('button[data-act="duplicate"]');
      const del = hdr.querySelector('button[data-act="delete"]');
      const kStyle = getComputedStyle(k);
      const nmStyle = getComputedStyle(nm);
      const hdrStyle = getComputedStyle(hdr);
      return {
        cardRect: node.getBoundingClientRect().toJSON(),
        hdrRect: hdr.getBoundingClientRect().toJSON(),
        hdrScrollWidth: hdr.scrollWidth,
        hdrClientWidth: hdr.clientWidth,
        hdrOverflow: hdrStyle.overflow,
        hdrOverflowX: hdrStyle.overflowX,
        swRect: sw.getBoundingClientRect().toJSON(),
        kRect: k.getBoundingClientRect().toJSON(),
        nmRect: nm.getBoundingClientRect().toJSON(),
        dupRect: dup.getBoundingClientRect().toJSON(),
        delRect: del.getBoundingClientRect().toJSON(),
        kStyle: {
          whiteSpace: kStyle.whiteSpace,
          overflow: kStyle.overflow,
          overflowX: kStyle.overflowX,
          textOverflow: kStyle.textOverflow,
          minWidth: kStyle.minWidth,
        },
        nmStyle: {
          whiteSpace: nmStyle.whiteSpace,
          overflow: nmStyle.overflow,
          overflowX: nmStyle.overflowX,
          textOverflow: nmStyle.textOverflow,
          minWidth: nmStyle.minWidth,
        },
      };
    });

    // Card respects max-width: 340px
    expect(metrics.cardRect.width).toBeLessThanOrEqual(340.5);

    // Header must not overflow horizontally
    expect(metrics.hdrScrollWidth).toBeLessThanOrEqual(metrics.hdrClientWidth + 1);

    // Single-line header & single-line ellipsis truncation on .k and .nm
    expect(metrics.hdrRect.height).toBeLessThanOrEqual(40);
    expect(metrics.kRect.height).toBeLessThanOrEqual(22);
    expect(metrics.nmRect.height).toBeLessThanOrEqual(22);
    expect(metrics.kStyle.whiteSpace).toBe('nowrap');
    expect(metrics.kStyle.textOverflow).toBe('ellipsis');
    expect(metrics.nmStyle.whiteSpace).toBe('nowrap');
    expect(metrics.nmStyle.textOverflow).toBe('ellipsis');

    // All header elements (.sw, .k, .nm, Duplicate, Remove) stay inside card bounds
    for (const [label, rect] of [
      ['sw', metrics.swRect],
      ['k', metrics.kRect],
      ['nm', metrics.nmRect],
      ['duplicate', metrics.dupRect],
      ['delete', metrics.delRect],
    ]) {
      expect(rect.left, `${label}.left`).toBeGreaterThanOrEqual(metrics.cardRect.left - 0.5);
      expect(rect.right, `${label}.right`).toBeLessThanOrEqual(metrics.cardRect.right + 0.5);
      expect(rect.top, `${label}.top`).toBeGreaterThanOrEqual(metrics.hdrRect.top - 0.5);
      expect(rect.bottom, `${label}.bottom`).toBeLessThanOrEqual(metrics.hdrRect.bottom + 0.5);
    }

    // Action buttons keep their full unshrunk size and remain clickable
    expect(metrics.dupRect.width).toBeGreaterThanOrEqual(22);
    expect(metrics.delRect.width).toBeGreaterThanOrEqual(22);

    // Clicking Duplicate and Remove works via mouse
    await dupBtn.click();
    const dupCard = page.locator('.node[data-id="bucket-server-side-encryption-configuration-2"]');
    await expect(dupCard).toBeVisible();

    await dupCard.locator('.node-h').click();
    page.once('dialog', (d) => d.accept());
    await dupCard.locator('button[data-act="delete"]').click();
    await expect(dupCard).toHaveCount(0);
  });

  test('short kind with very long resource name and long kind with short resource name both stay inside card bounds', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    const doc = {
      ...BLANK_BLUEPRINT,
      spec: {
        ...BLANK_BLUEPRINT.spec,
        sources: [{ provider: 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0' }],
        resources: [
          {
            name: 'very-long-kebab-cased-bucket-resource-name-that-overflows-card-header',
            kind: 'Bucket',
            provider: 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0',
            fields: {},
          },
          {
            name: 'sse',
            kind: 'BucketServerSideEncryptionConfiguration',
            provider: 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0',
            fields: {},
          },
        ],
      },
    };
    await resetDoc(request, doc);
    await page.goto('/');
    await canvasSettled(page);

    for (const id of ['very-long-kebab-cased-bucket-resource-name-that-overflows-card-header', 'sse']) {
      const card = page.locator(`.node[data-id="${id}"]`);
      await expect(card).toBeVisible();
      await card.locator('.node-h').click();
      await expect(card).toHaveClass(/sel/);

      const m = await card.evaluate((node) => {
        const hdr = node.querySelector('.node-h');
        const k = hdr.querySelector('.k');
        const nm = hdr.querySelector('.nm');
        const dup = hdr.querySelector('button[data-act="duplicate"]');
        const del = hdr.querySelector('button[data-act="delete"]');
        return {
          cardRect: node.getBoundingClientRect().toJSON(),
          hdrScrollWidth: hdr.scrollWidth,
          hdrClientWidth: hdr.clientWidth,
          hdrRect: hdr.getBoundingClientRect().toJSON(),
          kRect: k.getBoundingClientRect().toJSON(),
          nmRect: nm.getBoundingClientRect().toJSON(),
          dupRect: dup.getBoundingClientRect().toJSON(),
          delRect: del.getBoundingClientRect().toJSON(),
        };
      });

      expect(m.cardRect.width).toBeLessThanOrEqual(340.5);
      expect(m.hdrScrollWidth).toBeLessThanOrEqual(m.hdrClientWidth + 1);
      expect(m.hdrRect.height).toBeLessThanOrEqual(40);
      expect(m.dupRect.right).toBeLessThanOrEqual(m.cardRect.right + 0.5);
      expect(m.delRect.right).toBeLessThanOrEqual(m.cardRect.right + 0.5);
      expect(m.dupRect.width).toBeGreaterThanOrEqual(22);
      expect(m.delRect.width).toBeGreaterThanOrEqual(22);
    }
  });
});
