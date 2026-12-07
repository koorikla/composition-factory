const { test, expect } = require('@playwright/test')
const path = require('path')
const { resetDoc, ENGINE, guardPageErrors, canvasSettled, settledBox } = require('./helpers')

guardPageErrors()

const S3_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0'
const KMS_REF_PATH = 'rule[0].applyServerSideEncryptionByDefault.kmsMasterKeyIdRef.name'

function baseDoc() {
  return {
    apiVersion: 'factory.crossplane.io/v1alpha1',
    kind: 'Blueprint',
    metadata: { name: 'cf523-repro' },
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
}

async function openPickerForSse(page) {
  const paramPort = page.locator('.port[data-owner="xrd"][data-path="optBucketName"] .d')
  const paramBox = await settledBox(paramPort)
  const cardHeader = page.locator('.node[data-id="bucket-sse"] .node-h')
  const cardBox = await settledBox(cardHeader)

  await page.mouse.move(paramBox.x + paramBox.width / 2, paramBox.y + paramBox.height / 2)
  await page.mouse.down()
  await page.mouse.move(cardBox.x + cardBox.width / 2, cardBox.y + cardBox.height / 2, { steps: 5 })
  await page.mouse.up()

  const picker = page.locator('#wire-picker')
  await expect(picker).toBeVisible()
  return picker
}

test.describe('CF-523 — Unit tests for drag-to-wire solo field effective requiredness', () => {
  let dragMod

  test.beforeAll(async () => {
    const dragPath = path.resolve(__dirname, '../web-proto/js/regions/canvas/drag-to-wire.js')
    dragMod = await import(`file://${dragPath}`)
  })

  test('solo wired leaf does not self-activate optional parent branch in isFieldEffectivelyRequired or buildFieldPickerCandidates', () => {
    const specFields = [
      { path: 'region', type: 'string', required: true, requiredChain: true },
      { path: 'bucketRef.name', type: 'string', required: true, requiredChain: false },
      { path: KMS_REF_PATH, type: 'string', required: true, requiredChain: false },
    ]
    const envelopeFields = [
      { path: 'writeConnectionSecretToRef.name', type: 'string', required: true, requiredChain: false },
    ]
    const resource = {
      name: 'bucket-sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      fields: {
        region: { value: 'us-east-1' },
        'bucketRef.name': { from: 'params.optBucketName' },
        [KMS_REF_PATH]: { from: 'params.optKmsKey' },
      },
      envelope: {
        'writeConnectionSecretToRef.name': { from: 'params.optSecretName' },
      },
    }

    expect(dragMod.isFieldEffectivelyRequired(specFields[0], resource, false)).toBe(true)
    expect(dragMod.isFieldEffectivelyRequired(specFields[1], resource, false)).toBe(false)
    expect(dragMod.isFieldEffectivelyRequired(specFields[2], resource, false)).toBe(false)
    expect(dragMod.isFieldEffectivelyRequired(envelopeFields[0], resource, true)).toBe(false)

    const candidates = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'optBucketName',
      srcType: 'string',
      param: { type: 'string', required: false },
      resource,
    })
    const byKey = {}
    candidates.forEach((c) => { byKey[`${c.applyType}:${c.path}`] = c })

    expect(byKey['field:region'].required).toBe(true)
    expect(byKey['field:region'].optionalWarning).toBe(true)
    expect(byKey['field:region'].score).toBe(60)

    expect(byKey['field:bucketRef.name'].required).toBe(false)
    expect(byKey['field:bucketRef.name'].optionalWarning).toBe(false)
    expect(byKey['field:bucketRef.name'].score).toBe(20)

    expect(byKey[`field:${KMS_REF_PATH}`].required).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].optionalWarning).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].score).toBe(20)

    expect(byKey['envelope:writeConnectionSecretToRef.name'].required).toBe(false)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(false)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].score).toBe(10)
  })

  test('control: sibling under parent branch activates effective requiredness even when leaf itself is wired', () => {
    const specFields = [
      { path: 'bucketRef.name', type: 'string', required: true, requiredChain: false },
      { path: KMS_REF_PATH, type: 'string', required: true, requiredChain: false },
    ]
    const envelopeFields = [
      { path: 'writeConnectionSecretToRef.name', type: 'string', required: true, requiredChain: false },
    ]
    const resource = {
      name: 'bucket-sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      fields: {
        'bucketRef.name': { from: 'params.optBucketName' },
        'bucketRef.namespace': { value: 'default' },
        'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
        [KMS_REF_PATH]: { from: 'params.optKmsKey' },
      },
      envelope: {
        'writeConnectionSecretToRef.name': { from: 'params.optSecretName' },
        'writeConnectionSecretToRef.namespace': { value: 'default' },
      },
    }

    expect(dragMod.isFieldEffectivelyRequired(specFields[0], resource, false)).toBe(true)
    // rule[0].applyServerSideEncryptionByDefault is active, but kmsMasterKeyIdRef has no sibling set
    expect(dragMod.isFieldEffectivelyRequired(specFields[1], resource, false)).toBe(false)
    expect(dragMod.isFieldEffectivelyRequired(envelopeFields[0], resource, true)).toBe(true)

    const candidates = dragMod.buildFieldPickerCandidates(specFields, envelopeFields, '', {
      srcOwner: 'xrd',
      srcPath: 'optBucketName',
      srcType: 'string',
      param: { type: 'string', required: false },
      resource,
    })
    const byKey = {}
    candidates.forEach((c) => { byKey[`${c.applyType}:${c.path}`] = c })

    expect(byKey['field:bucketRef.name'].required).toBe(true)
    expect(byKey['field:bucketRef.name'].optionalWarning).toBe(true)
    expect(byKey['field:bucketRef.name'].score).toBe(60)

    expect(byKey[`field:${KMS_REF_PATH}`].required).toBe(false)
    expect(byKey[`field:${KMS_REF_PATH}`].optionalWarning).toBe(false)

    expect(byKey['envelope:writeConnectionSecretToRef.name'].required).toBe(true)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].optionalWarning).toBe(true)
    expect(byKey['envelope:writeConnectionSecretToRef.name'].score).toBe(40)
  })
})

test.describe('CF-523 — Canvas card ports and drag-to-wire respect solo optional *Ref.name wire', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request, baseDoc())
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: S3_PROVIDER } })
    expect(addProv.ok()).toBe(true)
  })

  test('repro: solo optional optBucketName wired to bucketRef.name has no .req, no .port-opt-warn, and no picker warning', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    doc.spec.resources.push({
      name: 'bucket-sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      provider: S3_PROVIDER,
      fields: {
        region: { value: 'us-east-1' },
        'bucketRef.name': { from: 'params.optBucketName' },
        'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
      },
    })
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)

    const genRes = await request.post(ENGINE + '/api/generate', { data: { write: false } })
    expect(genRes.ok()).toBe(true)
    const genData = await genRes.json()
    const compFile = genData.outputs.find((o) => o.path.includes('compositions/'))
    expect(compFile).toBeDefined()
    expect(compFile.body).toContain('{{- if hasKey $spec "optBucketName" }}')
    expect(compFile.body).toContain('bucketRef:')

    await page.goto('/')
    await canvasSettled(page)

    const card = page.locator('.node[data-id="bucket-sse"]')
    await expect(card).toBeVisible()

    const regionPort = card.locator('.port[data-path="region"]')
    const bucketRefPort = card.locator('.port[data-path="bucketRef.name"]')
    await expect(regionPort).toHaveClass(/req/)
    await expect(bucketRefPort).toBeVisible()
    await expect(bucketRefPort).not.toHaveClass(/req/)
    await expect(bucketRefPort).not.toHaveClass(/port-opt-warn/)
    await expect(bucketRefPort.locator('.port-warn')).toHaveCount(0)

    const title = await bucketRefPort.getAttribute('title')
    expect(title).not.toContain('optional parameter wired to required field')
    expect(title).not.toContain('required')

    const reqPaths = await card.locator('.port.req').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-path'))
    )
    expect(reqPaths).toEqual(['region'])

    await card.locator('.node-h').click()
    await expect(page.locator('#insp .insp-t .g')).toContainText('1 required')
    const inspRow = page.locator('#insp .insp-sec .fld').filter({ hasText: 'bucketRef.name' }).first()
    await expect(inspRow.locator('.rq')).toHaveCount(0)
    await expect(inspRow.locator('.wire-warn')).toHaveCount(0)

    const picker = await openPickerForSse(page)
    const search = picker.locator('#wire-picker-search')
    await search.fill('bucketRef.name')
    const bucketRefRow = picker.locator('.wire-picker-item', { hasText: 'bucketRef.name' }).first()
    await expect(bucketRefRow).toBeVisible()
    await expect(bucketRefRow.locator('.rq')).toHaveCount(0)
    await expect(bucketRefRow.locator('.wire-picker-opt-warning')).toHaveCount(0)
  })

  test('control: bucketRef.namespace alongside solo optional bucketRef.name wire marks .port.req.port-opt-warn and picker warning', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    doc.spec.resources.push({
      name: 'bucket-sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      provider: S3_PROVIDER,
      fields: {
        region: { value: 'us-east-1' },
        'bucketRef.name': { from: 'params.optBucketName' },
        'bucketRef.namespace': { value: 'default' },
        'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
      },
    })
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)

    await page.goto('/')
    await canvasSettled(page)

    const card = page.locator('.node[data-id="bucket-sse"]')
    const bucketRefPort = card.locator('.port[data-path="bucketRef.name"]')
    await expect(bucketRefPort).toHaveClass(/req/)
    await expect(bucketRefPort).toHaveClass(/port-opt-warn/)
    await expect(bucketRefPort.locator('.port-warn')).toHaveAttribute(
      'title',
      'Optional parameter wired to required field: render will omit if missing'
    )
    expect(await bucketRefPort.getAttribute('title')).toContain(
      'optional parameter wired to required field: render will omit if missing'
    )

    await card.locator('.node-h').click()
    await expect(page.locator('#insp .insp-t .g')).toContainText('2 required')

    const picker = await openPickerForSse(page)
    const search = picker.locator('#wire-picker-search')
    await search.fill('bucketRef.name')
    const bucketRefRow = picker.locator('.wire-picker-item', { hasText: 'bucketRef.name' }).first()
    await expect(bucketRefRow).toBeVisible()
    await expect(bucketRefRow.locator('.rq')).toHaveCount(1)
    await expect(bucketRefRow.locator('.wire-picker-opt-warning')).toHaveCount(1)
  })
})
