// tests/cf573-layout-onlyunplaced-overlap.spec.js
const { test, expect } = require('@playwright/test')
const path = require('path')
const { resetDoc, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf573-blank' },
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

function rectsOverlap(a, b) {
  return a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1
}

test.describe('CF-573 — onlyUnplaced dependency layout avoids user-dragged cards', () => {
  test('computeDependencyLayout onlyUnplaced avoids user-owned card shifted down in the same column', async () => {
    const layoutPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/layout.js')
    const { computeDependencyLayout } = await import(`file://${layoutPath}`)
    const doc = {
      spec: {
        xrd: { parameters: { p: { type: 'string' } } },
        resources: [
          { name: 'r1', kind: 'CronJob', fields: {} },
          { name: 'r2', kind: 'ServiceAccount', fields: {} },
        ],
      },
    }
    const existing = { xrd: { x: 40, y: 40 }, r1: { x: 298, y: 300 }, r2: { x: 298, y: 130 } }
    const autoPlaced = new Set(['r2'])
    const sizes = {
      xrd: { width: 198, height: 140 },
      r1: { width: 204, height: 361 },
      r2: { width: 282, height: 66 },
    }

    const res = computeDependencyLayout(doc, {
      onlyUnplaced: true,
      autoPlaced,
      getPosition: (id) => existing[id] || null,
      getSize: (id) => sizes[id],
      X0: 40,
      GX: 60,
      GY: 24,
    })

    const r1Rect = {
      left: existing.r1.x,
      right: existing.r1.x + sizes.r1.width,
      top: existing.r1.y,
      bottom: existing.r1.y + sizes.r1.height,
    }
    const r2Pos = res.positions.r2
    const r2Rect = {
      left: r2Pos.x,
      right: r2Pos.x + sizes.r2.width,
      top: r2Pos.y,
      bottom: r2Pos.y + sizes.r2.height,
    }
    expect(rectsOverlap(r1Rect, r2Rect), `r2 (${JSON.stringify(r2Rect)}) overlaps user-owned r1 (${JSON.stringify(r1Rect)})`).toBe(false)
  })

  test('UI: dragging a card down after Tidy then growing a sibling card does not overlap the dragged card', async ({ page, request }) => {
    await resetDoc(request, BLANK_DOC)
    await page.addInitScript(() => localStorage.setItem('cf:empty-start-offered', '1'))
    await page.goto('/')
    await expect(page.locator('#examplesOverlay')).toBeHidden()
    await canvasSettled(page)

    await page.locator('#lrail .kind[data-kind="ServiceAccount"]').first().click()
    await expect(page.locator('#canvas .node[data-id="service-account"]')).toBeVisible()
    await page.locator('#lrail .kind[data-kind="CronJob"]').first().click()
    await expect(page.locator('#canvas .node[data-id="cron-job"]')).toBeVisible()
    await canvasSettled(page)

    await page.click('#layout-btn')
    await canvasSettled(page)

    const saHdr = page.locator('#canvas .node[data-id="service-account"] .node-h')
    const box = await settledBox(saHdr)
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
    await page.mouse.down()
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2 + 480, { steps: 8 })
    await page.mouse.up()
    await canvasSettled(page)

    await page.locator('#canvas .node[data-id="cron-job"] .node-h').click()
    await page.locator('#insp [data-ann-key]').fill('example.org/test')
    await page.locator('#insp [data-ann-value]').fill('val')
    await page.locator('#insp [data-ann-add]').click()
    await canvasSettled(page)

    const rects = await page.evaluate(() => {
      const out = {}
      document.querySelectorAll('#canvas .node').forEach((n) => {
        const r = n.getBoundingClientRect()
        out[n.getAttribute('data-id')] = { left: r.left, right: r.right, top: r.top, bottom: r.bottom }
      })
      return out
    })
    expect(rectsOverlap(rects['service-account'], rects['cron-job']), `cron-job (${JSON.stringify(rects['cron-job'])}) overlaps service-account (${JSON.stringify(rects['service-account'])})`).toBe(false)
  })

  test('computeDependencyLayout onlyUnplaced pushes auto-placed card below user-owned card when top gap is too small', async () => {
    const layoutPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/layout.js')
    const { computeDependencyLayout } = await import(`file://${layoutPath}`)
    const doc = {
      spec: {
        xrd: { parameters: { p: { type: 'string' } } },
        resources: [
          { name: 'r1', kind: 'ServiceAccount', fields: {} },
          { name: 'r2', kind: 'CronJob', fields: {} },
        ],
      },
    }
    const existing = { xrd: { x: 40, y: 40 }, r1: { x: 298, y: 100 }, r2: { x: 298, y: 40 } }
    const autoPlaced = new Set(['r2'])
    const sizes = {
      xrd: { width: 198, height: 140 },
      r1: { width: 220, height: 80 },
      r2: { width: 204, height: 120 },
    }

    const res = computeDependencyLayout(doc, {
      onlyUnplaced: true,
      autoPlaced,
      getPosition: (id) => existing[id] || null,
      getSize: (id) => sizes[id],
      X0: 40,
      GX: 60,
      GY: 24,
    })

    expect(res.positions.r1).toBeUndefined()
    expect(res.positions.r2).toEqual({ x: 298, y: 100 + 80 + 24 })
  })

  test('computeDependencyLayout onlyUnplaced skips multiple user-owned cards and respects horizontal bounds', async () => {
    const layoutPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/layout.js')
    const { computeDependencyLayout } = await import(`file://${layoutPath}`)
    const doc = {
      spec: {
        xrd: { parameters: { p: { type: 'string' } } },
        resources: [
          { name: 'u1', kind: 'ServiceAccount', fields: {} },
          { name: 'u2', kind: 'ConfigMap', fields: {} },
          { name: 'uFar', kind: 'Secret', fields: {} },
          { name: 'a1', kind: 'Deployment', fields: {} },
        ],
      },
    }
    const existing = {
      xrd: { x: 40, y: 40 },
      u1: { x: 298, y: 40 },
      u2: { x: 298, y: 150 },
      uFar: { x: 900, y: 40 },
    }
    const autoPlaced = new Set()
    const sizes = {
      xrd: { width: 198, height: 140 },
      u1: { width: 220, height: 80 },
      u2: { width: 220, height: 100 },
      uFar: { width: 220, height: 80 },
      a1: { width: 220, height: 120 },
    }

    const res = computeDependencyLayout(doc, {
      onlyUnplaced: true,
      autoPlaced,
      getPosition: (id) => existing[id] || null,
      getSize: (id) => sizes[id],
      X0: 40,
      GX: 60,
      GY: 24,
    })

    // u1 occupies 40..120, u2 occupies 150..250 -> a1 (height 120) must jump past u2 + 24 = 274
    expect(res.positions.a1).toEqual({ x: 298, y: 274 })

    // When uFar is moved out of column and u1/u2 are absent, a1 fits at Y0 = 40
    const resNoColOverlap = computeDependencyLayout(
      {
        spec: {
          xrd: { parameters: { p: { type: 'string' } } },
          resources: [
            { name: 'uFar', kind: 'Secret', fields: {} },
            { name: 'a1', kind: 'Deployment', fields: {} },
          ],
        },
      },
      {
        onlyUnplaced: true,
        autoPlaced: new Set(),
        getPosition: (id) => existing[id] || null,
        getSize: (id) => sizes[id],
        X0: 40,
        GX: 60,
        GY: 24,
      },
    )
    expect(resNoColOverlap.positions.a1).toEqual({ x: 298, y: 40 })
  })

  test('computeDependencyLayout with onlyUnplaced: false lays out all cards sequentially from Y0', async () => {
    const layoutPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/layout.js')
    const { computeDependencyLayout } = await import(`file://${layoutPath}`)
    const doc = {
      spec: {
        xrd: { parameters: { p: { type: 'string' } } },
        resources: [
          { name: 'r1', kind: 'CronJob', fields: {} },
          { name: 'r2', kind: 'ServiceAccount', fields: {} },
        ],
      },
    }
    const existing = { xrd: { x: 40, y: 40 }, r1: { x: 298, y: 300 }, r2: { x: 298, y: 130 } }
    const sizes = {
      xrd: { width: 198, height: 140 },
      r1: { width: 204, height: 361 },
      r2: { width: 282, height: 66 },
    }

    const res = computeDependencyLayout(doc, {
      onlyUnplaced: false,
      autoPlaced: new Set(),
      getPosition: (id) => existing[id] || null,
      getSize: (id) => sizes[id],
      X0: 40,
      GX: 60,
      GY: 24,
    })

    expect(res.positions.r1).toEqual({ x: 298, y: 40 })
    expect(res.positions.r2).toEqual({ x: 298, y: 40 + 361 + 24 })
  })
})
