// tests/cf537-guide-starters.spec.js
// CF-537 (issue #523) — GUIDE tab hardcodes 7 starter blueprints instead of the 11 shipped in internal/examples
//
// Contract:
// The GUIDE tab's starter list must surface all starters shipped by internal/examples / /api/examples
// without horizontal label clipping.

const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors } = require('./helpers')

test.describe('CF-537 — GUIDE tab starter blueprints', () => {
  guardPageErrors()

  test.beforeEach(async ({ request }) => {
    await resetDoc(request)
  })

  test('renders every starter from /api/examples without horizontal clipping and loads cloud-database', async ({ page, request }) => {
    const res = await request.get(ENGINE + '/api/examples')
    expect(res.ok()).toBe(true)
    const body = await res.json()
    const expectedIds = (body.examples || []).map((ex) => ex.id)
    expect(expectedIds.length).toBeGreaterThanOrEqual(11)
    expect(expectedIds).toEqual(expect.arrayContaining([
      'irsa',
      'rds-postgres',
      'k8s-app',
      'k8s-workload',
      'k8s-cronjob',
      's3-bucket',
      'sqs-queue',
      'gcp-storage',
      'azure-postgres',
      'cloud-database',
      'external-secrets',
    ]))

    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto('/')

    await page.click('#rtabs button[data-r="guide"]')

    const buttons = page.locator('#lrail button[data-guide-example]')
    await expect(buttons).toHaveCount(expectedIds.length)

    const renderedIds = await buttons.evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-guide-example'))
    )
    expect(renderedIds).toEqual(expectedIds)

    const railBox = await page.locator('#lrail').boundingBox()
    expect(railBox).not.toBeNull()

    const metrics = await buttons.evaluateAll((els) =>
      els.map((el) => {
        const r = el.getBoundingClientRect()
        const nameEl = el.querySelector('.guide-ex-name')
        return {
          id: el.getAttribute('data-guide-example'),
          scrollWidth: el.scrollWidth,
          clientWidth: el.clientWidth,
          nameScrollWidth: nameEl ? nameEl.scrollWidth : 0,
          nameClientWidth: nameEl ? nameEl.clientWidth : 0,
          right: r.right,
          left: r.left,
        }
      })
    )
    for (const m of metrics) {
      expect(m.clientWidth, `${m.id} has zero clientWidth`).toBeGreaterThan(0)
      expect(m.scrollWidth, `${m.id} overflows horizontally`).toBeLessThanOrEqual(m.clientWidth)
      expect(m.nameClientWidth, `${m.id} label has zero clientWidth`).toBeGreaterThan(0)
      expect(m.nameScrollWidth, `${m.id} label overflows horizontally`).toBeLessThanOrEqual(m.nameClientWidth)
      expect(m.left, `${m.id} extends left of #lrail`).toBeGreaterThanOrEqual(railBox.x)
      expect(m.right, `${m.id} extends right of #lrail`).toBeLessThanOrEqual(railBox.x + railBox.width)
    }

    await page.locator('button[data-guide-example="cloud-database"]').click()
    await expect(page.locator('.node[data-id="db-statefulset"]')).toBeVisible({ timeout: 8000 })

    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    expect(doc.metadata.name).toBe('cloud-database')
  })
})
