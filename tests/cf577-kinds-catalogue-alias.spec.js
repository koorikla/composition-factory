// CF-577 — Searching KINDS by a catalogue alias for an installed provider
// surfaces the aliased CRD kind instead of showing the empty "Add a provider
// in SOURCES" dead end.
const { test, expect } = require('@playwright/test')
const { resetDoc, guardPageErrors } = require('./helpers')
guardPageErrors()

test.beforeEach(async ({ request }) => {
  await resetDoc(request)
})

test('searching KINDS by catalogue alias for an already-installed provider surfaces the aliased kind', async ({ page, request }) => {
  // provider-aws-sqs is already installed in pristine-doc.json; its CRD kind is
  // Queue (group sqs.aws.m.upbound.io) and its catalogue alias is SQSQueue -> Queue.
  const apiRes = await request.get('/api/kinds?q=sqsqueue')
  expect(apiRes.status()).toBe(200)
  const body = await apiRes.json()
  expect((body.kinds || []).some(k => k.kind === 'Queue' && /provider-aws-sqs/.test(k.provider || ''))).toBe(true)

  await page.goto('/')
  await page.click('#rtabs button[data-r="kinds"]')

  const searchInput = page.locator('#psearch')
  await expect(searchInput).toBeVisible()
  await Promise.all([
    page.waitForResponse(r => r.url().includes('/api/kinds') && r.url().includes('q=sqsqueue') && r.status() === 200),
    searchInput.fill('sqsqueue'),
  ])

  const queueRow = page.locator('#lrail .kind[data-kind="Queue"]').first()
  await expect(queueRow).toBeVisible()
  await expect(queueRow).toContainText('alias: SQSQueue')
  await expect(page.locator('#lrail .empty')).toHaveCount(0)
})

test('installing a provider in SOURCES then searching KINDS by its catalogue alias surfaces the aliased kind', async ({ page, request }) => {
  await page.goto('/')

  // 1. Open SOURCES, search s3, and add provider-aws-s3
  await page.click('#rtabs button[data-r="src"]')
  const catSearch = page.locator('#cat-search')
  await expect(catSearch).toBeVisible()
  await catSearch.fill('s3')

  const s3CatRow = page.locator('#lrail .cat-row', { hasText: 'provider-aws-s3' }).first()
  await expect(s3CatRow).toBeVisible({ timeout: 10000 })
  await s3CatRow.locator('button.cat-add').click()
  await expect(s3CatRow.locator('.pill', { hasText: /Installed/i })).toBeVisible({ timeout: 15000 })

  // 2. Switch to KINDS and search by catalogue alias "s3bucket" (alias for Bucket)
  await page.click('#rtabs button[data-r="kinds"]')
  const searchInput = page.locator('#psearch')
  await expect(searchInput).toBeVisible()
  await Promise.all([
    page.waitForResponse(r => r.url().includes('/api/kinds') && r.url().includes('q=s3bucket') && r.status() === 200),
    searchInput.fill('s3bucket'),
  ])

  const bucketRow = page.locator('#lrail .kind[data-kind="Bucket"]').first()
  await expect(bucketRow).toBeVisible()
  await expect(bucketRow).toContainText('alias: S3Bucket')
  await expect(page.locator('#lrail .empty')).toHaveCount(0)

  const apiRes = await request.get('/api/kinds?q=s3bucket')
  expect(apiRes.status()).toBe(200)
  const body = await apiRes.json()
  expect((body.kinds || []).some(k => k.kind === 'Bucket' && /provider-aws-s3/.test(k.provider || ''))).toBe(true)
})
