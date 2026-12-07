const { test, expect } = require('@playwright/test')
const path = require('path')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf509-blank' },
  spec: {
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {
        providerName: { type: 'string', required: true },
        optBucketName: { type: 'string', required: false },
      },
    },
    resources: [],
  },
}

const S3_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0'
const KMS_REF_PATH = 'rule[0].applyServerSideEncryptionByDefault.kmsMasterKeyIdRef.name'

test.describe('CF-509 — Unit tests for buildFieldPickerCandidates effective requiredness', () => {
  let dragMod

  test.beforeAll(async () => {
    const dragPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/drag-to-wire.js')
    dragMod = await import(`file://${dragPath}`)
  })

  test('unset parent branch clears required, optionalWarning, and requiredness score boost on spec and envelope fields', () => {
    const specFields = [
      { path: 'region', type: 'string', required: true, requiredChain: true },
      { path: 'bucketRef.name', type: 'string', required: true, requiredChain: false },
      { path: KMS_REF_PATH, type: 'string', required: true, requiredChain: false },
      { path: 'bucket', type: 'string', required: false, requiredChain: false },
    ]
    const envelopeFields = [
      { path: 'writeConnectionSecretToRef.name', type: 'string', required: true, requiredChain: false },
      { path: 'providerConfigRef.name', type: 'string', required: true, requiredChain: false },
      { path: 'providerConfigRef.kind', type: 'string', required: true, requiredChain: false },
      { path: 'managementPolicies', type: 'array', required: false, requiredChain: false },
    ]
    const ctx = {
      srcOwner: 'xrd',
      srcPath: 'optVal',
      srcType: 'string',
      param: { type: 'string', required: false },
      resource: { name: 'sse', kind: 'BucketServerSideEncryptionConfiguration', fields: {}, envelope: {} },
    }

    const candidates = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', ctx)
    const byKey = {}
    candidates.forEach((c) => { byKey[`${c.applyType}:${c.path}`] = c })

    expect(byKey['field:region'].required).toBe(true)
    expect(byKey['field:region'].optionalWarning).toBe(true)
    expect(byKey['field:region'].score).toBe(60) // 20 base + 40 required boost

    expect(byKey['field:bucketRef.name'].required).toBe(false)
    expect(byKey['field:bucketRef.name'].optionalWarning).toBe(false)
    expect(byKey['field:bucketRef.name'].score).toBe(20) // no +40 boost

    expect(byKey[`field:${KMS_REF_PATH}`].required).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].optionalWarning).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].score).toBe(20)

    expect(byKey['envelope:writeConnectionSecretToRef.name'].required).toBe(false)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(false)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].score).toBe(10) // no +30 boost

    expect(byKey['envelope:providerConfigRef.name'].required).toBe(false)
    expect(byKey['envelope:providerConfigRef.name'].optionalWarning).toBe(false)
    expect(byKey['envelope:providerConfigRef.kind'].required).toBe(false)
    expect(byKey['envelope:providerConfigRef.kind'].optionalWarning).toBe(false)
  })

  test('active parent branch restores required, optionalWarning, and score boost while inactive sibling branches stay optional', () => {
    const specFields = [
      { path: 'bucketRef.name', type: 'string', required: true, requiredChain: false },
      { path: KMS_REF_PATH, type: 'string', required: true, requiredChain: false },
    ]
    const envelopeFields = [
      { path: 'writeConnectionSecretToRef.name', type: 'string', required: true, requiredChain: false },
      { path: 'providerConfigRef.name', type: 'string', required: true, requiredChain: false },
      { path: 'providerConfigRef.kind', type: 'string', required: true, requiredChain: false },
    ]
    const ctx = {
      srcOwner: 'xrd',
      srcPath: 'optVal',
      srcType: 'string',
      param: { type: 'string', required: false },
      resource: {
        name: 'sse',
        kind: 'BucketServerSideEncryptionConfiguration',
        fields: {
          'bucketRef.namespace': { value: 'default' },
          'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
        },
        envelope: {
          'writeConnectionSecretToRef.namespace': { value: 'default' },
          'providerConfigRef.kind': { value: 'ProviderConfig' },
        },
      },
    }

    const candidates = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', ctx)
    const byKey = {}
    candidates.forEach((c) => { byKey[`${c.applyType}:${c.path}`] = c })

    expect(byKey['field:bucketRef.name'].required).toBe(true)
    expect(byKey['field:bucketRef.name'].optionalWarning).toBe(true)
    expect(byKey['field:bucketRef.name'].score).toBe(60)

    // rule[0].applyServerSideEncryptionByDefault is active, but kmsMasterKeyIdRef is still unset
    expect(byKey[`field:${KMS_REF_PATH}`].required).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].optionalWarning).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].score).toBe(20)

    // writeConnectionSecretToRef is active via sibling namespace
    expect(byKey['envelope:writeConnectionSecretToRef.name'].required).toBe(true)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(true)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].score).toBe(40)

    // providerConfigRef.name stays auto-defaulted when unset even if providerConfigRef.kind is set
    expect(byKey['envelope:providerConfigRef.name'].required).toBe(false)
    expect(byKey['envelope:providerConfigRef.name'].optionalWarning).toBe(false)
    // providerConfigRef.kind itself has an explicit entry so isAuto is false
    expect(byKey['envelope:providerConfigRef.kind'].required).toBe(true)
    expect(byKey['envelope:providerConfigRef.kind'].optionalWarning).toBe(true)
  })
})

async function openPickerForSse(page) {
  const paramPort = page.locator('.port[data-owner="xrd"][data-path="optBucketName"] .d')
  const paramBox = await settledBox(paramPort)
  const cardHeader = page.locator('.node[data-id="sse"] .node-h')
  const cardBox = await settledBox(cardHeader)

  await page.mouse.move(paramBox.x + paramBox.width / 2, paramBox.y + paramBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(cardBox.x + cardBox.width / 2, cardBox.y + cardBox.height / 2, { steps: 5 })
  await page.mouse.up()

  const picker = page.locator('#wire-picker')
  await expect(picker).toBeVisible()
  return picker
}

test.describe('CF-509 — Drag-to-wire field picker respects effective requiredness', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request, BLANK_DOC)
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: S3_PROVIDER } })
    expect(addProv.ok()).toBe(true)
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    doc.spec.resources.push({
      name: 'sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      provider: S3_PROVIDER,
      fields: {},
    })
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)
  })

  test('literal repro: optional nested *Ref.name and unset envelope fields have no REQ badge, no optional->req badge, and no confirm dialog', async ({ page, request }) => {
    const dialogs = []
    page.on('dialog', async (dialog) => {
      dialogs.push(dialog.message())
      await dialog.dismiss()
    })

    await page.goto('/')
    await canvasSettled(page)

    const picker = await openPickerForSse(page)
    const search = picker.locator('#wire-picker-search')

    // 1. Check genuinely required field still shows REQ + optional -> req
    await search.fill('region')
    const regionRow = picker.locator('.wire-picker-item', { hasText: /^region/ }).first()
    await expect(regionRow).toBeVisible()
    await expect(regionRow.locator('.rq')).toHaveCount(1)
    await expect(regionRow.locator('.wire-picker-opt-warning')).toHaveCount(1)

    // 2. Check kmsMasterKeyIdRef.name has no REQ or optional -> req
    await search.fill('kmsMasterKeyIdRef.name')
    const kmsRow = picker.locator('.wire-picker-item', { hasText: KMS_REF_PATH }).first()
    await expect(kmsRow).toBeVisible()
    await expect(kmsRow.locator('.rq')).toHaveCount(0)
    await expect(kmsRow.locator('.wire-picker-opt-warning')).toHaveCount(0)

    // 3. Check unset envelope writeConnectionSecretToRef.name has no REQ or optional -> req
    await search.fill('writeConnectionSecretToRef.name')
    const secretRow = picker.locator('.wire-picker-item', { hasText: 'envelope.writeConnectionSecretToRef.name' }).first()
    await expect(secretRow).toBeVisible()
    await expect(secretRow.locator('.rq')).toHaveCount(0)
    await expect(secretRow.locator('.wire-picker-opt-warning')).toHaveCount(0)

    // 4. Literal repro target: bucketRef.name shows no REQ, no optional -> req, and wires cleanly without confirm
    await search.fill('bucketRef.name')
    const bucketRefRow = picker.locator('.wire-picker-item', { hasText: 'bucketRef.name' }).first()
    await expect(bucketRefRow).toBeVisible()
    await expect(bucketRefRow.locator('.rq')).toHaveCount(0)
    await expect(bucketRefRow.locator('.wire-picker-opt-warning')).toHaveCount(0)

    await bucketRefRow.click()
    await expect(picker).toBeHidden()
    expect(dialogs).toEqual([])

    await expect.poll(async () => {
      const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
      const sse = doc.spec.resources.find((r) => r.name === 'sse')
      return {
        from: sse?.fields?.['bucketRef.name']?.from,
        paramRequired: doc.spec.xrd.parameters.optBucketName.required,
      }
    }).toEqual({
      from: 'params.optBucketName',
      paramRequired: false,
    })
  })

  test('active parent branch marks nested *Ref.name as required and warns when wiring optional parameter', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    const sse = doc.spec.resources.find((r) => r.name === 'sse')
    sse.fields = {
      'bucketRef.namespace': { value: 'default' },
      'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
    }
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)

    const dialogs = []
    page.on('dialog', async (dialog) => {
      dialogs.push(dialog.message())
      await dialog.accept()
    })

    await page.goto('/')
    await canvasSettled(page)

    const picker = await openPickerForSse(page)
    const search = picker.locator('#wire-picker-search')

    // kmsMasterKeyIdRef is still unset even though rule[0].applyServerSideEncryptionByDefault is active
    await search.fill('kmsMasterKeyIdRef.name')
    const kmsRow = picker.locator('.wire-picker-item', { hasText: KMS_REF_PATH }).first()
    await expect(kmsRow).toBeVisible()
    await expect(kmsRow.locator('.rq')).toHaveCount(0)
    await expect(kmsRow.locator('.wire-picker-opt-warning')).toHaveCount(0)

    // bucketRef is active via bucketRef.namespace -> bucketRef.name IS effectively required
    await search.fill('bucketRef.name')
    const bucketRefRow = picker.locator('.wire-picker-item', { hasText: 'bucketRef.name' }).first()
    await expect(bucketRefRow).toBeVisible()
    await expect(bucketRefRow.locator('.rq')).toHaveCount(1)
    await expect(bucketRefRow.locator('.wire-picker-opt-warning')).toHaveCount(1)

    await bucketRefRow.click()
    await expect(picker).toBeHidden()
    expect(dialogs.length).toBe(1)
    expect(dialogs[0]).toContain("Parameter '$optBucketName' is optional, but 'bucketRef.name' is required.")

    await expect.poll(async () => {
      const updated = await (await request.get(ENGINE + '/api/blueprint')).json()
      const updatedSse = updated.spec.resources.find((r) => r.name === 'sse')
      return {
        from: updatedSse?.fields?.['bucketRef.name']?.from,
        paramRequired: updated.spec.xrd.parameters.optBucketName.required,
      }
    }).toEqual({
      from: 'params.optBucketName',
      paramRequired: true,
    })
  })
})
