const { test, expect } = require('@playwright/test')
const fs = require('fs')
const path = require('path')
const crypto = require('crypto')
const { execSync } = require('child_process')
const { resetDoc, dropKind, canvasSettled, guardPageErrors } = require('./helpers')

guardPageErrors()

function getScratchOutDir() {
  let toplevel = process.cwd()
  try {
    toplevel = execSync('git rev-parse --show-toplevel', { encoding: 'utf8', stdio: ['pipe', 'pipe', 'ignore'] }).trim()
  } catch (_) {}
  const hash = crypto.createHash('sha256').update(toplevel).digest('hex').slice(0, 8)
  return path.join(toplevel, `.testrun-${hash}`, 'out')
}

function makeBlankDoc(resources) {
  return {
    apiVersion: 'factory.crossplane.io/v1alpha1',
    kind: 'Blueprint',
    metadata: { name: 'xapp' },
    spec: {
      xrd: {
        group: 'platform.example.org',
        kind: 'XApp',
        plural: 'xapps',
        version: 'v1alpha1',
        scope: 'Namespaced',
      },
      resources: resources || [],
    },
  }
}

test('emitted rbac.yaml appears in ARTIFACTS tree, GENERATED tabs, and counts for RoleBinding', async ({ request, page }) => {
  const docWithRoleBinding = makeBlankDoc([
    {
      name: 'rb',
      kind: 'RoleBinding',
      provider: 'k8s',
      fields: {
        'roleRef.apiGroup': { value: 'rbac.authorization.k8s.io' },
        'roleRef.kind': { value: 'Role' },
        'roleRef.name': { value: 'reader' },
      },
    },
  ])

  await resetDoc(request, docWithRoleBinding)
  await page.goto('/')
  await expect(page.locator('.node[data-id="rb"]')).toBeVisible()
  await canvasSettled(page)

  const validChip = page.locator('#valid')
  const treeCount = page.locator('#tree-files-count')
  const rbacYamlTreeItem = page.locator('#tree-root .tree-item[data-t="rbac.yaml"]')
  const rbacYamlTab = page.locator('#tabs button[data-t="rbac.yaml"]')
  const rbacPreviewTreeItem = page.locator('#tree-root .tree-item[data-t="rbac"]')
  const rbacPreviewTab = page.locator('#tabs button[data-t="rbac"]')

  // Preview counts must agree across header pill and ARTIFACTS badge
  await expect(validChip).toHaveText('preview · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 files · 3 previews')

  // Emitted rbac.yaml is exposed separately from the /api/rbac preview
  await expect(rbacYamlTreeItem).toBeVisible()
  await expect(rbacYamlTreeItem).toContainText('rbac.yaml')
  await expect(rbacYamlTab).toBeVisible()
  await expect(rbacYamlTab).toHaveText('rbac.yaml')
  await expect(rbacPreviewTreeItem).toBeVisible()
  await expect(rbacPreviewTab).toHaveText('rbac')

  // Inspecting emitted rbac.yaml shows the generated ClusterRole manifest
  await rbacYamlTreeItem.click()
  await expect(rbacYamlTreeItem).toHaveClass(/active/)
  await expect(rbacYamlTab).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#eb-path')).toContainText('rbac.yaml')
  await expect(page.locator('#code')).toContainText('kind: ClusterRole')
  await expect(page.locator('#code')).toContainText('rbac.crossplane.io/aggregate-to-crossplane: "true"')
  await expect(page.locator('#code')).toContainText('rbac.authorization.k8s.io')
  await expect(page.locator('#code')).toContainText('rolebindings')

  // Preview tab still renders the /api/rbac rule list
  await rbacPreviewTab.click()
  await expect(rbacPreviewTab).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#code')).toContainText('apiGroups:')

  // Generate writes rbac.yaml to disk and updates written counters in sync
  await rbacYamlTab.click()
  page.on('dialog', dialog => dialog.accept())
  await page.click('#generateBtn')

  await expect(validChip).toHaveText('written · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 written · 3 previews')

  const diskRbacPath = path.join(getScratchOutDir(), 'rbac.yaml')
  expect(fs.existsSync(diskRbacPath)).toBe(true)
  const diskRbac = fs.readFileSync(diskRbacPath, 'utf8')
  expect(diskRbac).toContain('kind: ClusterRole')
  expect(diskRbac).toContain('rolebindings')
})

test('rbac.yaml tree item, tab, and counters appear and disappear dynamically when Role is added and removed', async ({ request, page }) => {
  await resetDoc(request, makeBlankDoc([]))
  await page.addInitScript(() => {
    localStorage.setItem('cf:empty-start-offered', '1')
  })
  await page.goto('/')
  await expect(page.locator('.node[data-id="xrd"]')).toBeVisible()
  const overlay = page.locator('#examplesOverlay')
  if (await overlay.isVisible()) {
    await page.click('#examplesCloseBtn')
    await expect(overlay).toBeHidden()
  }
  await canvasSettled(page)

  const validChip = page.locator('#valid')
  const treeCount = page.locator('#tree-files-count')
  const rbacYamlTreeItem = page.locator('#tree-root .tree-item[data-t="rbac.yaml"]')
  const rbacYamlTab = page.locator('#tabs button[data-t="rbac.yaml"]')

  // Blank blueprint has no rbac.yaml
  await expect(validChip).toHaveText('preview · 3 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('3 files · 3 previews')
  await expect(rbacYamlTreeItem).toHaveCount(0)
  await expect(rbacYamlTab).toHaveCount(0)

  // Drop Role (rbac.authorization.k8s.io/v1) from KINDS onto canvas
  await dropKind(page, 'Role', 'rbac.authorization.k8s.io/v1', 420, 280)
  await expect(page.locator('.node[data-id="role"]')).toBeVisible({ timeout: 10000 })

  await expect(validChip).toHaveText('preview · 4 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('4 files · 3 previews')
  await expect(rbacYamlTreeItem).toBeVisible()
  await expect(rbacYamlTab).toBeVisible()

  await rbacYamlTab.click()
  await expect(page.locator('#code')).toContainText('kind: ClusterRole')
  await expect(page.locator('#code')).toContainText('roles')

  // Remove Role and verify rbac.yaml vanishes and active tab falls back cleanly
  page.on('dialog', dialog => dialog.accept())
  await page.click('.node[data-id="role"] .node-h')
  await page.keyboard.press('Delete')
  await expect(page.locator('.node[data-id="role"]')).toHaveCount(0)

  await expect(validChip).toHaveText('preview · 3 files · 3 previews', { timeout: 10000 })
  await expect(treeCount).toHaveText('3 files · 3 previews')
  await expect(rbacYamlTreeItem).toHaveCount(0)
  await expect(rbacYamlTab).toHaveCount(0)
  await expect(page.locator('#tabs button[data-t="comp"]')).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('#code')).toContainText('kind: Composition')
})
