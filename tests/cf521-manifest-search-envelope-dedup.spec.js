// tests/cf521-manifest-search-envelope-dedup.spec.js
const { test, expect } = require('@playwright/test')
const { resetDoc, guardPageErrors, canvasSettled } = require('./helpers')

guardPageErrors()

test.describe('CF-521 — Manifest search does not duplicate envelope fields across Schema matches and Crossplane Envelope', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request)
  })

  test('Manifest search for "secret" renders writeConnectionSecretToRef.name once instead of in both Schema matches and Crossplane Envelope', async ({ page }) => {
    await page.goto('/')
    await canvasSettled(page)

    await page.click('.node[data-id="work-queue"] .node-h')
    await page.click('#vseg button[data-view="manifest"]')

    await page.fill('#insp-search', 'secret')
    await expect(page.locator('#insp-search')).toHaveValue('secret')

    // Wait for debounced search render to finish.
    const countBadge = page.locator('#insp-tools #insp-search-count')
    await expect(countBadge).toBeVisible()
    await expect(countBadge).toContainText('1 match')

    // Crossplane Envelope renders the interactive writeConnectionSecretToRef.name field row once.
    const envRows = page.locator('#insp .insp-sec .fld').filter({
      has: page.locator('.fld-h .n', { hasText: /^writeConnectionSecretToRef\.name$/ }),
    })
    await expect(envRows).toHaveCount(1)

    // Schema matches must not duplicate envelope rows already rendered in Crossplane Envelope.
    const dupHits = page.locator('#insp .search-hits .search-hit').filter({
      hasText: 'writeConnectionSecretToRef.name',
    })
    await expect(dupHits).toHaveCount(0)

    // No false empty-state banner when envelope matched.
    await expect(page.locator('#insp .empty')).toHaveCount(0)
  })

  test('Manifest search for "connection" matches envelope without duplicate rows or false empty message', async ({ page }) => {
    await page.goto('/')
    await canvasSettled(page)

    await page.click('.node[data-id="work-queue"] .node-h')
    await page.click('#vseg button[data-view="manifest"]')

    await page.fill('#insp-search', 'connection')
    await expect(page.locator('#insp-search')).toHaveValue('connection')

    // Wait for debounced search render to finish.
    const countBadge = page.locator('#insp-tools #insp-search-count')
    await expect(countBadge).toBeVisible()
    await expect(countBadge).toContainText('1 match')

    const envRows = page.locator('#insp .insp-sec .fld').filter({
      has: page.locator('.fld-h .n', { hasText: /^writeConnectionSecretToRef\.name$/ }),
    })
    await expect(envRows).toHaveCount(1)

    const dupHits = page.locator('#insp .search-hits .search-hit').filter({
      hasText: 'writeConnectionSecretToRef.name',
    })
    await expect(dupHits).toHaveCount(0)

    await expect(page.locator('#insp .empty')).toHaveCount(0)
  })
})
