const { test, expect } = require('@playwright/test')
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const { execSync } = require('child_process')
const { resetDoc, canvasSettled, guardPageErrors } = require('./helpers')

guardPageErrors()

function getScratchOutDir() {
  let toplevel = process.cwd()
  try {
    toplevel = execSync('git rev-parse --show-toplevel', { encoding: 'utf8', stdio: ['pipe', 'pipe', 'ignore'] }).trim()
  } catch (_) {}
  const hash = crypto.createHash('sha256').update(toplevel).digest('hex').slice(0, 8)
  return path.join(toplevel, `.testrun-${hash}`, 'out')
}

function makeEnvDoc(env, envConfigs) {
  const spec = {
    xrd: {
      group: 'platform.example.org',
      kind: 'XApp',
      plural: 'xapps',
      version: 'v1alpha1',
      scope: 'Namespaced',
    },
    resources: [],
  }
  if (env) spec.environment = env
  if (envConfigs) spec.environmentConfigs = envConfigs
  return {
    apiVersion: 'factory.crossplane.io/v1alpha1',
    kind: 'Blueprint',
    metadata: { name: 'xapp' },
    spec,
  }
}

async function openDoc(request, page, doc) {
  await resetDoc(request, doc)
  await page.addInitScript(() => {
    localStorage.setItem('cf:empty-start-offered', '1')
  })
  await page.goto('/')
  await expect(page.locator('.node[data-id="environment"]')).toBeVisible()
  const overlay = page.locator('#examplesOverlay')
  if (await overlay.isVisible()) {
    await page.click('#examplesCloseBtn')
    await expect(overlay).toBeHidden()
  }
  await canvasSettled(page)
}

test('emitted environmentconfigs/default.yaml appears in ARTIFACTS tree, GENERATED tabs, counts, and disk output', async ({ request, page }) => {
  const doc = makeEnvDoc(
    { envKey: { type: 'string', default: 'dev' } },
    [{ name: 'default' }]
  )

  await openDoc(request, page, doc)

  const validChip = page.locator('#valid')
  const treeCount = page.locator('#tree-files-count')
  const ecTreeItem = page.locator('#tree-root .tree-item[data-t="ec:default"]')
  const ecTab = page.locator('#tabs button[data-t="ec:default"]')

  // Preview counts must agree across header pill and ARTIFACTS badge
  await expect(validChip).toHaveText('preview · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 files · 3 previews')

  // Emitted environmentconfigs/default.yaml is exposed in tree and tabs
  await expect(ecTreeItem).toBeVisible()
  await expect(ecTreeItem).toContainText('default.yaml')
  await expect(ecTab).toBeVisible()
  await expect(ecTab).toHaveText('environmentconfigs/default.yaml')

  // Inspecting environmentconfigs/default.yaml shows the generated EnvironmentConfig manifest
  await ecTreeItem.click()
  await expect(ecTreeItem).toHaveClass(/active/)
  await expect(ecTab).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#eb-path')).toContainText('environmentconfigs/default.yaml')
  await expect(page.locator('#code')).toContainText('kind: EnvironmentConfig')
  await expect(page.locator('#code')).toContainText('name: default')
  await expect(page.locator('#code')).toContainText('envKey: "dev"')

  // Generate writes environmentconfigs/default.yaml to disk and updates written counters in sync
  page.on('dialog', dialog => dialog.accept())
  await page.click('#generateBtn')

  await expect(validChip).toHaveText('written · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 written · 3 previews')

  const diskEnvCfgPath = path.join(getScratchOutDir(), 'environmentconfigs', 'default.yaml')
  expect(fs.existsSync(diskEnvCfgPath)).toBe(true)
  const diskEnvCfg = fs.readFileSync(diskEnvCfgPath, 'utf8')
  expect(diskEnvCfg).toContain('kind: EnvironmentConfig')
  expect(diskEnvCfg).toContain('envKey: "dev"')
})

test('multiple environmentconfigs appear in tree/tabs and active tab falls back cleanly when removed', async ({ request, page }) => {
  const doc = makeEnvDoc(
    { region: { type: 'string', default: 'us-east-1' } },
    [
      { name: 'dev' },
      { name: 'prod', data: { region: 'eu-west-1' } },
    ]
  )

  await openDoc(request, page, doc)

  const validChip = page.locator('#valid')
  const treeCount = page.locator('#tree-files-count')
  const devTab = page.locator('#tabs button[data-t="ec:dev"]')
  const prodTab = page.locator('#tabs button[data-t="ec:prod"]')
  const devTreeItem = page.locator('#tree-root .tree-item[data-t="ec:dev"]')
  const prodTreeItem = page.locator('#tree-root .tree-item[data-t="ec:prod"]')

  await expect(validChip).toHaveText('preview · 5 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('5 files · 3 previews')
  await expect(devTreeItem).toBeVisible()
  await expect(prodTreeItem).toBeVisible()
  await expect(devTab).toHaveText('environmentconfigs/dev.yaml')
  await expect(prodTab).toHaveText('environmentconfigs/prod.yaml')

  await prodTab.click()
  await expect(prodTab).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#code')).toContainText('name: prod')
  await expect(page.locator('#code')).toContainText('region: "eu-west-1"')

  // Remove prod config while ec:prod is active; tab falls back to comp
  await page.evaluate(() => {
    return window.store.replaceDoc((d) => {
      d.spec.environmentConfigs = [{ name: 'dev' }]
    })
  })

  await expect(validChip).toHaveText('preview · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 files · 3 previews')
  await expect(prodTreeItem).toHaveCount(0)
  await expect(prodTab).toHaveCount(0)
  await expect(devTab).toBeVisible()
  await expect(page.locator('#tabs button[data-t="comp"]')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#code')).toContainText('kind: Composition')

  // Remove environment completely; count returns to 3 files and group vanishes
  await page.evaluate(() => {
    return window.store.replaceDoc((d) => {
      delete d.spec.environmentConfigs
      delete d.spec.environment
    })
  })

  await expect(validChip).toHaveText('preview · 3 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('3 files · 3 previews')
  await expect(devTreeItem).toHaveCount(0)
  await expect(devTab).toHaveCount(0)
})
