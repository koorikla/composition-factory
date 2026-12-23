const { test, expect } = require('@playwright/test');
const { resetDoc, ENGINE, dropKind, guardPageErrors, canvasSettled } = require('./helpers');

guardPageErrors();

const S3_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0';
const CONTAINER_NAME = 'spec.template.spec.containers[0].name';

function bucketDoc(parameters = {}) {
  return {
    apiVersion: 'factory.crossplane.io/v1alpha1',
    kind: 'Blueprint',
    metadata: { name: 'cf579-bucket' },
    spec: {
      sources: [{ provider: S3_PROVIDER }],
      xrd: {
        group: 'platform.example.org',
        kind: 'XBucket',
        plural: 'xbuckets',
        version: 'v1alpha1',
        scope: 'Namespaced',
        parameters: Object.assign({
          providerName: { type: 'string', required: true },
        }, parameters),
      },
      resources: [
        {
          name: 'bucket',
          kind: 'Bucket',
          provider: S3_PROVIDER,
          fields: {},
        },
      ],
    },
  };
}

test.describe('CF-579 — ESSENTIALS wire passes effective requiredness and surfaces optional-to-required warning', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request);
  });

  test('ESSENTIALS Wire on required Bucket.region defaults new parameter req checkbox to checked and creates required param', async ({ page, request }) => {
    await resetDoc(request, bucketDoc());
    await page.goto('/');
    await canvasSettled(page);
    await page.click('.node[data-id="bucket"] .node-h');

    const essRow = page.locator('#insp .essentials [data-ess-row="region"]');
    await expect(essRow).toBeVisible();
    await essRow.locator('button[data-m="w"]').click();

    const wireSel = essRow.locator('select[data-wire="region"]');
    await expect(wireSel).toHaveAttribute('data-fld-req', 'true');
    await wireSel.selectOption('__new__');

    const reqChk = essRow.locator('input[type="checkbox"][data-npreq="region"]');
    await expect(reqChk).toBeChecked();

    await essRow.locator('[data-npname="region"]').fill('bucketRegion');
    await essRow.locator('[data-npok="region"]').click();

    await expect.poll(async () => {
      const doc = await (await request.get(ENGINE + '/api/blueprint')).json();
      const p = doc.spec.xrd.parameters.bucketRegion;
      const r = doc.spec.resources.find(x => x.name === 'bucket');
      return {
        exists: !!p,
        required: p && p.required,
        from: r && r.fields && r.fields.region && r.fields.region.from,
      };
    }).toEqual({ exists: true, required: true, from: 'params.bucketRegion' });

    await expect(essRow.locator('.bound')).toContainText('params.bucketRegion');
    await expect(essRow.locator('.wire-warn')).toHaveCount(0);
  });

  test('ESSENTIALS Wire on effectively required Deployment container name defaults req checked and warns when wired to optional param', async ({ page, request }) => {
    await page.goto('/');
    await dropKind(page, 'Deployment', 'apps/v1', 400, 300);
    await page.click('.node[data-id="deployment"] .node-h');

    const essRow = page.locator(`#insp .essentials [data-ess-row="${CONTAINER_NAME}"]`);
    await expect(essRow).toBeVisible();
    await essRow.locator('button[data-m="w"]').click();

    const wireSel = essRow.locator(`select[data-wire="${CONTAINER_NAME}"]`);
    await expect(wireSel).toHaveAttribute('data-fld-req', 'true');
    await wireSel.selectOption('__new__');

    const reqChk = essRow.locator(`input[type="checkbox"][data-npreq="${CONTAINER_NAME}"]`);
    await expect(reqChk).toBeChecked();

    // Explicitly uncheck req to wire an optional param into this required field
    await reqChk.uncheck();
    await essRow.locator(`[data-npname="${CONTAINER_NAME}"]`).fill('optContainerName');
    await essRow.locator(`[data-npok="${CONTAINER_NAME}"]`).click();

    await expect.poll(async () => {
      const doc = await (await request.get(ENGINE + '/api/blueprint')).json();
      const p = doc.spec.xrd.parameters.optContainerName;
      const r = doc.spec.resources.find(x => x.name === 'deployment');
      return {
        required: p && p.required,
        from: r && r.fields && r.fields[CONTAINER_NAME] && r.fields[CONTAINER_NAME].from,
      };
    }).toEqual({ required: false, from: 'params.optContainerName' });

    await expect(essRow.locator('.bound')).toContainText('params.optContainerName');
    await expect(essRow.locator('.wire-warn')).toHaveCount(1);
    await expect(essRow.locator('.wire-warn')).toContainText('optional param into required field');

    // Re-entering Wire mode while bound to optional param keeps the warning and option annotation
    await essRow.locator('button[data-m="w"]').click();
    await expect(wireSel.locator('option[value="params.optContainerName"]')).toContainText('optional → req');
    await expect(essRow.locator('.wire-warn')).toHaveCount(1);
    await expect(essRow.locator('.wire-warn')).toContainText('optional param into required field');
  });

  test('ESSENTIALS Wire on optional Deployment.spec.replicas keeps req checkbox unchecked and emits no warning', async ({ page, request }) => {
    await page.goto('/');
    await dropKind(page, 'Deployment', 'apps/v1', 400, 300);
    await page.click('.node[data-id="deployment"] .node-h');

    const essRow = page.locator('#insp .essentials [data-ess-row="spec.replicas"]');
    await expect(essRow).toBeVisible();
    await essRow.locator('button[data-m="w"]').click();

    const wireSel = essRow.locator('select[data-wire="spec.replicas"]');
    await expect(wireSel).not.toHaveAttribute('data-fld-req', 'true');
    await wireSel.selectOption('__new__');

    const reqChk = essRow.locator('input[type="checkbox"][data-npreq="spec.replicas"]');
    await expect(reqChk).not.toBeChecked();

    await essRow.locator('[data-npname="spec.replicas"]').fill('replicas');
    await essRow.locator('[data-npok="spec.replicas"]').click();

    await expect.poll(async () => {
      const doc = await (await request.get(ENGINE + '/api/blueprint')).json();
      const p = doc.spec.xrd.parameters.replicas;
      return p && p.required;
    }).toBe(false);

    await expect(essRow.locator('.wire-warn')).toHaveCount(0);
  });

  test('ESSENTIALS Wire dropdown on required Bucket.region annotates optional param and warns on selection', async ({ page, request }) => {
    await resetDoc(request, bucketDoc({
      optRegion: { type: 'string', required: false },
    }));
    await page.goto('/');
    await canvasSettled(page);
    await page.click('.node[data-id="bucket"] .node-h');

    const essRow = page.locator('#insp .essentials [data-ess-row="region"]');
    await essRow.locator('button[data-m="w"]').click();

    const wireSel = essRow.locator('select[data-wire="region"]');
    await expect(wireSel.locator('option[value="params.optRegion"]')).toContainText('optional → req');
    await wireSel.selectOption('params.optRegion');

    await expect(essRow.locator('.bound')).toContainText('params.optRegion');
    await expect(essRow.locator('.wire-warn')).toHaveCount(1);
    await expect(essRow.locator('.wire-warn')).toContainText('optional param into required field');
  });
});
