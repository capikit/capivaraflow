import { test as setup, expect } from '@playwright/test';
import { email, password, state } from '../playwright.config';

setup('sign in', async ({ page }) => {
	const r = await page.request.post('/api/v1/auth/login', {
		headers: { 'X-Requested-With': 'capivaraflow' },
		data: { email, password }
	});
	expect(r.status()).toBe(200);
	// A new person sees the tour first; skipping it is remembered.
	await page.goto('/');
	await page.getByRole('button', { name: 'Skip the tour' }).click();
	await expect(page.getByText('Welcome to capivaraflow')).toHaveCount(0);
	// The cookie notice, once dismissed, stays away (it is kept in the saved state).
	await page.getByRole('button', { name: 'Got it' }).click();
	await expect(page.getByRole('button', { name: 'Got it' })).toHaveCount(0);
	await page.context().storageState({ path: state });
});
