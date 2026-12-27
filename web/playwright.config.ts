import { defineConfig, devices } from '@playwright/test'
import { rmSync } from 'node:fs'
import { adminState, dataDir, origin, port } from './e2e/support.ts'

// The end-to-end tests drive a real browser against a panel that this
// configuration starts, with an empty data directory. Build the binary
// first: "make e2e" does both. See docs/adr/0008-testing-strategy-and-ci.md.

// Each worker loads this file too. Only the first load, which starts the
// panel, empties its data.
if (!process.env.TEST_WORKER_INDEX) {
  rmSync(dataDir, { recursive: true, force: true })
}

export default defineConfig({
  testDir: './e2e',
  outputDir: './test-results/artifacts',
  // The tests share one panel and its database, so they run one by one.
  fullyParallel: false,
  workers: 1,
  forbidOnly: Boolean(process.env.CI),
  reporter: process.env.CI ? [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]] : 'list',
  use: {
    baseURL: origin,
    // The tests look for the texts in English.
    locale: 'en-US',
    colorScheme: 'light',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `${process.env.OPENDEPLOY_E2E_BINARY ?? '../bin/opendeploy'} serve`,
    url: `${origin}/api/v1/health`,
    reuseExistingServer: false,
    env: {
      OPENDEPLOY_LISTEN: `127.0.0.1:${port}`,
      // A browser treats localhost as secure, so the panel can serve plain
      // HTTP here and its session cookie still works.
      OPENDEPLOY_TLS: 'off',
      OPENDEPLOY_DATA_DIR: dataDir,
      OPENDEPLOY_LOG_FORMAT: 'text',
    },
    stdout: 'ignore',
    stderr: 'pipe',
  },
  projects: [
    // It creates the first administrator, and the others start logged in as it.
    { name: 'setup', testMatch: /panel\.setup\.ts/ },
    {
      name: 'desktop',
      use: { ...devices['Desktop Chrome'], storageState: adminState },
      dependencies: ['setup'],
    },
    {
      name: 'phone',
      use: { ...devices['Pixel 7'], storageState: adminState },
      dependencies: ['setup'],
      testMatch: /layout\.spec\.ts/,
    },
  ],
})
