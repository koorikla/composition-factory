const { test, expect } = require('@playwright/test');
const { resetDoc, ENGINE, guardPageErrors, dropKind, canvasSettled } = require('./helpers');

guardPageErrors();

test.beforeEach(async ({ request }) => {
  await resetDoc(request);
});

async function resourceNamed(request, name) {
  const doc = await (await request.get(ENGINE + '/api/blueprint')).json();
  return (doc.spec.resources || []).find(r => r.name === name) || null;
}

function normalizeFieldsForName(fields, name) {
  const out = {};
  Object.keys(fields || {}).sort().forEach(k => {
    const entry = fields[k];
    if (!entry) return;
    const norm = {};
    if (entry.value !== undefined && entry.value !== '') {
      norm.value = entry.value === name ? '<NAME>' : entry.value;
    }
    if (entry.from !== undefined && entry.from !== '') norm.from = entry.from;
    if (entry.raw !== undefined && entry.raw !== '') norm.raw = entry.raw;
    out[k] = norm;
  });
  return out;
}

test.describe('CF-544 — Clicking a kind in KINDS runs schema fetch and scaffoldResourceFields like drag-and-drop', () => {
  test('clicking Deployment in KINDS scaffolds the same starter fields as drag-and-drop without missing-required banner', async ({ page, request }) => {
    await page.goto('/');
    await canvasSettled(page);

    const deployRow = page.locator('#lrail .kind[data-kind="Deployment"][data-av="apps/v1"]').first();
    await expect(deployRow).toBeVisible();
    await deployRow.click();

    await expect(page.locator('#canvas .node[data-id="deployment"]')).toBeVisible();
    await expect.poll(async () => {
      const r = await resourceNamed(request, 'deployment');
      return r && r.fields && r.fields['spec.replicas'] && r.fields['spec.replicas'].value;
    }).toBe('2');

    // Inspector should not show missing-required banner or Scaffold Required Fields button
    await expect(page.locator('#insp')).toContainText('deployment');
    await expect(page.locator('#insp [data-scaffold-required="deployment"]')).toHaveCount(0);
    await expect(page.locator('#insp')).not.toContainText('Missing required fields');

    // Drag a second Deployment onto the canvas and compare normalized fields
    await dropKind(page, 'Deployment', 'apps/v1', 400, 300);
    await expect(page.locator('#canvas .node[data-id="deployment-2"]')).toBeVisible();
    await expect.poll(async () => {
      const r = await resourceNamed(request, 'deployment-2');
      return r && r.fields && r.fields['spec.replicas'] && r.fields['spec.replicas'].value;
    }).toBe('2');

    const clickedRes = await resourceNamed(request, 'deployment');
    const draggedRes = await resourceNamed(request, 'deployment-2');
    expect(normalizeFieldsForName(clickedRes.fields, 'deployment'))
      .toEqual(normalizeFieldsForName(draggedRes.fields, 'deployment-2'));
  });

  test('clicking a provider kind (Queue) in KINDS fetches required fields and scaffolds region', async ({ page, request }) => {
    await page.goto('/');
    await canvasSettled(page);

    const fieldsRequests = [];
    page.on('request', req => {
      if (req.url().includes('/api/kinds/') && req.url().includes('/fields')) {
        fieldsRequests.push(req.url());
      }
    });

    const queueRow = page.locator('#lrail .kind[data-kind="Queue"][data-av*="sqs.aws."]').first();
    await expect(queueRow).toBeVisible();
    await queueRow.click();

    await expect(page.locator('#canvas .node[data-id="queue"]')).toBeVisible();
    await expect.poll(async () => {
      const r = await resourceNamed(request, 'queue');
      return r && r.fields && r.fields.region && r.fields.region.value;
    }).toBe('us-east-1');

    expect(fieldsRequests.some(u => u.includes('/Queue/fields') && u.includes('required_only=true'))).toBe(true);
    await expect(page.locator('#insp')).toContainText('queue');
    await expect(page.locator('#insp [data-scaffold-required="queue"]')).toHaveCount(0);
    await expect(page.locator('#insp')).not.toContainText('Missing required fields');
  });

  test('activating Deployment in KINDS via Enter key scaffolds starter fields', async ({ page, request }) => {
    await page.goto('/');
    await canvasSettled(page);

    const deployRow = page.locator('#lrail .kind[data-kind="Deployment"][data-av="apps/v1"]').first();
    await expect(deployRow).toBeVisible();
    await deployRow.focus();
    await page.keyboard.press('Enter');

    await expect(page.locator('#canvas .node[data-id="deployment"]')).toBeVisible();
    await expect.poll(async () => {
      const r = await resourceNamed(request, 'deployment');
      if (!r || !r.fields) return null;
      return {
        replicas: r.fields['spec.replicas'] && r.fields['spec.replicas'].value,
        selector: r.fields['spec.selector.matchLabels[app]'] && r.fields['spec.selector.matchLabels[app]'].value,
        image: r.fields['spec.template.spec.containers[0].image'] && r.fields['spec.template.spec.containers[0].image'].value,
      };
    }).toEqual({
      replicas: '2',
      selector: 'deployment',
      image: 'nginx:1.27',
    });
    await expect(page.locator('#insp [data-scaffold-required="deployment"]')).toHaveCount(0);
  });

  test('rapidly clicking Deployment twice creates deployment and deployment-2 with distinct scaffolded fields', async ({ page, request }) => {
    await page.goto('/');
    await canvasSettled(page);

    const deployRow = page.locator('#lrail .kind[data-kind="Deployment"][data-av="apps/v1"]').first();
    await expect(deployRow).toBeVisible();
    await deployRow.click();
    await deployRow.click();

    await expect(page.locator('#canvas .node[data-id="deployment"]')).toBeVisible();
    await expect(page.locator('#canvas .node[data-id="deployment-2"]')).toBeVisible();

    await expect.poll(async () => {
      const r1 = await resourceNamed(request, 'deployment');
      const r2 = await resourceNamed(request, 'deployment-2');
      if (!r1 || !r2 || !r1.fields || !r2.fields) return null;
      return {
        app1: r1.fields['spec.selector.matchLabels[app]'] && r1.fields['spec.selector.matchLabels[app]'].value,
        app2: r2.fields['spec.selector.matchLabels[app]'] && r2.fields['spec.selector.matchLabels[app]'].value,
      };
    }).toEqual({
      app1: 'deployment',
      app2: 'deployment-2',
    });
  });
});
