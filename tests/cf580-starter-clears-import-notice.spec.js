// CF-580 (issue #584) — Loading a starter blueprint (or switching documents)
// must dismiss stale #import-warn and #import-toast from an earlier import.
const { test, expect } = require('@playwright/test');
const fs = require('fs');
const path = require('path');
const { resetDoc, canvasSettled, guardPageErrors } = require('./helpers');

test.describe('CF-580 — Starter load clears previous import notice and toast', () => {
  guardPageErrors();

  test.beforeEach(async ({ request }) => {
    await resetDoc(request);
  });

  test('loading Cloud-Agnostic Web Workload from Examples clears #import-warn and #import-toast so Deployment delete works', async ({ page }) => {
    const yamlPath = path.resolve(__dirname, '../testdata/xqueue-pipeline.composition.golden.yaml');
    const compYaml = fs.readFileSync(yamlPath, 'utf8');

    await page.goto('/');
    await canvasSettled(page);

    page.on('dialog', async (dialog) => {
      await dialog.accept();
    });

    await page.setInputFiles('#importFile', {
      name: 'xqueue-pipeline.composition.golden.yaml',
      mimeType: 'application/yaml',
      buffer: Buffer.from(compYaml),
    });

    const warnBar = page.locator('#import-warn');
    const importToast = page.locator('#import-toast');

    await expect(warnBar).toBeVisible({ timeout: 10000 });
    await expect(importToast).toBeVisible({ timeout: 10000 });

    // Open Examples and click Load Blueprint on Cloud-Agnostic Web Workload
    await page.click('#examplesBtn');
    await expect(page.locator('#examplesOverlay')).toBeVisible();

    const workloadBtn = page.locator('.example-card[data-id="k8s-workload"] button[data-load-id="k8s-workload"]');
    await expect(workloadBtn).toBeVisible();
    await workloadBtn.click();

    await expect(page.locator('#examplesOverlay')).toBeHidden({ timeout: 10000 });
    await expect(page.locator('.node[data-id="app"]')).toBeVisible({ timeout: 10000 });
    await canvasSettled(page);

    // Both stale notices from the prior import must be gone
    await expect(warnBar).toBeHidden();
    await expect(importToast).toHaveCount(0);

    // Clicking Deployment's delete button must not be intercepted by #import-toast
    await page.click('.node[data-id="app"] .node-h');
    const delBtn = page.locator('.node[data-id="app"] button[data-act="delete"]');
    await expect(delBtn).toBeVisible();
    await delBtn.click();
    await expect(page.locator('.node[data-id="app"]')).toHaveCount(0);
  });

  test('loading a starter from the GUIDE tab clears #import-warn and #import-toast', async ({ page }) => {
    const yamlPath = path.resolve(__dirname, '../testdata/xqueue-pipeline.composition.golden.yaml');
    const compYaml = fs.readFileSync(yamlPath, 'utf8');

    await page.goto('/');
    await canvasSettled(page);

    page.on('dialog', async (dialog) => {
      await dialog.accept();
    });

    await page.setInputFiles('#importFile', {
      name: 'xqueue-pipeline.composition.golden.yaml',
      mimeType: 'application/yaml',
      buffer: Buffer.from(compYaml),
    });

    const warnBar = page.locator('#import-warn');
    const importToast = page.locator('#import-toast');

    await expect(warnBar).toBeVisible({ timeout: 10000 });
    await expect(importToast).toBeVisible({ timeout: 10000 });

    await page.click('#rtabs button[data-r="guide"]');
    const guideStarter = page.locator('button[data-guide-example="k8s-workload"]');
    await expect(guideStarter).toBeVisible();
    await guideStarter.click();

    await expect(page.locator('.node[data-id="app"]')).toBeVisible({ timeout: 10000 });
    await canvasSettled(page);

    await expect(warnBar).toBeHidden();
    await expect(importToast).toHaveCount(0);
  });

  test('loading a starter from the GUIDE tab with the same metadata.name clears #import-toast', async ({ page }) => {
    const bpPath = path.resolve(__dirname, '../internal/examples/k8s-workload.cf.yaml');
    const bpYaml = fs.readFileSync(bpPath, 'utf8');

    await page.goto('/');
    await canvasSettled(page);

    page.on('dialog', async (dialog) => {
      await dialog.accept();
    });

    await page.setInputFiles('#importFile', {
      name: 'k8s-workload.cf.yaml',
      mimeType: 'application/yaml',
      buffer: Buffer.from(bpYaml),
    });

    const importToast = page.locator('#import-toast');
    await expect(importToast).toBeVisible({ timeout: 10000 });

    await page.click('#rtabs button[data-r="guide"]');
    const guideStarter = page.locator('button[data-guide-example="k8s-workload"]');
    await expect(guideStarter).toBeVisible();
    await guideStarter.click();

    await expect(page.locator('.node[data-id="app"]')).toBeVisible({ timeout: 10000 });
    await canvasSettled(page);

    await expect(importToast).toHaveCount(0);
  });

  test('undoing an adoption via topbar #undoBtn clears #import-warn and #import-toast even when metadata.name is unchanged', async ({ page }) => {
    const LOSSY_SAME_NAME = `apiVersion: apiextensions.crossplane.io/v1
kind: CompositeResourceDefinition
metadata:
  name: xworkloads.workloads.sparky.ee
spec:
  group: workloads.sparky.ee
  names: {kind: XWorkload, plural: xworkloads}
  claimNames: {kind: WorkloadClaim, plural: workloadclaims}
  versions:
    - name: v1alpha1
      served: true
      referenceable: true
      schema:
        openAPIV3Schema:
          type: object
---
apiVersion: apiextensions.crossplane.io/v1
kind: Composition
metadata:
  name: k8s-workload
spec:
  compositeTypeRef:
    apiVersion: workloads.sparky.ee/v1alpha1
    kind: XWorkload
  mode: Pipeline
  pipeline:
    - step: render
      functionRef:
        name: function-patch-and-transform
`;

    await page.goto('/');
    await canvasSettled(page);

    await page.click('#rtabs button[data-r="guide"]');
    await page.click('button[data-guide-example="k8s-workload"]');
    await expect(page.locator('.node[data-id="app"]')).toBeVisible({ timeout: 10000 });
    await canvasSettled(page);

    page.on('dialog', async (dialog) => {
      await dialog.accept();
    });

    await page.setInputFiles('#importFile', {
      name: 'lossy-same-name.yaml',
      mimeType: 'application/yaml',
      buffer: Buffer.from(LOSSY_SAME_NAME),
    });

    const warnBar = page.locator('#import-warn');
    const importToast = page.locator('#import-toast');
    await expect(warnBar).toBeVisible({ timeout: 10000 });
    await expect(importToast).toBeVisible({ timeout: 10000 });

    await page.click('#undoBtn');
    await expect(page.locator('.node[data-id="app"]')).toBeVisible({ timeout: 10000 });
    await canvasSettled(page);

    await expect(warnBar).toBeHidden();
    await expect(importToast).toHaveCount(0);
  });
});
