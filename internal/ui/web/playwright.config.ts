import { defineConfig, devices } from '@playwright/test';

// Browser tests (end to end): a throwaway server started by e2e/serve.sh from
// the binary in CAPI_BIN, a desktop and a phone project. See docs/development.md.
const port = Number(process.env.E2E_PORT ?? 7891);
export const email = 'person@example.test';
// A password for the throwaway server only, made at each run.
export const password =
	process.env.E2E_PASSWORD ?? `e2e-${Date.now()}-${Math.random().toString(36).slice(2)}`;
process.env.E2E_PASSWORD = password;
// One for each port, so that two runs side by side keep apart.
export const state = `test-results/.auth/state-${port}.json`;

export default defineConfig({
	testDir: 'e2e',
	fullyParallel: false,
	// Two spec files at a time on the one server (each file's tests stay in
	// order): specs make what they need under their own names.
	workers: 2,
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
	use: {
		baseURL: `http://127.0.0.1:${port}`,
		locale: 'en-US',
		trace: 'retain-on-failure',
		screenshot: 'only-on-failure'
	},
	projects: [
		// Signs in once; the other projects reuse the session (the server allows
		// only a few sign-ins a minute per account).
		{ name: 'sign-in', testMatch: /auth\.setup\.ts/ },
		{
			name: 'desktop',
			dependencies: ['sign-in'],
			use: {
				...devices['Desktop Chrome'],
				viewport: { width: 1280, height: 800 },
				storageState: state
			}
		},
		{
			name: 'phone',
			dependencies: ['sign-in'],
			use: { ...devices['Pixel 7'], viewport: { width: 390, height: 760 }, storageState: state }
		}
	],
	webServer: {
		command: 'sh e2e/serve.sh',
		url: `http://127.0.0.1:${port}/api/v1/health`,
		reuseExistingServer: false,
		timeout: 60_000,
		// Asked to stop, not killed: serve.sh takes its folders away.
		gracefulShutdown: { signal: 'SIGTERM', timeout: 5000 },
		env: {
			E2E_PORT: String(port),
			E2E_EMAIL: email,
			E2E_PASSWORD: password,
			CAPI_BIN: process.env.CAPI_BIN ?? ''
		}
	}
});
