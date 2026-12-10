// tests/cf531-raw-snippets-preview-engine.spec.js
// CF-531: Raw editor snippets and live preview must adapt to the active engine
// (go-templating, kcl, python) instead of inserting {{ ... }} Go templates or
// calling Go-only /api/preview-expression under kcl and python.
const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors } = require('./helpers')
guardPageErrors()

async function setupEngineBlueprint(request, engine) {
  await resetDoc(request)
  const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
  delete doc.spec.conventions
  delete doc.spec.templates
  const dl = doc.spec.resources && doc.spec.resources.find(r => r.name === 'dead-letter')
  if (dl && dl.fields && dl.fields.tags) {
    delete dl.fields.tags
  }
  doc.spec.emit = { engine }
  const res = await request.put(ENGINE + '/api/blueprint', { data: doc })
  expect(res.ok()).toBeTruthy()
}

for (const engine of ['kcl', 'python']) {
  test(`under ${engine}, raw snippets emit valid non-Go expressions and commit cleanly`, async ({ page, request }) => {
    page.on('dialog', d => d.accept())
    await setupEngineBlueprint(request, engine)
    await page.goto('/')
    await page.click('.node[data-id="work-queue"] .node-h')

    const rawBtn = page.locator('#insp .fld button[data-m="r"][data-path="region"]')
    await expect(rawBtn).toBeVisible()
    await rawBtn.click()

    const textarea = page.locator('#insp .fld textarea[data-raw="region"]')
    const snippetSelect = page.locator('#insp .fld select[data-insert-snippet="region"]')
    const chips = page.locator('#insp .fld button[data-quick-snippet="region"]')
    await expect(textarea).toBeVisible()
    await expect(snippetSelect).toBeVisible()

    // No offered snippet chip or dropdown option may contain Go-template {{ ... }} syntax.
    const chipVals = await chips.evaluateAll(els => els.map(e => e.getAttribute('data-snippet-val') || ''))
    expect(chipVals.length).toBeGreaterThan(0)
    for (const v of chipVals) {
      expect(v).not.toContain('{{')
    }
    const optVals = await snippetSelect.locator('option[value]:not([value=""])').evaluateAll(els => els.map(e => e.value))
    expect(optVals.length).toBeGreaterThan(0)
    for (const v of optVals) {
      expect(v).not.toContain('{{')
    }

    // Unsupported optgroups for this engine must not be offered.
    const optGroupLabels = await snippetSelect.locator('optgroup').evaluateAll(els => els.map(e => e.label))
    expect(optGroupLabels).not.toContain('Templates')
    if (engine === 'kcl') {
      expect(optGroupLabels).not.toContain('Environment ($env)')
    }

    // Click $xr quick chip and commit (blur): must succeed with HTTP 200, not 400.
    const xrChip = page.locator('#insp .fld button[data-quick-snippet="region"]').filter({ hasText: '$xr' }).first()
    const putOk1 = page.waitForResponse(
      res => res.url().includes('/api/blueprint') && res.request().method() === 'PUT'
    )
    await xrChip.click()
    await textarea.blur()
    const resp1 = await putOk1
    expect(resp1.status()).toBe(200)

    // Select $spec.providerName from the snippet dropdown and commit cleanly.
    const paramOpt = snippetSelect.locator('option').filter({ hasText: /^\$spec\.providerName$/ }).first()
    const paramVal = await paramOpt.getAttribute('value')
    expect(paramVal).toBeTruthy()
    expect(paramVal).not.toContain('{{')
    await page.locator('#insp .fld textarea[data-raw="region"]').fill('')
    const putOk2 = page.waitForResponse(
      res => res.url().includes('/api/blueprint') && res.request().method() === 'PUT'
    )
    await page.locator('#insp .fld select[data-insert-snippet="region"]').selectOption(paramVal)
    await page.locator('#insp .fld textarea[data-raw="region"]').blur()
    const resp2 = await putOk2
    expect(resp2.status()).toBe(200)
  })

  test(`under ${engine}, live preview does not evaluate expressions via Go text/template`, async ({ page, request }) => {
    page.on('dialog', d => d.accept())
    await setupEngineBlueprint(request, engine)
    let previewCalls = 0
    page.on('request', req => {
      if (req.url().includes('/api/preview-expression')) previewCalls++
    })

    await page.goto('/')
    await page.click('.node[data-id="work-queue"] .node-h')
    await page.locator('#insp .fld button[data-m="r"][data-path="region"]').click()

    const textarea = page.locator('#insp .fld textarea[data-raw="region"]')
    const preview = page.locator('#insp .fld .expr-preview[data-preview-for="region"]')
    const expr = engine === 'kcl' ? '"dlq-for-${_xr}"' : 'f"dlq-for-{xr_name}"'
    await textarea.fill(expr)
    await page.waitForTimeout(300)

    expect(previewCalls).toBe(0)
    await expect(preview).not.toHaveClass(/\bok\b/)
  })

  test(`under ${engine}, manifest snippet dropdown still inserts structured {from: params.*} wires`, async ({ page, request }) => {
    await setupEngineBlueprint(request, engine)
    await page.goto('/')
    await page.evaluate(() => localStorage.setItem('cf-insp-view', 'manifest'))
    await page.reload()
    await page.click('.node[data-id="work-queue"] .node-h')
    await page.click('#insp button[data-manifest-edit]')

    const manifestSel = page.locator('#insp select[data-manifest-snippet]')
    await expect(manifestSel).toBeVisible()
    const paramOpt = manifestSel.locator('option').filter({ hasText: /^\$spec\.providerName$/ }).first()
    const val = await paramOpt.getAttribute('value')
    expect(val).toBe('{from: params.providerName}')
  })
}
