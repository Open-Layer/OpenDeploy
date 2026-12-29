import { defineConfig, devices } from '@playwright/test'
import { rmSync } from 'node:fs'
import { adminState, dataDir, dockerHost, noDockerHost, origin, port } from './e2e/support.ts'

// The end-to-end tests drive a real browser against a panel that this
// configuration starts, with an empty data directory. Build the binary
// first: "make e2e" does both. See docs/adr/0008-testing-strategy-and-ci.md.
//
// The panel of the run has no Docker, and the tests that need one are
// skipped. These variables change that, on a disposable machine or on a CI
// runner:
//
//   ODTEST_DOCKER_HOST   gives the panel a Docker, as
//                        unix:///var/run/docker.sock, and runs the tests that
//                        need one instead of the ones for a panel without it.
//   ODTEST_ALLOW_PRUNE   "1" runs also the test of the cleanup, which deletes
//                        every unused network of that Docker.
//   ODTEST_SERVER_PORT   the port of 127.0.0.1 where the tests put their second
//                        server, 19822 without it. With the Docker of another
//                        machine, it needs a tunnel to the same port there.
//   ODTEST_PANEL_IMAGE   an image of the panel in that Docker, as "make image"
//                        builds it. It runs also the test that installs the
//                        panel on a server with Podman.
//   ODTEST_PORT          the port of the panel of the run. The default is 19800.
//   ODTEST_SHOTS         "1" adds the project "website", which takes the images of
//                        the website instead of testing: "make shots".
//   ODTEST_BINARY        the binary of the panel. The default is the one that
//                        "make build" leaves in bin.
//
// Their names do not start with OPENDEPLOY_: the panel refuses to start with
// a variable of that name that it does not know.

// Each worker loads this file too. Only the first load, which starts the
// panel, empties its data.
if (!process.env.TEST_WORKER_INDEX) {
  rmSync(dataDir, { recursive: true, force: true })
}

export default defineConfig({
  testDir: './e2e',
  outputDir: `./test-results/artifacts-${port}`,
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
    command: `${process.env.ODTEST_BINARY ?? '../../bin/opendeploy'} serve`,
    url: `${origin}/api/v1/health`,
    reuseExistingServer: false,
    env: {
      OPENDEPLOY_LISTEN: `127.0.0.1:${port}`,
      // A browser treats localhost as secure, so the panel can serve plain
      // HTTP here and its session cookie still works.
      OPENDEPLOY_TLS: 'off',
      OPENDEPLOY_DATA_DIR: dataDir,
      OPENDEPLOY_LOG_FORMAT: 'text',
      // Without ODTEST_DOCKER_HOST the panel has no Docker, whatever the
      // machine has, so a run never touches the Docker of a developer.
      OPENDEPLOY_DOCKER_HOST: dockerHost || noDockerHost,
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
    ...(process.env.ODTEST_SHOTS === '1'
      ? [
          {
            name: 'website',
            testMatch: /website\.shots\.ts/,
            use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2 },
            dependencies: ['setup'],
          },
        ]
      : []),
  ],
})
