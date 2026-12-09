const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors } = require('./helpers')

guardPageErrors()

test.beforeEach(async ({ request }) => {
  await resetDoc(request)
})

test.describe('CF-527: Raw-template warnbar gates missingkey=error clause on go-templating', () => {
  test('switching engine between go-templating, kcl, and python toggles missingkey=error clause', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    delete doc.spec.conventions
    delete doc.spec.templates
    const dl = doc.spec.resources.find(r => r.name === 'dead-letter')
    dl.fields.tags = { from: '', value: '', raw: '{"purpose": "dlq"}' }
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBeTruthy()

    await page.goto('/')
    await expect(page.locator('.node[data-id="work-queue"]')).toBeVisible()

    const engineSel = page.locator('#engineSel')
    const warn = page.locator('#region-output #warn')

    // Under go-templating, missingkey=error guards the raw field.
    await expect(engineSel).toHaveValue('go-templating')
    await expect(warn).toBeVisible()
    await expect(warn).toContainText('1 field uses a raw template')
    await expect(warn).toContainText('dead-letter.tags')
    await expect(warn).toContainText('raw values bypass CRD schema validation')
    await expect(warn).toContainText('missingkey=error still guards it.')

    // Switch to kcl: Composition uses function-kcl and warnbar omits missingkey=error.
    await page.click('#tabs button[data-t="comp"]')
    await engineSel.selectOption('kcl')
    await expect(page.locator('#code')).toContainText('function-kcl')
    await expect(warn).toBeVisible()
    await expect(warn).toContainText('1 field uses a raw template')
    await expect(warn).toContainText('dead-letter.tags')
    await expect(warn).toContainText('raw values bypass CRD schema validation.')
    await expect(warn).not.toContainText('missingkey=error')
    await expect(warn).not.toContainText('guards it')

    // Switch to python: Composition uses function-python and warnbar omits missingkey=error.
    await engineSel.selectOption('python')
    await expect(page.locator('#code')).toContainText('function-python')
    await expect(warn).toBeVisible()
    await expect(warn).toContainText('1 field uses a raw template')
    await expect(warn).toContainText('dead-letter.tags')
    await expect(warn).toContainText('raw values bypass CRD schema validation.')
    await expect(warn).not.toContainText('missingkey=error')
    await expect(warn).not.toContainText('guards it')

    // Switch back to go-templating: missingkey=error clause returns.
    await engineSel.selectOption('go-templating')
    await expect(page.locator('#code')).toContainText('function-go-templating')
    await expect(warn).toContainText('missingkey=error still guards it.')
  })

  test('initial load with kcl or python engine and plural raw fields omits missingkey=error', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    delete doc.spec.conventions
    delete doc.spec.templates
    doc.spec.emit = { engine: 'kcl' }
    const dl = doc.spec.resources.find(r => r.name === 'dead-letter')
    dl.fields.tags = { from: '', value: '', raw: '{"purpose": "dlq"}' }
    const wq = doc.spec.resources.find(r => r.name === 'work-queue')
    wq.fields.tags = { from: '', value: '', raw: '{"tier": "front"}' }
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBeTruthy()

    await page.goto('/')
    const warn = page.locator('#region-output #warn')
    await expect(warn).toBeVisible()
    await expect(warn).toContainText('2 fields use raw templates')
    await expect(warn).toContainText('raw values bypass CRD schema validation.')
    await expect(warn).not.toContainText('missingkey=error')
    await expect(warn).not.toContainText('guards them')
  })

  test('rejected engine switch keeps go-templating missingkey=error warning intact', async ({ page }) => {
    // Pristine doc has Go-only conventions/templates and Go raw template, so kcl is rejected.
    await page.goto('/')
    await expect(page.locator('.node[data-id="work-queue"]')).toBeVisible()

    const engineSel = page.locator('#engineSel')
    const warn = page.locator('#region-output #warn')
    await expect(warn).toContainText('missingkey=error still guards it.')

    await engineSel.selectOption('kcl')
    await expect(page.locator('#canvas-error-toast')).toBeVisible()
    await expect(engineSel).toHaveValue('go-templating')
    await expect(warn).toContainText('missingkey=error still guards it.')
  })
})
