// tests/cf490-statefulset-ports-unique-labels.spec.js
const { test, expect } = require('@playwright/test')
const { resetDoc, dropKind, guardPageErrors } = require('./helpers')

guardPageErrors()

const BLANK_BLUEPRINT = {
  apiVersion: 'factory.crossplane.io/v1alpha1',
  kind: 'Blueprint',
  metadata: { name: 'blank' },
  spec: {
    xrd: {
      group: 'platform.sparky.ee',
      kind: 'XBlank',
      plural: 'xblanks',
      version: 'v1alpha1',
      scope: 'Namespaced',
      parameters: {},
    },
    resources: [],
  },
}

test('CF-490: StatefulSet card renders unique, unclipped port labels', async ({ page, request }) => {
  await resetDoc(request, BLANK_BLUEPRINT)
  await page.goto('/')
  await dropKind(page, 'StatefulSet', 'apps/v1', 400, 300)

  const card = page.locator('.node[data-id="stateful-set"]')
  await expect(card).toBeVisible()

  const p1 = card.locator('.port[data-path="spec.template.spec.volumes[0].ephemeral.volumeClaimTemplate.spec.dataSourceRef.name"] .nm')
  const p2 = card.locator('.port[data-path="spec.volumeClaimTemplates[0].spec.dataSourceRef.name"] .nm')
  await expect(p1).toBeVisible()
  await expect(p2).toBeVisible()

  const label1 = (await p1.textContent()).trim()
  const label2 = (await p2.textContent()).trim()
  expect(label1).not.toBe(label2)

  const allLabels = (await card.locator('.port .nm').allTextContents()).map((s) => s.trim())
  expect(new Set(allLabels).size).toBe(allLabels.length)

  const clipped = await card.locator('.port .nm').evaluateAll((els) =>
    els
      .filter((el) => el.scrollWidth > el.clientWidth + 1)
      .map((el) => `${el.textContent.trim()} (${el.scrollWidth}>${el.clientWidth})`)
  )
  expect(clipped).toEqual([])
})
