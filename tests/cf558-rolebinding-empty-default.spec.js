const { test, expect } = require('@playwright/test')
const { resetDoc, ENGINE, guardPageErrors, dropKind, canvasSettled } = require('./helpers')

guardPageErrors()

test.beforeEach(async ({ request }) => {
  await resetDoc(request)
})

test('dropping RoleBinding onto canvas scaffolds non-empty required fields without 400 error', async ({ page, request }) => {
  // Confirm the backend schema actually reports default: "" on RoleBinding required fields
  const fieldsResp = await request.get(
    ENGINE + '/api/kinds/rbac.authorization.k8s.io%2Fv1/RoleBinding/fields?required_only=true'
  )
  expect(fieldsResp.status()).toBe(200)
  const fieldsBody = await fieldsResp.json()
  const roleRefApiGroup = (fieldsBody.fields || []).find((f) => f.path === 'roleRef.apiGroup')
  expect(roleRefApiGroup).toBeTruthy()
  expect(roleRefApiGroup.default).toBe('')

  await page.goto('/')
  await canvasSettled(page)

  const putPromise = page.waitForResponse(
    (res) => res.request().method() === 'PUT' && res.url().includes('/api/blueprint')
  )
  await dropKind(page, 'RoleBinding', 'rbac.authorization.k8s.io/v1', 420, 280)
  const putRes = await putPromise
  expect(putRes.status()).toBe(200)

  const card = page.locator('.node[data-id="role-binding"]')
  await expect(card).toBeVisible({ timeout: 10000 })

  await expect.poll(async () => {
    const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
    return (doc.spec.resources || []).find((r) => r.name === 'role-binding') || null
  }).toBeTruthy()

  const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
  const rb = doc.spec.resources.find((r) => r.name === 'role-binding')
  expect(rb.fields['roleRef.apiGroup']).toBeTruthy()
  expect(rb.fields['roleRef.apiGroup'].value).toBeTruthy()
  expect(rb.fields['roleRef.kind']).toBeTruthy()
  expect(rb.fields['roleRef.kind'].value).toBeTruthy()
  expect(rb.fields['roleRef.name']).toBeTruthy()
  expect(rb.fields['roleRef.name'].value).toBeTruthy()

  const genRes = await request.post(ENGINE + '/api/generate', { data: { write: true } })
  expect(genRes.status()).toBe(200)
})

test('inspector Scaffold Required Fields on RoleBinding scaffolds non-empty values', async ({ page, request }) => {
  const doc = await (await request.get(ENGINE + '/api/blueprint')).json()
  doc.spec.resources.push({
    name: 'empty-role-binding',
    kind: 'RoleBinding',
    provider: 'k8s',
    fields: {},
  })
  const initPut = await request.put(ENGINE + '/api/blueprint', { data: doc })
  expect(initPut.status()).toBe(200)

  await page.goto('/')
  await canvasSettled(page)
  await page.click('.node[data-id="empty-role-binding"] .node-h')

  const scaffoldBtn = page.locator('#insp [data-scaffold-required="empty-role-binding"]')
  await expect(scaffoldBtn).toBeVisible()

  const putPromise = page.waitForResponse(
    (res) => res.request().method() === 'PUT' && res.url().includes('/api/blueprint')
  )
  await scaffoldBtn.click()
  const putRes = await putPromise
  expect(putRes.status()).toBe(200)

  await expect.poll(async () => {
    const updated = await (await request.get(ENGINE + '/api/blueprint')).json()
    const r = (updated.spec.resources || []).find((x) => x.name === 'empty-role-binding')
    return r && r.fields && r.fields['roleRef.apiGroup'] && r.fields['roleRef.apiGroup'].value
  }).toBeTruthy()

  await expect(scaffoldBtn).toHaveCount(0)
})

test('scaffoldResourceFields skips empty-string defaults while keeping 0, false, and non-empty defaults', async ({ page }) => {
  await page.goto('/')
  await canvasSettled(page)

  const result = await page.evaluate(async () => {
    const { scaffoldResourceFields } = await import('/js/regions/canvas.js')
    return scaffoldResourceFields(
      { name: 'role-binding', kind: 'RoleBinding', provider: 'k8s' },
      {
        fields: [
          { path: 'roleRef.apiGroup', type: 'string', required: true, requiredChain: true, default: '' },
          { path: 'roleRef.name', type: 'string', required: true, requiredChain: true, default: '' },
          { path: 'replicas', type: 'integer', required: true, requiredChain: true, default: 0 },
          { path: 'enabled', type: 'boolean', required: true, requiredChain: true, default: false },
          { path: 'mode', type: 'string', required: true, requiredChain: true, default: 'ClusterIP' },
          { path: 'config', type: 'object', required: true, requiredChain: true, default: {} },
        ],
      }
    )
  })

  expect(result['roleRef.apiGroup']).toEqual({ value: 'apigroup' })
  expect(result['roleRef.name']).toEqual({ value: 'role-binding' })
  expect(result['replicas']).toEqual({ value: '0' })
  expect(result['enabled']).toEqual({ value: 'false' })
  expect(result['mode']).toEqual({ value: 'ClusterIP' })
  expect(result['config']).toEqual({ raw: '{}' })
})
