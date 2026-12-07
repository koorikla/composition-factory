// CF-522 — Catalogue search must distinguish non-CRD aliases from actual CRD kinds
// Contract: Engine/service/resource aliases (e.g. "Postgres" on provider-aws-rds)
// must not be labeled as "Matches kind: Postgres" in API responses or UI captions,
// and when mapped to a real CRD kind (e.g. "Instance"), the real kind is surfaced
// alongside the alias.
const { test, expect } = require('@playwright/test')
const { resetDoc, guardPageErrors } = require('./helpers')
guardPageErrors()

test.beforeEach(async ({ request }) => {
  await resetDoc(request)
})

test('API and KINDS tab distinguish service/engine alias Postgres from real CRD kinds', async ({ page, request }) => {
  const apiRes = await request.get('/api/catalogue?q=postgres')
  expect(apiRes.status()).toBe(200)
  const body = await apiRes.json()
  const rds = (body.providers || []).find(p => p.name === 'provider-aws-rds')
  expect(rds).toBeTruthy()
  expect(rds.matchedKind || '').toBe('')
  expect(rds.matchedAlias).toBe('Postgres')
  expect(rds.matchedAliasKind).toBe('Instance')

  const gcpSql = (body.providers || []).find(p => p.name === 'provider-gcp-sql')
  expect(gcpSql).toBeTruthy()
  expect(gcpSql.matchedKind || '').toBe('')
  expect(gcpSql.matchedAlias).toBe('Postgres')
  expect(gcpSql.matchedAliasKind).toBe('DatabaseInstance')

  await page.goto('/')
  await page.click('#rtabs button[data-r="kinds"]')

  const searchInput = page.locator('#psearch')
  await expect(searchInput).toBeVisible()
  await searchInput.fill('postgres')

  const rdsRow = page.locator('#lrail .cat-row', { hasText: 'provider-aws-rds' }).first()
  await expect(rdsRow).toBeVisible()
  const rdsReason = rdsRow.locator('.cat-match-reason')
  await expect(rdsReason).toBeVisible()
  await expect(rdsReason).not.toHaveText(/^Matches kind:/)
  await expect(rdsReason).toHaveText('Matches alias: Postgres (kind: Instance)')

  const gcpRow = page.locator('#lrail .cat-row', { hasText: 'provider-gcp-sql' }).first()
  await expect(gcpRow).toBeVisible()
  const gcpReason = gcpRow.locator('.cat-match-reason')
  await expect(gcpReason).toBeVisible()
  await expect(gcpReason).not.toHaveText(/^Matches kind:/)
  await expect(gcpReason).toHaveText('Matches alias: Postgres (kind: DatabaseInstance)')

  for (const reason of [rdsReason, gcpReason]) {
    const { clientWidth, scrollWidth } = await reason.evaluate(el => ({
      clientWidth: el.clientWidth,
      scrollWidth: el.scrollWidth
    }))
    expect(clientWidth).toBeGreaterThan(0)
    expect(scrollWidth).toBeLessThanOrEqual(clientWidth)
  }
})

test('installing provider-aws-rds from KINDS postgres search keeps alias kind caption without claiming kind Postgres', async ({ page }) => {
  let installed = false
  await page.route('**/api/providers', async (route) => {
    const req = route.request()
    if (req.method() === 'POST') {
      installed = true
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ provider: { ref: 'ghcr.io/crossplane-contrib/provider-aws-rds:v2.7.0', kinds: 44, status: 'ready' } })
      })
      return
    }
    if (req.method() === 'GET') {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          providers: installed
            ? [{ ref: 'ghcr.io/crossplane-contrib/provider-aws-rds:v2.7.0', kinds: 44, status: 'ready' }]
            : []
        })
      })
      return
    }
    await route.continue()
  })
  await page.route('**/api/blueprint', async (route) => {
    if (route.request().method() === 'GET' && installed) {
      const resp = await route.fetch()
      const doc = await resp.json()
      doc.spec = doc.spec || {}
      doc.spec.sources = [{ provider: 'ghcr.io/crossplane-contrib/provider-aws-rds:v2.7.0' }]
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(doc) })
      return
    }
    await route.continue()
  })

  await page.goto('/')
  await page.click('#rtabs button[data-r="kinds"]')
  await page.locator('#psearch').fill('postgres')

  const rdsRow = page.locator('#lrail .cat-row', { hasText: 'provider-aws-rds' }).first()
  await expect(rdsRow).toBeVisible()
  await rdsRow.locator('button.cat-add').click()

  await expect(rdsRow).toContainText('Installed · 44 kinds')
  const rdsReason = rdsRow.locator('.cat-match-reason')
  await expect(rdsReason).toHaveText('Matches alias: Postgres (kind: Instance)')
})

test('SOURCES tab catalogue search distinguishes service/engine alias Postgres from real CRD kinds', async ({ page }) => {
  await page.goto('/')
  await page.click('#rtabs button[data-r="src"]')

  const searchInput = page.locator('#cat-search')
  await expect(searchInput).toBeVisible()
  await searchInput.fill('postgres')

  const rdsRow = page.locator('#lrail .cat-row', { hasText: 'provider-aws-rds' }).first()
  await expect(rdsRow).toBeVisible()
  const rdsReason = rdsRow.locator('.cat-match-reason')
  await expect(rdsReason).toBeVisible()
  await expect(rdsReason).not.toHaveText(/^Matches kind:/)
  await expect(rdsReason).toHaveText('Matches alias: Postgres (kind: Instance)')

  const gcpRow = page.locator('#lrail .cat-row', { hasText: 'provider-gcp-sql' }).first()
  await expect(gcpRow).toBeVisible()
  const gcpReason = gcpRow.locator('.cat-match-reason')
  await expect(gcpReason).toBeVisible()
  await expect(gcpReason).not.toHaveText(/^Matches kind:/)
  await expect(gcpReason).toHaveText('Matches alias: Postgres (kind: DatabaseInstance)')

  for (const reason of [rdsReason, gcpReason]) {
    const { clientWidth, scrollWidth } = await reason.evaluate(el => ({
      clientWidth: el.clientWidth,
      scrollWidth: el.scrollWidth
    }))
    expect(clientWidth).toBeGreaterThan(0)
    expect(scrollWidth).toBeLessThanOrEqual(clientWidth)
  }
})

test('actual CRD kind matches still show Matches kind caption', async ({ page }) => {
  await page.goto('/')
  await page.click('#rtabs button[data-r="src"]')

  const searchInput = page.locator('#cat-search')
  await expect(searchInput).toBeVisible()
  await searchInput.fill('databaseinstance')

  const gcpRow = page.locator('#lrail .cat-row', { hasText: 'provider-gcp-sql' }).first()
  await expect(gcpRow).toBeVisible()
  const gcpReason = gcpRow.locator('.cat-match-reason')
  await expect(gcpReason).toBeVisible()
  await expect(gcpReason).toHaveText('Matches kind: DatabaseInstance')
})
