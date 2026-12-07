const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors, dropKind, canvasSettled } = require('./helpers')

guardPageErrors()

const BLANK_DOC = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'cf508-blank' },
  spec: {
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {
        providerName: { type: 'string', required: true },
      },
    },
    resources: [],
  },
}

const S3_PROVIDER = 'ghcr.io/crossplane-contrib/provider-aws-s3:v2.7.0'
const KMS_REF_PATH = 'rule[0].applyServerSideEncryptionByDefault.kmsMasterKeyIdRef.name'

test.describe('CF-508 — Canvas card *Ref.name ports follow effective requiredness', () => {
  test.beforeEach(async ({ request }) => {
    await resetDoc(request, BLANK_DOC)
    const addProv = await request.post(ENGINE + '/api/providers', { data: { ref: S3_PROVIDER } })
    expect(addProv.ok()).toBe(true)
  })

  test('optional *Ref.name ports stay surfaced for linking without .port.req when parent *Ref is unset', async ({ page }) => {
    await page.goto('/')
    await canvasSettled(page)

    const overlay = page.locator('#examplesOverlay')
    await expect(overlay).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(overlay).toBeHidden()

    await dropKind(page, 'BucketServerSideEncryptionConfiguration', 's3.aws.m.upbound.io/v1beta1', 420, 260)

    const card = page.locator('.node[data-id="bucket-server-side-encryption-configuration"]')
    await expect(card).toBeVisible()

    const regionPort = card.locator('.port[data-path="region"]')
    const bucketRefPort = card.locator('.port[data-path="bucketRef.name"]')
    const kmsRefPort = card.locator(`.port[data-path="${KMS_REF_PATH}"]`)

    // All three ports are surfaced on the card (linking targets stay droppable)
    await expect(regionPort).toBeVisible()
    await expect(bucketRefPort).toBeVisible()
    await expect(kmsRefPort).toBeVisible()

    // Only region is effectively required when bucketRef and kmsMasterKeyIdRef are unset
    await expect(regionPort).toHaveClass(/req/)
    await expect(bucketRefPort).not.toHaveClass(/req/)
    await expect(kmsRefPort).not.toHaveClass(/req/)
    expect(await bucketRefPort.getAttribute('title')).not.toContain('required')
    expect(await kmsRefPort.getAttribute('title')).not.toContain('required')

    const reqPaths = await card.locator('.port.req').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-path'))
    )
    expect(reqPaths).toEqual(['region'])

    // Canvas .port.req agrees with Inspector effective required count
    await card.locator('.node-h').click()
    await expect(page.locator('#insp .insp-t .g')).toContainText('1 required')
  })

  test('SSE-S3 configuration using bucket (not bucketRef) keeps both *Ref.name ports optional', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    doc.spec.resources.push(
      {
        name: 'bucket',
        kind: 'Bucket',
        provider: S3_PROVIDER,
        fields: { region: { value: 'us-east-1' } },
      },
      {
        name: 'bucket-sse',
        kind: 'BucketServerSideEncryptionConfiguration',
        provider: S3_PROVIDER,
        fields: {
          region: { value: 'us-east-1' },
          bucket: { from: 'resources.bucket.status.atProvider.id' },
          'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
        },
      }
    )
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)

    await page.goto('/')
    await canvasSettled(page)

    const card = page.locator('.node[data-id="bucket-sse"]')
    await expect(card).toBeVisible()

    const reqPaths = await card.locator('.port.req').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-path'))
    )
    expect(reqPaths).toEqual(['region'])
    await expect(card.locator('.port[data-path="bucketRef.name"]')).not.toHaveClass(/req/)
    await expect(card.locator(`.port[data-path="${KMS_REF_PATH}"]`)).not.toHaveClass(/req/)

    await card.locator('.node-h').click()
    await expect(page.locator('#insp .insp-t .g')).toContainText('1 required')
  })

  test('activating a *Ref branch marks its *Ref.name port .port.req while leaving inactive *Ref branches optional', async ({ page, request }) => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    doc.spec.resources.push({
      name: 'bucket-sse',
      kind: 'BucketServerSideEncryptionConfiguration',
      provider: S3_PROVIDER,
      fields: {
        region: { value: 'us-east-1' },
        'bucketRef.namespace': { value: 'default' },
        'rule[0].applyServerSideEncryptionByDefault.sseAlgorithm': { value: 'AES256' },
      },
    })
    const put = await request.put(ENGINE + '/api/blueprint', { data: doc })
    expect(put.ok()).toBe(true)

    await page.goto('/')
    await canvasSettled(page)

    const card = page.locator('.node[data-id="bucket-sse"]')
    await expect(card).toBeVisible()

    const regionPort = card.locator('.port[data-path="region"]')
    const bucketRefPort = card.locator('.port[data-path="bucketRef.name"]')
    const kmsRefPort = card.locator(`.port[data-path="${KMS_REF_PATH}"]`)

    await expect(regionPort).toBeVisible()
    await expect(bucketRefPort).toBeVisible()
    await expect(kmsRefPort).toBeVisible()

    // bucketRef branch is active (bucketRef.namespace is set), so bucketRef.name is required;
    // kmsMasterKeyIdRef is unset even though rule[0].applyServerSideEncryptionByDefault is active.
    await expect(regionPort).toHaveClass(/req/)
    await expect(bucketRefPort).toHaveClass(/req/)
    await expect(kmsRefPort).not.toHaveClass(/req/)

    const reqPaths = await card.locator('.port.req').evaluateAll((els) =>
      els.map((el) => el.getAttribute('data-path'))
    )
    expect(reqPaths.sort()).toEqual(['bucketRef.name', 'region'])

    await card.locator('.node-h').click()
    await expect(page.locator('#insp .insp-t .g')).toContainText('2 required')
  })
})
