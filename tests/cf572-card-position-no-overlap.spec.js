const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf572-blank' },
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
}

const SQS_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-sqs:v2.7.0'

async function getCanvasNodeRects(page) {
  return page.evaluate(() => {
    const out = []
    document.querySelectorAll('#canvas .node').forEach((n) => {
      const r = n.getBoundingClientRect()
      out.push({
        id: n.getAttribute('data-id'),
        left: r.left,
        right: r.right,
        top: r.top,
        bottom: r.bottom,
        width: r.width,
        height: r.height,
        offsetLeft: n.offsetLeft,
        offsetTop: n.offsetTop,
        offsetWidth: n.offsetWidth,
        offsetHeight: n.offsetHeight,
      })
    })
    return out
  })
}

function rectsOverlap(a, b) {
  return a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1
}

function assertNoPairwiseOverlaps(nodes) {
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      expect(
        rectsOverlap(nodes[i], nodes[j]),
        `card "${nodes[i].id}" (${Math.round(nodes[i].left)},${Math.round(nodes[i].top)} ${Math.round(nodes[i].width)}x${Math.round(nodes[i].height)}) overlaps "${nodes[j].id}" (${Math.round(nodes[j].left)},${Math.round(nodes[j].top)} ${Math.round(nodes[j].width)}x${Math.round(nodes[j].height)})`
      ).toBe(false)
    }
  }
}

test.describe('CF-572 — Click-to-place KINDS without overlapping taller cards', () => {
  test('clicking ServiceAccount after CronJob places it without overlapping CronJob', async ({ page, request }) => {
    await resetDoc(request, BLANK_DOC)
    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    const cronRow = page.locator('#lrail .kind[data-kind="CronJob"]').first()
    await expect(cronRow).toBeVisible()
    await cronRow.click()

    const cronCard = page.locator('#canvas .node[data-id="cron-job"]')
    await expect(cronCard).toBeVisible()
    await canvasSettled(page)

    const saRow = page.locator('#lrail .kind[data-kind="ServiceAccount"]').first()
    await expect(saRow).toBeVisible()
    await saRow.click()

    const saCard = page.locator('#canvas .node[data-id="service-account"]')
    await expect(saCard).toBeVisible()
    await canvasSettled(page)

    const nodes = await getCanvasNodeRects(page)
    const cronRect = nodes.find((n) => n.id === 'cron-job')
    expect(cronRect.offsetHeight).toBeGreaterThan(140)
    assertNoPairwiseOverlaps(nodes)
  })

  test('clicking ServiceAccount after provider Queue with status outputs keeps Queue and its output ports uncovered', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await resetDoc(request, BLANK_DOC)
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
    expect(addProv.ok()).toBe(true)

    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    const queueRow = page.locator('#lrail .kind[data-kind="Queue"][data-av*="sqs.aws."]').first()
    await expect(queueRow).toBeVisible()
    await queueRow.click()

    const queueCard = page.locator('#canvas .node[data-id="queue"]')
    await expect(queueCard).toBeVisible()
    await expect(queueCard.locator('.port.status').first()).toBeVisible()
    await canvasSettled(page)

    const saRow = page.locator('#lrail .kind[data-kind="ServiceAccount"]').first()
    await expect(saRow).toBeVisible()
    await saRow.click()

    const saCard = page.locator('#canvas .node[data-id="service-account"]')
    await expect(saCard).toBeVisible()
    await canvasSettled(page)

    const nodes = await getCanvasNodeRects(page)
    const queueRect = nodes.find((n) => n.id === 'queue')
    expect(queueRect.offsetHeight).toBeGreaterThan(140)
    assertNoPairwiseOverlaps(nodes)

    // Every status output port dot on Queue must hit-test back to Queue, not be covered by ServiceAccount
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

  test('clicking a sequence of tall and short native kinds wraps across columns without overlapping', async ({ page, request }) => {
    await resetDoc(request, BLANK_DOC)
    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    const kindsToClick = [
      { kind: 'CronJob', id: 'cron-job' },
      { kind: 'Deployment', id: 'deployment' },
      { kind: 'ServiceAccount', id: 'service-account' },
      { kind: 'ConfigMap', id: 'config-map' },
      { kind: 'Secret', id: 'secret' },
      { kind: 'StatefulSet', id: 'stateful-set' },
      { kind: 'Service', id: 'service' },
    ]

    for (const item of kindsToClick) {
      const row = page.locator(`#lrail .kind[data-kind="${item.kind}"]`).first()
      await expect(row).toBeVisible()
      await row.click()
      await expect(page.locator(`#canvas .node[data-id="${item.id}"]`)).toBeVisible()
      await canvasSettled(page)
      const nodes = await getCanvasNodeRects(page)
      assertNoPairwiseOverlaps(nodes)
    }
  })

  test('clicking a kind after manually dragging an existing card does not overlap the dragged card', async ({ page, request }) => {
    await resetDoc(request, BLANK_DOC)
    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    const saRow = page.locator('#lrail .kind[data-kind="ServiceAccount"]').first()
    await expect(saRow).toBeVisible()
    await saRow.click()

    const saCard = page.locator('#canvas .node[data-id="service-account"]')
    await expect(saCard).toBeVisible()
    await canvasSettled(page)

    // Drag ServiceAccount down within the first resource column (leave y=40 open above it)
    const saHeader = saCard.locator('.node-h')
    const box = await settledBox(saHeader)
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
    await page.mouse.down()
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2 + 180, { steps: 5 })
    await page.mouse.up()
    await canvasSettled(page)

    // Click CronJob (361px tall): must not overlap the dragged ServiceAccount
    const cronRow = page.locator('#lrail .kind[data-kind="CronJob"]').first()
    await expect(cronRow).toBeVisible()
    await cronRow.click()
    await expect(page.locator('#canvas .node[data-id="cron-job"]')).toBeVisible()
    await canvasSettled(page)

    const nodes = await getCanvasNodeRects(page)
    assertNoPairwiseOverlaps(nodes)
  })
})
