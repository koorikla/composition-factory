const { test, expect } = require('@playwright/test');
const { resetDoc, guardPageErrors, ENGINE } = require('./helpers');

test.describe('CF-530 — Envelope XR name ($xr) wire is structured and portable across engines', () => {
  guardPageErrors();

  test.beforeEach(async ({ request }) => {
    await resetDoc(request);
    // Strip go-templating-only conventions/templates/raw fields so we can switch engines freely.
    const clean = await (await request.get(ENGINE + '/api/blueprint')).json();
    delete clean.spec.conventions;
    delete clean.spec.templates;
    for (const r of clean.spec.resources || []) {
      for (const [k, f] of Object.entries(r.fields || {})) {
        if (f && f.raw) r.fields[k] = { value: 'dlq' };
      }
    }
    const put = await request.put(ENGINE + '/api/blueprint', { data: clean });
    expect(put.ok()).toBeTruthy();
  });

  test('wiring writeConnectionSecretToRef.name to XR name ($xr) avoids raw-template warnbar and emits cleanly in go-templating, kcl, and python', async ({ page, request }) => {
    await page.goto('/');

    // Select work-queue resource card and open all fields
    await page.click('.node[data-id="work-queue"] .node-h');
    await page.click('#fseg button[data-f="all"]');

    const row = page.locator('#insp .fld', { hasText: 'writeConnectionSecretToRef.name' }).first();
    await expect(row).toBeVisible();

    // Switch to wire mode and select XR name ($xr)
    await row.locator('button[data-m="w"]').click();
    const wireSelect = page.locator('#insp select[data-env-wire="writeConnectionSecretToRef.name"]');
    await expect(wireSelect).toBeVisible();
    await wireSelect.selectOption('$xr');

    // Stored blueprint must use structured from: composite.metadata.name (no raw template)
    await expect.poll(async () => {
      const doc = await (await request.get(ENGINE + '/api/blueprint')).json();
      const res = doc.spec.resources.find(r => r.name === 'work-queue');
      return res && res.envelope && res.envelope['writeConnectionSecretToRef.name'];
    }).toEqual({ from: 'composite.metadata.name' });

    // Inspector shows it bound to XR name ($xr)
    await expect(row).toHaveClass(/wired/);
    await expect(row.locator('.bound .src')).toHaveText('XR name ($xr)');

    // Output warnbar must remain hidden (not a raw template)
    const warn = page.locator('#region-output #warn');
    await expect(warn).toBeHidden();

    // Switch engine to kcl -> succeeds and emits _xr
    await page.click('#tabs button[data-t="comp"]');
    const engineSel = page.locator('#engineSel');
    await engineSel.selectOption('kcl');
    await expect(page.locator('#canvas-error-toast')).toBeHidden();
    await expect(page.locator('#code')).toContainText('function-kcl');
    await expect(page.locator('#code')).toContainText('name = _xr');
    await expect(warn).toBeHidden();

    // Switch engine to python -> succeeds and emits xr_name
    await engineSel.selectOption('python');
    await expect(page.locator('#canvas-error-toast')).toBeHidden();
    await expect(page.locator('#code')).toContainText('function-python');
    await expect(page.locator('#code')).toContainText('"name": xr_name');
    await expect(warn).toBeHidden();

    // Switch back to go-templating -> succeeds and emits quoted $xr
    await engineSel.selectOption('go-templating');
    await expect(page.locator('#canvas-error-toast')).toBeHidden();
    await expect(page.locator('#code')).toContainText('function-go-templating');
    await expect(page.locator('#code')).toContainText('name: {{ $xr | quote }}');
    await expect(warn).toBeHidden();
  });
});
