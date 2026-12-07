const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, ENGINE } = require('./helpers');
const pristine = require('./fixtures/pristine-doc.json');

guardPageErrors();

test.describe('CF-520 — Optional param wired to writeConnectionSecretToRef.name is not marked REQ or warned', () => {
  test('repro: optional param wired solo to envelope.writeConnectionSecretToRef.name renders no .rq badge and no .wire-warn', async ({ page, request }) => {
    const doc = JSON.parse(JSON.stringify(pristine));
    doc.spec.xrd.parameters.secretName = { type: 'string', required: false };
    const wq = doc.spec.resources.find((r) => r.name === 'work-queue');
    wq.envelope = {
      'writeConnectionSecretToRef.name': { from: 'params.secretName' },
    };
    await resetDoc(request, doc);

    // Engine emits a guarded writeConnectionSecretToRef block with zero warnings.
    const genRes = await request.post(ENGINE + '/api/generate', { data: { write: false } });
    expect(genRes.ok()).toBe(true);
    const genData = await genRes.json();
    expect(genData.warnings).toEqual([]);
    const compFile = genData.outputs.find((o) => o.path.includes('compositions/'));
    expect(compFile).toBeDefined();
    expect(compFile.body).toContain('{{- if hasKey $spec "secretName" }}');
    expect(compFile.body).toContain('writeConnectionSecretToRef:');

    await page.goto('/');
    await page.click('.node[data-id="work-queue"] .node-h');
    await page.click('#vseg button[data-view="fields"]');

    const row = page.locator('#insp .insp-sec .fld').filter({ hasText: 'writeConnectionSecretToRef.name' });
    await expect(row).toHaveCount(1);
    await expect(row.locator('.bound .src')).toHaveText('params.secretName');

    await expect(row.locator('.rq')).toHaveCount(0);
    await expect(row.locator('.wire-warn')).toHaveCount(0);

    // Switching back to wire select mode while bound to optional param must not show req hints or warning.
    await row.locator('button[data-m="w"]').click();
    const sel = row.locator('select[data-env-wire="writeConnectionSecretToRef.name"]');
    await expect(sel).toBeVisible();
    await expect(sel).not.toHaveAttribute('data-fld-req', 'true');
    await expect(sel.locator('option[value="params.secretName"]')).not.toContainText('optional → req');
    await expect(row.locator('.wire-warn')).toHaveCount(0);
  });

  test('wiring optional param via Inspector Wire select on unset writeConnectionSecretToRef.name shows no warning', async ({ page, request }) => {
    const doc = JSON.parse(JSON.stringify(pristine));
    doc.spec.xrd.parameters.secretName = { type: 'string', required: false };
    await resetDoc(request, doc);

    await page.goto('/');
    await page.click('.node[data-id="work-queue"] .node-h');
    await page.click('#vseg button[data-view="fields"]');

    const row = page.locator('#insp .insp-sec .fld').filter({ hasText: 'writeConnectionSecretToRef.name' });
    await expect(row).toHaveCount(1);
    await expect(row.locator('.rq')).toHaveCount(0);

    await row.locator('button[data-m="w"]').click();
    const sel = row.locator('select[data-env-wire="writeConnectionSecretToRef.name"]');
    await expect(sel).toBeVisible();
    await expect(sel).not.toHaveAttribute('data-fld-req', 'true');
    await expect(sel.locator('option[value="params.secretName"]')).not.toContainText('optional → req');

    await sel.selectOption('params.secretName');

    await expect.poll(async () => {
      const cur = await (await request.get(ENGINE + '/api/blueprint')).json();
      const res = cur.spec.resources.find((r) => r.name === 'work-queue');
      return res && res.envelope && res.envelope['writeConnectionSecretToRef.name']
        ? res.envelope['writeConnectionSecretToRef.name'].from
        : null;
    }).toBe('params.secretName');

    await expect(row.locator('.bound .src')).toHaveText('params.secretName');
    await expect(row.locator('.rq')).toHaveCount(0);
    await expect(row.locator('.wire-warn')).toHaveCount(0);
  });

  test('control: an optional envelope object child with an active sibling still marks REQ and warns on optional wire', async ({ page, request }) => {
    const doc = JSON.parse(JSON.stringify(pristine));
    doc.spec.xrd.parameters.pcrName = { type: 'string', required: false };
    const wq = doc.spec.resources.find((r) => r.name === 'work-queue');
    wq.envelope = {
      'providerConfigRef.kind': { value: 'ClusterProviderConfig' },
      'providerConfigRef.name': { from: 'params.pcrName' },
    };
    await resetDoc(request, doc);

    await page.goto('/');
    await page.click('.node[data-id="work-queue"] .node-h');
    await page.click('#vseg button[data-view="fields"]');

    const row = page.locator('#insp .insp-sec .fld').filter({ hasText: 'providerConfigRef.name' });
    await expect(row).toHaveCount(1);
    await expect(row.locator('.rq')).toHaveCount(1);
    await expect(row.locator('.wire-warn')).toHaveCount(1);
    await expect(row.locator('.wire-warn')).toContainText('optional param into required field');
  });
});
