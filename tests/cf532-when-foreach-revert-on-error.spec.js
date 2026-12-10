// tests/cf532-when-foreach-revert-on-error.spec.js
// CF-532: Inspector WHEN and FOR EACH selects must revert to persisted blueprint
// state when PUT /api/blueprint rejects (HTTP 400).
const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors } = require('./helpers')
guardPageErrors()

test.beforeEach(async ({ request }) => {
  await resetDoc(request)
  const addBool = await request.post(ENGINE + '/api/blueprint/parameters', {
    data: { name: 'optFlag', parameter: { type: 'boolean', required: false } },
  })
  expect(addBool.ok()).toBeTruthy()
  const addInt = await request.post(ENGINE + '/api/blueprint/parameters', {
    data: { name: 'optCount', parameter: { type: 'integer', required: false } },
  })
  expect(addInt.ok()).toBeTruthy()
})

test('WHEN select reverts to persisted value after HTTP 400 rejection', async ({ page, request }) => {
  await page.goto('/')
  await page.click('.node[data-id="dead-letter"] .node-h')

  const whenSel = page.locator('#insp select[data-when-param="dead-letter"]')
  await expect(whenSel).toBeVisible()

  const putErrPromise = page.waitForResponse(
    res => res.url().includes('/api/blueprint') && res.request().method() === 'PUT' && res.status() === 400
  )
  await whenSel.selectOption('params.optFlag')
  const resp = await putErrPromise
  expect(resp.status()).toBe(400)

  await expect(whenSel).toHaveValue('')
  const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
  expect(doc.spec.resources.find(r => r.name === 'dead-letter').when || '').toBe('')
})

test('WHEN select reverts to prior valid rule when new choice returns HTTP 400', async ({ page }) => {
  await page.goto('/')
  await page.click('.node[data-id="dead-letter"] .node-h')

  const whenSel = page.locator('#insp select[data-when-param="dead-letter"]')
  await whenSel.selectOption('params.region')
  await expect(page.locator('#insp select[data-when-val="dead-letter"]')).toHaveValue('eu-north-1')

  const putErrPromise = page.waitForResponse(
    res => res.url().includes('/api/blueprint') && res.request().method() === 'PUT' && res.status() === 400
  )
  await whenSel.selectOption('params.optFlag')
  const resp = await putErrPromise
  expect(resp.status()).toBe(400)

  await expect(whenSel).toHaveValue('params.region')
  await expect(page.locator('#insp select[data-when-val="dead-letter"]')).toHaveValue('eu-north-1')
})

test('FOR EACH select reverts to persisted value after HTTP 400 rejection', async ({ page, request }) => {
  await page.goto('/')
  await page.click('.node[data-id="dead-letter"] .node-h')

  const forEachSel = page.locator('#insp select[data-foreach="dead-letter"]')
  await expect(forEachSel).toBeVisible()

  const putErrPromise = page.waitForResponse(
    res => res.url().includes('/api/blueprint') && res.request().method() === 'PUT' && res.status() === 400
  )
  await forEachSel.selectOption('params.optCount')
  const resp = await putErrPromise
  expect(resp.status()).toBe(400)

  await expect(forEachSel).toHaveValue('')
  const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
  expect(doc.spec.resources.find(r => r.name === 'dead-letter').forEach || '').toBe('')
})
