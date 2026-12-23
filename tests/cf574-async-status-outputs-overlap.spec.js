const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf574-blank' },
  spec: {
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: { providerName: { type: 'string', required: true } },
    },
    resources: [],
  },
}

const SQS_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0'

function rectsOverlap(a, b) {
  return a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1
}

test('CF-574 — clicking a second kind before an existing provider card status outputs finish loading does not overlap', async ({ page, request }) => {
  await resetDoc(request, BLANK_DOC)
  const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
  expect(addProv.ok()).toBe(true)

  await page.route('**/api/kinds/*/Queue', async (route) => {
    await new Promise((r) => setTimeout(r, 400))
    await route.continue()
  })

  await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
  await page.goto('/')
  await expect(page.locator('#examplesOverlay')).toBeHidden()
  await canvasSettled(page)

  await page.locator('#lrail .kind[data-kind="Queue"]').first().click()
  await expect(page.locator('#canvas .node[data-id="queue"]')).toBeVisible()

  await page.locator('#lrail .kind[data-kind="ServiceAccount"]').first().click()
  await expect(page.locator('#canvas .node[data-id="service-account"]')).toBeVisible()

  await expect(page.locator('#canvas .node[data-id="queue"] .port.status')).not.toHaveCount(0)
  await canvasSettled(page)

  const rects = await page.evaluate(() => {
    const out = {}
    document.querySelectorAll('#canvas .node').forEach((n) => {
      const r = n.getBoundingClientRect()
      out[n.getAttribute('data-id')] = { left: r.left, right: r.right, top: r.top, bottom: r.bottom }
    })
    return out
  })
  expect(rectsOverlap(rects.queue, rects['service-account']), `queue (${JSON.stringify(rects.queue)}) overlaps service-account (${JSON.stringify(rects['service-account'])})`).toBe(false)
})

test('CF-574 — user-dragged card is never moved automatically when an existing provider card status outputs load', async ({ page, request }) => {
  await resetDoc(request, BLANK_DOC)
  const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
  expect(addProv.ok()).toBe(true)

  let releaseQueueKind
  const queueGate = new Promise((resolve) => { releaseQueueKind = resolve })
  await page.route('**/api/kinds/*/Queue', async (route) => {
    await queueGate
    await route.continue()
  })

  await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
  await page.goto('/')
  await expect(page.locator('#examplesOverlay')).toBeHidden()
  await canvasSettled(page)

  // Place Queue while its /api/kinds/*/Queue fetch is held open.
  await page.locator('#lrail .kind[data-kind="Queue"]').first().click()
  await expect(page.locator('#canvas .node[data-id="queue"]')).toBeVisible()

  // Place ServiceAccount and drag it manually right underneath Queue's pre-outputs bottom.
  await page.locator('#lrail .kind[data-kind="ServiceAccount"]').first().click()
  const saCard = page.locator('#canvas .node[data-id="service-account"]')
  await expect(saCard).toBeVisible()

  const hdr = saCard.locator('.node-h')
  const box = await settledBox(hdr)
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.down()
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2 + 20, { steps: 4 })
  await page.mouse.up()
  await canvasSettled(page)

  const draggedPos = await saCard.evaluate((el) => ({ x: el.offsetLeft, y: el.offsetTop }))

  // Now let Queue's status outputs load; Queue grows taller and must not move the user-dragged card.
  releaseQueueKind()
  await expect(page.locator('#canvas .node[data-id="queue"] .port.status')).not.toHaveCount(0)
  await canvasSettled(page)

  const afterPos = await saCard.evaluate((el) => ({ x: el.offsetLeft, y: el.offsetTop }))
  expect(afterPos).toEqual(draggedPos)

  const rects = await page.evaluate(() => {
    const out = {}
    document.querySelectorAll('#canvas .node').forEach((n) => {
      const r = n.getBoundingClientRect()
      out[n.getAttribute('data-id')] = { left: r.left, right: r.right, top: r.top, bottom: r.bottom }
    })
    return out
  })
  expect(rectsOverlap(rects.queue, rects['service-account']), `queue (${JSON.stringify(rects.queue)}) overlaps dragged service-account (${JSON.stringify(rects['service-account'])})`).toBe(false)
})

test('CF-574 — clicking three kinds before provider status outputs finish loading cascades without overlaps or covered ports', async ({ page, request }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await resetDoc(request, BLANK_DOC)
  const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
  expect(addProv.ok()).toBe(true)

  await page.route('**/api/kinds/*/Queue', async (route) => {
    await new Promise((r) => setTimeout(r, 400))
    await route.continue()
  })

  await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
  await page.goto('/')
  await expect(page.locator('#examplesOverlay')).toBeHidden()
  await canvasSettled(page)

  await page.locator('#lrail .kind[data-kind="Queue"]').first().click()
  await expect(page.locator('#canvas .node[data-id="queue"]')).toBeVisible()

  await page.locator('#lrail .kind[data-kind="ServiceAccount"]').first().click()
  await expect(page.locator('#canvas .node[data-id="service-account"]')).toBeVisible()

  await page.locator('#lrail .kind[data-kind="ConfigMap"]').first().click()
  await expect(page.locator('#canvas .node[data-id="config-map"]')).toBeVisible()

  await expect(page.locator('#canvas .node[data-id="queue"] .port.status')).not.toHaveCount(0)
  await canvasSettled(page)

  const nodes = await page.evaluate(() => {
    const out = []
    document.querySelectorAll('#canvas .node').forEach((n) => {
      const r = n.getBoundingClientRect()
      out.push({ id: n.getAttribute('data-id'), left: r.left, right: r.right, top: r.top, bottom: r.bottom })
    })
    return out
  })
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      expect(rectsOverlap(nodes[i], nodes[j]), `${nodes[i].id} overlaps ${nodes[j].id}`).toBe(false)
    }
  }

  const coveredPorts = await page.evaluate(() => {
    const q = document.querySelector('#canvas .node[data-id="queue"]')
    const bad = []
    q.querySelectorAll('.port.status .d').forEach((dot) => {
      const r = dot.getBoundingClientRect()
      const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)
      if (!hit || !q.contains(hit)) {
        bad.push(dot.closest('.port').getAttribute('data-path'))
      }
    })
    return bad
  })
  expect(coveredPorts).toEqual([])
})
