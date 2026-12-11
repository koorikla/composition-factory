const { test, expect } = require('@playwright/test')
const path = require('path')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const S3_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0'

async function loadStarter(page, id, waitNodeId) {
  await page.goto('/')
  await canvasSettled(page)
  await page.click('#examplesBtn')
  await expect(page.locator('#examplesOverlay')).toBeVisible()
  await page.locator(`button[data-load-id="${id}"]`).click()
  await expect(page.locator('#examplesOverlay')).toBeHidden()
  await expect(page.locator(`.node[data-id="${waitNodeId}"]`)).toBeVisible({ timeout: 15000 })
  await canvasSettled(page)
}

test.describe('CF-567 — Defaulted XRD parameter presence checks (unit)', () => {
  let dragMod

  test.beforeAll(async () => {
    const dragPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/drag-to-wire.js')
    dragMod = await import(`file://${dragPath}`)
  })

  test('buildFieldPickerCandidates treats defaulted XRD params and required-ancestor defaulted leaves as present', () => {
    const specFields = [
      { path: 'region', type: 'string', required: true, requiredChain: true },
    ]
    const envelopeFields = [
      { path: 'writeConnectionSecretToRef.name', type: 'string', required: true, requiredChain: false },
    ]
    const resource = {
      name: 'bucket',
      kind: 'Bucket',
      fields: {},
      envelope: {
        'writeConnectionSecretToRef.namespace': { value: 'default' },
      },
    }

    // Top-level parameter with non-empty default (required: false) -> guaranteed present
    const defaultedTop = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'region',
      srcType: 'string',
      param: { type: 'string', required: false, default: 'eu-north-1' },
      resource,
      blueprint: {
        spec: {
          xrd: {
            parameters: {
              region: { type: 'string', required: false, default: 'eu-north-1' },
            },
          },
        },
      },
    })
    const topByKey = Object.fromEntries(defaultedTop.map((c) => [`${c.applyType}:${c.path}`, c]))
    expect(topByKey['field:region'].required).toBe(true)
    expect(topByKey['field:region'].optionalWarning).toBe(false)
    expect(topByKey['envelope:writeConnectionSecretToRef.name'].required).toBe(true)
    expect(topByKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(false)

    // Falsy-looking non-empty defaults ("false", "0") -> guaranteed present
    const falsyStrDefault = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'flag',
      srcType: 'string',
      param: { type: 'string', required: false, default: '0' },
      resource,
    })
    const falsyByKey = Object.fromEntries(falsyStrDefault.map((c) => [`${c.applyType}:${c.path}`, c]))
    expect(falsyByKey['field:region'].optionalWarning).toBe(false)

    // Nested defaulted leaf under required parent -> guaranteed present
    const reqParentLeaf = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'reqObj.defaultedLeaf',
      srcType: 'string',
      resource,
      blueprint: {
        spec: {
          xrd: {
            parameters: {
              reqObj: {
                type: 'object',
                required: true,
                properties: {
                  defaultedLeaf: { type: 'string', required: false, default: 'us-east-1' },
                },
              },
            },
          },
        },
      },
    })
    const reqLeafByKey = Object.fromEntries(reqParentLeaf.map((c) => [`${c.applyType}:${c.path}`, c]))
    expect(reqLeafByKey['field:region'].optionalWarning).toBe(false)

    // Control: nested defaulted leaf under optional parent without default -> MUST warn
    const optParentLeaf = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'optObj.defaultedLeaf',
      srcType: 'string',
      resource,
      blueprint: {
        spec: {
          xrd: {
            parameters: {
              optObj: {
                type: 'object',
                required: false,
                properties: {
                  defaultedLeaf: { type: 'string', required: false, default: 'us-east-1' },
                },
              },
            },
          },
        },
      },
    })
    const optLeafByKey = Object.fromEntries(optParentLeaf.map((c) => [`${c.applyType}:${c.path}`, c]))
    expect(optLeafByKey['field:region'].required).toBe(true)
    expect(optLeafByKey['field:region'].optionalWarning).toBe(true)
    expect(optLeafByKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(true)

    // Control: optional param with empty default -> MUST warn
    const emptyDefault = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'region',
      srcType: 'string',
      param: { type: 'string', required: false, default: '' },
      resource,
    })
    const emptyByKey = Object.fromEntries(emptyDefault.map((c) => [`${c.applyType}:${c.path}`, c]))
    expect(emptyByKey['field:region'].optionalWarning).toBe(true)
  })
})

test.describe('CF-567 — Canvas, Inspector, and drag-to-wire with defaulted XRD parameters', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request)
  })

  test('repro: s3-bucket starter produces 0 warnings across generate, canvas ports, inspector, and drag-to-wire', async ({ page, request }) => {
    await loadStarter(page, 's3-bucket', 'bucket')

    // 1. Backend /api/generate returns 0 warnings
    const genRes = await request.post(ENGINE + '/api/generate', { data: { write: false } })
    expect(genRes.ok()).toBe(true)
    const genData = await genRes.json()
    expect(genData.warnings || []).toEqual([])

    // Ensure schemas have rendered onto all 3 resource cards before checking warnings
    for (const resName of ['bucket', 'versioning', 'public-access-block']) {
      const regionPort = page.locator(`.node[data-id="${resName}"] .port[data-path="region"]`)
      await expect(regionPort).toHaveClass(/req/, { timeout: 10000 })
      await expect(regionPort).not.toHaveClass(/port-opt-warn/)
      await expect(regionPort.locator('.port-warn')).toHaveCount(0)
      const title = await regionPort.getAttribute('title')
      expect(title).not.toContain('optional parameter wired to required field')
    }
    await expect(page.locator('.port-opt-warn')).toHaveCount(0)

    // 2. Inspector bound chip and wire select for bucket.region show no warning or (optional → req)
    await page.click('.node[data-id="bucket"] .node-h')
    await page.click('#vseg button[data-view="fields"]')
    const regionRow = page.locator('#insp .fld').filter({ has: page.locator('.fld-h .n[title="region"]') }).first()
    await expect(regionRow.locator('.rq')).toHaveCount(1)
    await expect(regionRow.locator('.bound .src')).toHaveText('params.region')
    await expect(regionRow.locator('.wire-warn')).toHaveCount(0)

    await regionRow.locator('button[data-m="w"]').click()
    const wireSel = regionRow.locator('select[data-wire="region"]')
    await expect(wireSel).toBeVisible()
    await expect(wireSel.locator('option[value="params.region"]')).not.toContainText('optional → req')
    await expect(regionRow.locator('.wire-warn')).toHaveCount(0)

    // Selecting params.region from dropdown must not inject .wire-warn
    await wireSel.selectOption('params.region')
    await expect(regionRow.locator('.wire-warn')).toHaveCount(0)

    // 3. Drag-to-wire from $region to bucket shows no optional → req badge and no confirm dialog
    let dialogCount = 0
    page.on('dialog', async (dialog) => {
      dialogCount++
      await dialog.dismiss()
    })

    const paramPort = page.locator('.port[data-owner="xrd"][data-path="region"] .d')
    const paramBox = await settledBox(paramPort)
    const cardHeader = page.locator('.node[data-id="bucket"] .node-h')
    const cardBox = await settledBox(cardHeader)

    await page.mouse.move(paramBox.x + paramBox.width / 2, paramBox.y + paramBox.height / 2)
    await page.mouse.down()
    await page.mouse.move(cardBox.x + cardBox.width / 2, cardBox.y + cardBox.height / 2, { steps: 5 })
    await page.mouse.up()

    const picker = page.locator('#wire-picker')
    await expect(picker).toBeVisible()
    await picker.locator('#wire-picker-search').fill('region')
    const regionItem = picker.locator('.wire-picker-item', { hasText: 'region' }).first()
    await expect(regionItem).toBeVisible()
    await expect(regionItem.locator('.rq')).toHaveCount(1)
    await expect(regionItem.locator('.wire-picker-opt-warning')).toHaveCount(0)

    await regionItem.click()
    await expect(picker).toBeHidden()
    expect(dialogCount).toBe(0)
  })

  test('repro: k8s-cronjob starter produces 0 warnings across generate and canvas ports', async ({ page, request }) => {
    await loadStarter(page, 'k8s-cronjob', 'cron')

    const genRes = await request.post(ENGINE + '/api/generate', { data: { write: false } })
    expect(genRes.ok()).toBe(true)
    const genData = await genRes.json()
    expect(genData.warnings || []).toEqual([])

    const schedulePort = page.locator('.node[data-id="cron"] .port[data-path="spec.schedule"]')
    await expect(schedulePort).toHaveClass(/req/, { timeout: 10000 })
    await expect(schedulePort).not.toHaveClass(/port-opt-warn/)
    await expect(page.locator('.port-opt-warn')).toHaveCount(0)
  })

  test('nested defaulted leaf respects ancestor requiredness across canvas, inspector, and wire select', async ({ page, request }) => {
    const doc = {
      apiVersion: 'factory.crossplane.io/v1alpha1',
      kind: 'Blueprint',
      metadata: { name: 'cf567-nested' },
      spec: {
        sources: [{ provider: S3_PROVIDER }],
        xrd: {
          group: 'platform.example.org',
          kind: 'XBucket',
          plural: 'xbuckets',
          version: 'v1alpha1',
          scope: 'Namespaced',
          parameters: {
            providerName: { type: 'string', required: true },
            reqObj: {
              type: 'object',
              required: true,
              properties: {
                defaultedLeaf: { type: 'string', required: false, default: 'eu-north-1' },
              },
            },
            optObj: {
              type: 'object',
              required: false,
              properties: {
                defaultedLeaf: { type: 'string', required: false, default: 'eu-north-1' },
              },
            },
            optEmptyDefault: { type: 'string', required: false, default: '' },
          },
        },
        resources: [
          {
            name: 'bucket-ok',
            kind: 'Bucket',
            provider: S3_PROVIDER,
            fields: {
              region: { from: 'params.reqObj.defaultedLeaf' },
            },
            envelope: {
              'providerConfigRef.kind': { value: 'ProviderConfig' },
              'providerConfigRef.name': { from: 'params.reqObj.defaultedLeaf' },
            },
          },
          {
            name: 'bucket-warn',
            kind: 'Bucket',
            provider: S3_PROVIDER,
            fields: {
              region: { from: 'params.optObj.defaultedLeaf' },
            },
            envelope: {
              'providerConfigRef.kind': { value: 'ProviderConfig' },
              'providerConfigRef.name': { from: 'params.optObj.defaultedLeaf' },
            },
          },
        ],
      },
    }
    await resetDoc(request, doc)
    await page.goto('/')
    await canvasSettled(page)

    // Required parent + defaulted leaf: NO port warning
    const okRegionPort = page.locator('.node[data-id="bucket-ok"] .port[data-path="region"]')
    const okEnvPort = page.locator('.node[data-id="bucket-ok"] .port[data-path="envelope.providerConfigRef.name"]')
    await expect(okRegionPort).toHaveClass(/req/, { timeout: 10000 })
    await expect(okRegionPort).not.toHaveClass(/port-opt-warn/)
    await expect(okEnvPort).toHaveClass(/req/)
    await expect(okEnvPort).not.toHaveClass(/port-opt-warn/)

    // Optional parent without default + defaulted leaf: MUST show port warning
    const warnRegionPort = page.locator('.node[data-id="bucket-warn"] .port[data-path="region"]')
    const warnEnvPort = page.locator('.node[data-id="bucket-warn"] .port[data-path="envelope.providerConfigRef.name"]')
    await expect(warnRegionPort).toHaveClass(/port-opt-warn/)
    await expect(warnRegionPort.locator('.port-warn')).toBeVisible()
    await expect(warnEnvPort).toHaveClass(/port-opt-warn/)

    // Inspector for bucket-ok: no .wire-warn and no (optional → req) for reqObj.defaultedLeaf
    await page.click('.node[data-id="bucket-ok"] .node-h')
    await page.click('#vseg button[data-view="fields"]')

    const okRow = page.locator('#insp .fld').filter({ has: page.locator('.fld-h .n[title="region"]') }).first()
    await expect(okRow.locator('.rq')).toHaveCount(1)
    await expect(okRow.locator('.wire-warn')).toHaveCount(0)

    await okRow.locator('button[data-m="w"]').click()
    const okSel = okRow.locator('select[data-wire="region"]')
    await expect(okSel.locator('option[value="params.reqObj.defaultedLeaf"]')).not.toContainText('optional → req')
    await expect(okSel.locator('option[value="params.optObj.defaultedLeaf"]')).toContainText('optional → req')
    await expect(okSel.locator('option[value="params.optEmptyDefault"]')).toContainText('optional → req')
    await expect(okRow.locator('.wire-warn')).toHaveCount(0)

    // Switching wire select on bucket-ok to optObj.defaultedLeaf (via events.js) must warn immediately
    await okSel.selectOption('params.optObj.defaultedLeaf')
    await expect(okRow.locator('.wire-warn')).toHaveCount(1)
    await expect(okRow.locator('.wire-warn')).toContainText('optional param into required field')

    // Envelope wire select on bucket-ok: check both reqObj.defaultedLeaf and optObj.defaultedLeaf
    const okEnvRow = page.locator('#insp .insp-sec .fld').filter({ has: page.locator('.fld-h .n[title="providerConfigRef.name"]') }).first()
    await expect(okEnvRow.locator('.rq')).toHaveCount(1)
    await expect(okEnvRow.locator('.wire-warn')).toHaveCount(0)
    await okEnvRow.locator('button[data-m="w"]').click()
    const okEnvSel = okEnvRow.locator('select[data-env-wire="providerConfigRef.name"]')
    await expect(okEnvSel.locator('option[value="params.reqObj.defaultedLeaf"]')).not.toContainText('optional → req')
    await expect(okEnvSel.locator('option[value="params.optObj.defaultedLeaf"]')).toContainText('optional → req')
    await okEnvSel.selectOption('params.optObj.defaultedLeaf')
    await expect(okEnvRow.locator('.wire-warn')).toHaveCount(1)

    // Inspector for bucket-warn: bound chip MUST show .wire-warn
    await page.click('.node[data-id="bucket-warn"] .node-h')
    const warnRow = page.locator('#insp .fld').filter({ has: page.locator('.fld-h .n[title="region"]') }).first()
    await expect(warnRow.locator('.rq')).toHaveCount(1)
    await expect(warnRow.locator('.wire-warn')).toHaveCount(1)
    await expect(warnRow.locator('.wire-warn')).toContainText('optional param into required field')
  })
})
