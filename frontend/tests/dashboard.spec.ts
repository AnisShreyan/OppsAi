import { spawn, execFileSync } from 'node:child_process'
import { mkdtemp, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { once } from 'node:events'
import { createServer } from 'node:net'
import { expect, test } from '@playwright/test'

const baseURL = 'http://127.0.0.1:18080'

async function withOpps(run: (installation: {
  dir: string; env: NodeJS.ProcessEnv; binary: string; pid: number
}) => Promise<void>) {
  const dir = await mkdtemp(resolve(tmpdir(), 'opps-browser-'))
  const env = { ...process.env, OPPS_ADDR: '127.0.0.1:18080', OPPS_DATA_DIR: resolve(dir, 'data') }
  const binary = resolve(process.env.OPPS_TEST_BINARY ?? '../dist/opps')
  const proc = spawn(binary, ['serve'], { env, stdio: 'ignore' })
  try {
    await expect.poll(async () => {
      try {
        return (await fetch(`${baseURL}/api/v1/ready`, { signal: AbortSignal.timeout(500) })).status
      } catch {
        return 0
      }
    }).toBe(200)
    const pid = proc.pid
    if (pid == null) throw new Error('Server process did not start')
    await run({ dir, env, binary, pid })
  } finally {
    if (proc.exitCode === null && proc.signalCode === null) {
      const exited = once(proc, 'exit')
      proc.kill('SIGTERM')
      await exited
    }
    await rm(dir, { recursive: true, force: true })
  }
}

test('completes first-run setup, shows live data, and changes the administrator password across sessions', async ({ page, browser }) => {
  await withOpps(async ({ dir, env, binary, pid }) => {
    const token = execFileSync(binary, ['setup'], { env, encoding: 'utf8' }).trim()
    const password = 'disposable-browser-test-password'
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Welcome to Opps AI' })).toBeVisible()
    await page.getByLabel('Setup token').fill('invalid-setup-token')
    await page.getByRole('button', { name: 'Validate token' }).click()
    await expect(page.getByRole('alert')).toContainText('Setup token is invalid')
    await page.getByLabel('Setup token').fill(token)
    await page.getByRole('button', { name: 'Validate token' }).click()
    await expect(page.getByRole('heading', { name: 'Create your administrator' })).toBeVisible()
    const replacementToken = execFileSync(binary, ['setup'], { env, encoding: 'utf8' }).trim()
    await page.getByLabel('Username').fill('browser-admin')
    await page.getByLabel('Password', { exact: true }).fill(password)
    await page.getByLabel('Confirm password', { exact: true }).fill(password)
    await page.getByRole('button', { name: 'Create administrator' }).click()
    await expect(page.getByRole('heading', { name: 'Welcome to Opps AI' })).toBeVisible()
    await expect(page.getByRole('alert')).toContainText('Setup token is invalid')
    await page.getByLabel('Setup token').fill(replacementToken)
    await page.getByRole('button', { name: 'Validate token' }).click()
    await page.getByLabel('Password', { exact: true }).fill(password)
    await page.getByLabel('Confirm password', { exact: true }).fill(password)
    await page.getByRole('button', { name: 'Create administrator' }).click()
    await expect(page.getByRole('status')).toContainText('Administrator created')
    await page.getByLabel('Username').fill('browser-admin')
    await page.getByLabel('Password', { exact: true }).fill(password)
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page.getByRole('heading', { name: 'Review your server' })).toBeVisible()
    await expect(page.getByText('127.0.0.1:18080', { exact: true })).toBeVisible()
    await page.reload()
    await expect(page.getByRole('heading', { name: 'Review your server' })).toBeVisible()
    await page.getByRole('button', { name: 'Continue' }).click()
    await expect(page.getByRole('heading', { name: 'AI provider' })).toBeVisible()
    await page.getByRole('button', { name: 'Continue without AI' }).click()
    await expect(page.getByRole('heading', { name: 'Local discovery' })).toBeVisible()
    await page.getByRole('checkbox', { name: 'Processes', exact: true }).uncheck()
    await page.getByRole('button', { name: 'Use defaults' }).click()
    await expect(page.getByRole('heading', { name: 'Review security and access' })).toBeVisible()
    await expect(page.getByText('Change the account password')).toBeVisible()
    await page.getByRole('button', { name: 'Finish setup', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Setup complete' })).toBeVisible()
    await page.getByRole('button', { name: 'Open dashboard' }).click()
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    const defaultSession = await page.request.get('/api/v1/auth/session')
    expect((await defaultSession.json()).discoverySources).toBeNull()
    await expect(page.getByRole('status')).toContainText('Platform ready')
    await expect(page.getByText(process.platform === 'darwin' ? 'macOS' : 'Linux', { exact: true })).toBeVisible()
    await expect(page.getByRole('progressbar', { name: 'Memory' })).toBeVisible()
    const load = page.getByText('Load averages', { exact: true }).locator('..')
    await expect(load).toContainText(/1 min \d+\.\d{2}/)
    await expect(load).toContainText(/5 min \d+\.\d{2}/)
    await expect(load).toContainText(/15 min \d+\.\d{2}/)
    const network = page.getByRole('region', { name: 'Network interfaces' })
    await expect(network.getByRole('table')).toBeVisible()
    await expect(network.getByText(/127\.0\.0\.1\//)).toBeVisible()
    await page.route('**/api/v1/server', async (route) => {
      const response = await route.fetch()
      const snapshot = await response.json()
      await route.fulfill({ response, json: { ...snapshot, loadAverages: null, networkInterfaces: [] } })
    }, { times: 1 })
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await expect(load).toContainText('Unavailable')
    await expect(network).toContainText('No interfaces reported.')
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await expect(network.getByRole('table')).toBeVisible()
    const before = await page.locator('html').getAttribute('data-theme')
    await page.getByRole('button', { name: before === 'dark' ? 'Use light theme' : 'Use dark theme' }).click()
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', before === 'dark' ? 'light' : 'dark')
    await page.setViewportSize({ width: 375, height: 750 })
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375)

    const other = await browser.newContext({ baseURL })
    try {
      const secondLogin = await other.request.post('/api/v1/auth/login', {
        headers: { Origin: baseURL }, data: { username: 'browser-admin', password },
      })
      expect(secondLogin.status()).toBe(200)
      const replacement = 'different-browser-test-password'
      await page.getByRole('button', { name: 'Change password' }).click()
      const dialog = page.getByRole('dialog', { name: 'Change password' })
      async function fillChange(current: string, confirm: string) {
        await dialog.getByLabel('Current password', { exact: true }).fill(current)
        await dialog.getByLabel('New password', { exact: true }).fill(replacement)
        await dialog.getByLabel('Confirm new password', { exact: true }).fill(confirm)
        await dialog.getByRole('button', { name: 'Update password' }).click()
      }
      await fillChange(password, 'does not match')
      await expect(dialog.getByRole('alert')).toHaveText('The new passwords do not match.')
      await fillChange('incorrect password', replacement)
      await expect(dialog.getByRole('alert')).toHaveText('Current password is incorrect.')
      expect((await other.request.get('/api/v1/auth/session')).status()).toBe(200)

      await fillChange(password, replacement)
      await expect(page.getByRole('heading', { name: 'Sign in to Opps AI' })).toBeVisible()
      await expect(page.getByRole('status')).toContainText('Password changed.')
      expect((await page.request.get('/api/v1/auth/session')).status()).toBe(401)
      expect((await other.request.get('/api/v1/auth/session')).status()).toBe(401)
      await page.getByLabel('Username').fill('browser-admin')
      await page.getByLabel('Password', { exact: true }).fill(password)
      await page.getByRole('button', { name: 'Sign in' }).click()
      await expect(page.getByRole('alert')).toHaveText('Invalid username or password.')
      await page.getByLabel('Password', { exact: true }).fill(replacement)
      await page.getByRole('button', { name: 'Sign in' }).click()
      await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    } finally {
      await other.close()
    }

    execFileSync('python3', ['-c', `
import sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.execute("UPDATE administrators SET role = 'viewer' WHERE id = 1")
`, resolve(dir, 'data', 'opps.sqlite3')])
    await page.reload()
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    await expect(page.getByRole('status')).toContainText('Platform ready')
    await expect(page.getByRole('button', { name: 'Change password' })).toHaveCount(0)

    const inventory = await page.request.get(`/api/v1/server/processes?afterPid=${pid - 1}&limit=1`)
    expect(inventory.status()).toBe(200)
    const { processes } = await inventory.json()
    expect(processes).toHaveLength(1)
    expect(processes[0]).toEqual({
      pid,
      name: 'opps',
      state: expect.any(String),
      cpuPercent: expect.any(Number),
      memoryBytes: expect.any(Number),
    })
    await page.locator('#process-inventory-title').click()
    const table = page.getByRole('table', { name: 'Processes' })
    await expect(table.getByRole('columnheader', { name: 'Resident memory' })).toBeVisible()
    await expect(table.getByRole('row').nth(1)).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375)

    const loopback = createServer()
    loopback.listen({ host: '127.0.0.1', port: 0 })
    await once(loopback, 'listening')
    const listenerTable = page.getByRole('table', { name: 'Listening sockets' })
    let listenerPort: number
    try {
      const binding = loopback.address()
      if (binding == null || typeof binding === 'string') throw new Error('TCP test listener did not bind')
      listenerPort = binding.port
      const socketInventory = await page.request.get('/api/v1/server/listeners')
      expect(socketInventory.status()).toBe(200)
      expect((await socketInventory.json()).listeners).toContainEqual({
        family: 'ipv4', address: '127.0.0.1', port: listenerPort,
      })
      await page.locator('#listener-inventory-title').click()
      const row = listenerTable.getByRole('row').filter({ has: page.getByRole('rowheader', { name: String(listenerPort), exact: true }) })
      await expect(row).toContainText('127.0.0.1')
      expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375)
    } finally {
      await new Promise<void>((done, reject) => loopback.close((err) => err ? reject(err) : done()))
    }
    await page.getByRole('button', { name: 'Refresh sockets' }).click()
    await expect(listenerTable.getByRole('rowheader', { name: String(listenerPort), exact: true })).toHaveCount(0)

    if (process.platform !== 'linux') {
      const serviceInventory = await page.request.get('/api/v1/server/services')
      expect(serviceInventory.status()).toBe(501)
      await page.locator('#service-inventory-title').click()
      await expect(page.getByText('Service discovery requires a Linux host running systemd.')).toBeVisible()
      await page.reload()
      await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
    }
    await page.route('**/api/v1/server/services', async (route) => {
      await route.fulfill({ json: { services: [
        { name: 'demo.service', description: 'Example worker', loadState: 'loaded', activeState: 'active', subState: 'running', unitFileState: 'enabled' },
        { name: 'standby.service', unitFileState: 'disabled' },
      ] } })
    }, { times: 1 })
    await page.locator('#service-inventory-title').click()
    const serviceTable = page.getByRole('table', { name: 'Linux services' })
    const activeService = serviceTable.getByRole('row').filter({ hasText: 'demo.service' })
    await expect(activeService).toContainText('Example worker')
    await expect(activeService).toContainText('running')
    await expect(activeService).toContainText('enabled')
    await expect(serviceTable.getByRole('row').filter({ hasText: 'standby.service' })).toContainText('Unloaded')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(375)

    await page.route('**/api/v1/server/services/detail?*', async (route) => {
      const name = new URL(route.request().url()).searchParams.get('name')
      if (name === 'demo.service') {
        await route.fulfill({ json: {
          name, description: 'Example worker', loadState: 'loaded', activeState: 'active', subState: 'running',
          unitFileState: 'enabled', mainPid: 142, tasksCurrent: 4, memoryBytes: 1048576, cpuTimeSeconds: 12.5,
        } })
      } else {
        expect(name).toBe('standby.service')
        await route.fulfill({ json: { name, unitFileState: 'disabled' } })
      }
    })
    const worker = serviceTable.getByRole('button', { name: 'demo.service' })
    await worker.click()
    const detail = page.getByRole('dialog', { name: 'demo.service' })
    await expect(detail).toBeVisible()
    for (const value of ['Example worker', 'running', '142', '4', '1 MiB', '12.5 s']) {
      await expect(detail.getByText(value, { exact: true })).toBeVisible()
    }
    await detail.getByRole('button', { name: 'Close' }).click()
    await expect(detail).toBeHidden()
    await expect(worker).toBeFocused()

    await serviceTable.getByRole('button', { name: 'standby.service' }).click()
    const standby = page.getByRole('dialog', { name: 'standby.service' })
    await expect(standby.getByText('Unloaded')).toBeVisible()
    await expect(standby.getByText('disabled')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(standby).toBeHidden()

    await page.getByRole('button', { name: 'Sign out' }).click()
    await expect(page.getByRole('heading', { name: 'Sign in to Opps AI' })).toBeVisible()
    expect((await page.request.get('/api/v1/server')).status()).toBe(401)
  })
})

test('saves supported local discovery choices from first-run setup', async ({ page }) => {
  await withOpps(async ({ binary, env }) => {
    const token = execFileSync(binary, ['setup'], { env, encoding: 'utf8' }).trim()
    const credentials = { username: 'discovery-admin', password: 'disposable-discovery-password' }
    const setup = await page.request.post('/api/v1/setup/administrator', {
      headers: { Origin: baseURL }, data: { ...credentials, token },
    })
    expect(setup.status()).toBe(201)
    await page.goto('/')
    await page.getByLabel('Username').fill(credentials.username)
    await page.getByLabel('Password', { exact: true }).fill(credentials.password)
    await page.getByRole('button', { name: 'Sign in' }).click()
    await page.getByRole('button', { name: 'Continue', exact: true }).click()
    await page.getByRole('button', { name: 'Continue without AI' }).click()

    const processes = page.getByRole('checkbox', { name: 'Processes', exact: true })
    const sockets = page.getByRole('checkbox', { name: 'Listening sockets' })
    const services = page.getByRole('checkbox', { name: 'Linux services' })
    await expect(processes).toBeChecked()
    await sockets.uncheck()
    if (await services.count()) await services.uncheck()
    if (process.platform !== 'linux') await expect(services).toHaveCount(0)
    await page.getByRole('button', { name: 'Use selection' }).click()
    await page.getByRole('button', { name: 'Back' }).click()
    await expect(sockets).not.toBeChecked()
    await page.getByRole('button', { name: 'Use selection' }).click()
    await page.getByRole('button', { name: 'Finish setup' }).click()
    await page.getByRole('button', { name: 'Open dashboard' }).click()

    for (let attempt = 0; attempt < 2; attempt++) {
      await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible()
      await expect(page.getByText('Processes', { exact: true })).toBeVisible()
      await expect(page.getByText('Listening sockets', { exact: true })).toHaveCount(0)
      await expect(page.getByText('Linux services', { exact: true })).toHaveCount(0)
      const session = await page.request.get('/api/v1/auth/session')
      expect((await session.json()).discoverySources).toEqual(['processes'])
      if (attempt === 0) await page.reload()
    }
  })
})
