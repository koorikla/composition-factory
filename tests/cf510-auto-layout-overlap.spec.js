const { test, expect } = require('@playwright/test')
const path = require('path')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox, dropKind } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf510-blank' },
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

async function getCardRects(page) {
  return page.evaluate(() => {
    const cw = document.getElementById('cw').getBoundingClientRect()
    const insp = document.getElementById('region-inspector').getBoundingClientRect()
    const cards = {}
    document.querySelectorAll('.node').forEach((n) => {
      const r = n.getBoundingClientRect()
      cards[n.getAttribute('data-id')] = {
        left: r.left,
        right: r.right,
        top: r.top,
        bottom: r.bottom,
        width: r.width,
        height: r.height,
        offsetLeft: n.offsetLeft,
      }
    })
    const t = getComputedStyle(document.getElementById('canvas')).transform
    const m = t === 'none' ? { a: 1, e: 0, f: 0 } : new DOMMatrixReadOnly(t)
    return {
      cards,
      cw: { left: cw.left, right: cw.right, top: cw.top, bottom: cw.bottom, width: cw.width },
      insp: { left: insp.left, right: insp.right, top: insp.top, bottom: insp.bottom },
      view: { k: m.a, x: m.e, y: m.f },
    }
  })
}

function rectsOverlap(a, b) {
  return a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1
}

test.describe('CF-510 — Unit tests for placed source card anchoring in computeDependencyLayout', () => {
  let layoutMod

  test.beforeAll(async () => {
    const layoutPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/layout.js')
    layoutMod = await import(`file://${layoutPath}`)
  })

  test('onlyUnplaced anchors layer 1 after placed xrd right edge even if X0 is smaller', () => {
    const doc = {
      spec: {
        xrd: { parameters: { providerName: { type: 'string' } } },
        resources: [
          { name: 'queue', kind: 'Queue', fields: {} },
          { name: 'service-account', kind: 'ServiceAccount', annotations: { 'eks.amazonaws.com/role-arn': { from: 'resources.queue.status.atProvider.arn' } } },
        ],
      },
    }
    const existingPositions = {
      xrd: { x: 40, y: 40 },
      queue: { x: 298, y: 40 },
      'service-account': { x: 298, y: 224 },
    }
    const autoPlaced = new Set(['queue', 'service-account'])
    const sizes = {
      xrd: { width: 198, height: 140 },
      queue: { width: 252, height: 160 },
      'service-account': { width: 282, height: 160 },
    }

    const result = layoutMod.computeDependencyLayout(doc, {
      onlyUnplaced: true,
      autoPlaced,
      getPosition: (id) => existingPositions[id] || null,
      getSize: (id) => sizes[id] || { width: 220, height: 160 },
      X0: 16,
      GX: 16,
    })

    // xrd stays at 40 (right edge 238); queue must sit at >= 238 + 16 = 254, never 230
    expect(result.positions.xrd).toBeUndefined()
    expect(result.positions.queue.x).toBeGreaterThanOrEqual(40 + 198 + 16)
    expect(result.positions['service-account'].x).toBeGreaterThanOrEqual(result.positions.queue.x + 252 + 16)
  })

  test('onlyUnplaced anchors layer 1 after wider or further-right placed environment card', () => {
    const doc = {
      spec: {
        xrd: { parameters: { providerName: { type: 'string' } } },
        environment: { stage: { type: 'string' } },
        resources: [
          { name: 'queue', kind: 'Queue', fields: {} },
        ],
      },
    }
    const existingPositions = {
      xrd: { x: 40, y: 40 },
      environment: { x: 60, y: 204 },
    }
    const sizes = {
      xrd: { width: 198, height: 140 },
      environment: { width: 240, height: 120 },
      queue: { width: 220, height: 160 },
    }

    const result = layoutMod.computeDependencyLayout(doc, {
      onlyUnplaced: true,
      autoPlaced: new Set(),
      getPosition: (id) => existingPositions[id] || null,
      getSize: (id) => sizes[id] || { width: 220, height: 160 },
      X0: 16,
      GX: 40,
    })

    // environment right edge = 60 + 240 = 300 > xrd right edge = 238
    expect(result.positions.queue.x).toBe(300 + 40)
  })
})

test.describe('CF-510 — Status wire auto-layout after Tidy + Reset view', () => {
  async function setupBlankWithSqsAndDrop(page, request) {
    await resetDoc(request, BLANK_DOC)
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
    expect(addProv.ok()).toBe(true)

    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    await dropKind(page, 'Queue', { x: 380, y: 120 })
    await expect(page.locator('.node[data-id="queue"]')).toBeVisible()
    await dropKind(page, 'ServiceAccount', { x: 380, y: 340 })
    await expect(page.locator('.node[data-id="service-account"]')).toBeVisible()
    await canvasSettled(page)
  }

  async function tidyResetAndWireArnToServiceAccount(page) {
    await page.click('#layout-btn')
    await canvasSettled(page)

    await page.click('#zoom-reset')
    await canvasSettled(page)

    const beforeWire = await getCardRects(page)
    expect(beforeWire.view.x).toBeGreaterThan(0)

    const arnPort = page.locator('.node[data-id="queue"] .port[data-path="status.atProvider.arn"] .d')
    const arnBox = await settledBox(arnPort)
    const saHeader = page.locator('.node[data-id="service-account"] .node-h')
    const saBox = await settledBox(saHeader)

    await page.mouse.move(arnBox.x + arnBox.width / 2, arnBox.y + arnBox.height / 2)
    await page.mouse.down()
    await page.mouse.move(saBox.x + saBox.width / 2, saBox.y + saBox.height / 2, { steps: 5 })
    await page.mouse.up()

    const picker = page.locator('#wire-picker')
    await expect(picker).toBeVisible()
    await picker.locator('#wire-picker-search').fill('eks.amazonaws.com/role-arn')
    const annItem = picker.locator('.wire-picker-item', { hasText: 'annotations.eks.amazonaws.com/role-arn' }).first()
    await expect(annItem).toBeVisible()
    await annItem.click()
    await expect(picker).toBeHidden()
    await canvasSettled(page)
  }

  test('1440x900: wiring status dependency after Tidy + Reset view does not overlap XApp or clip under inspector', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await setupBlankWithSqsAndDrop(page, request)
    await tidyResetAndWireArnToServiceAccount(page)

    const { cards, cw, insp } = await getCardRects(page)
    expect(cards.xrd.offsetLeft).toBeGreaterThanOrEqual(40)
    expect(cards.xrd.right).toBeLessThanOrEqual(cards.queue.left + 1)
    expect(cards.queue.right).toBeLessThanOrEqual(cards['service-account'].left + 1)

    const ids = Object.keys(cards)
    for (let i = 0; i < ids.length; i++) {
      const c = cards[ids[i]]
      expect(c.left, `${ids[i]} clipped off left of canvas`).toBeGreaterThanOrEqual(cw.left - 1)
      expect(c.right, `${ids[i]} clipped under inspector`).toBeLessThanOrEqual(insp.left + 1)
      expect(c.right, `${ids[i]} clipped past canvas right`).toBeLessThanOrEqual(cw.right + 1)
      for (let j = i + 1; j < ids.length; j++) {
        expect(rectsOverlap(c, cards[ids[j]]), `${ids[i]} overlaps ${ids[j]}`).toBe(false)
      }
    }
  })

  test('1280x720: wiring status dependency after Tidy + Reset view stays visible without overlap or inspector clipping', async ({ page, request }) => {
    await page.setViewportSize({ width: 1280, height: 720 })
    await setupBlankWithSqsAndDrop(page, request)
    await tidyResetAndWireArnToServiceAccount(page)

    const { cards, cw, insp } = await getCardRects(page)
    expect(cards.xrd.right).toBeLessThanOrEqual(cards.queue.left + 1)
    expect(cards.queue.right).toBeLessThanOrEqual(cards['service-account'].left + 1)

    const ids = Object.keys(cards)
    for (let i = 0; i < ids.length; i++) {
      const c = cards[ids[i]]
      expect(c.left, `${ids[i]} clipped off left of canvas`).toBeGreaterThanOrEqual(cw.left - 1)
      expect(c.right, `${ids[i]} clipped under inspector`).toBeLessThanOrEqual(insp.left + 1)
      expect(c.right, `${ids[i]} clipped past canvas right`).toBeLessThanOrEqual(cw.right + 1)
      for (let j = i + 1; j < ids.length; j++) {
        expect(rectsOverlap(c, cards[ids[j]]), `${ids[i]} overlaps ${ids[j]}`).toBe(false)
      }
    }
  })

  test('1440x900 with Environment card: layer 1 anchors after placed XApp and Environment without overlap', async ({ page, request }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    const docWithEnv = JSON.parse(JSON.stringify(BLANK_DOC))
    docWithEnv.spec.environment = {
      clusterRolePrefix: { type: 'string' },
    }
    await resetDoc(request, docWithEnv)
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: SQS_PROVIDER } })
    expect(addProv.ok()).toBe(true)

    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    await dropKind(page, 'Queue', { x: 380, y: 120 })
    await expect(page.locator('.node[data-id="queue"]')).toBeVisible()
    await dropKind(page, 'ServiceAccount', { x: 380, y: 340 })
    await expect(page.locator('.node[data-id="service-account"]')).toBeVisible()
    await canvasSettled(page)

    await tidyResetAndWireArnToServiceAccount(page)

    const { cards, cw, insp } = await getCardRects(page)
    const sourceRight = Math.max(cards.xrd.right, cards.environment.right)
    expect(sourceRight).toBeLessThanOrEqual(cards.queue.left + 1)
    expect(cards.queue.right).toBeLessThanOrEqual(cards['service-account'].left + 1)

    const ids = Object.keys(cards)
    for (let i = 0; i < ids.length; i++) {
      const c = cards[ids[i]]
      expect(c.left, `${ids[i]} clipped off left of canvas`).toBeGreaterThanOrEqual(cw.left - 1)
      expect(c.right, `${ids[i]} clipped under inspector`).toBeLessThanOrEqual(insp.left + 1)
      for (let j = i + 1; j < ids.length; j++) {
        expect(rectsOverlap(c, cards[ids[j]]), `${ids[i]} overlaps ${ids[j]}`).toBe(false)
      }
    }
  })
})
