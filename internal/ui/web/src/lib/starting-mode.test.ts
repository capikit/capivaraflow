// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import { startingMode } from './starting-mode';

function open(store: Map<string, string>, path: string, ownAddress = false) {
	startingMode(
		{
			getItem: (k: string) => store.get(k) ?? null,
			setItem: (k: string, v: string) => void store.set(k, v),
			removeItem: (k: string) => void store.delete(k)
		} as Storage,
		path,
		ownAddress
	);
	return store.get('mode-watcher-mode');
}

test('an app follows the device of its visitors, the panel starts dark', () => {
	const id = '01a2b7bd-7c57-7175-8f47-15b07faf9a3a';
	for (const path of [`/apps/${id}`, `/apps/${id}/`, `/apps/${id}/prices`]) expect(open(new Map(), path)).toBe('system');
	for (const path of ['/', '/login', '/apps', `/apps/${id}/edit`, '/workflows/x']) expect(open(new Map(), path)).toBe('dark');
	expect(open(new Map(), '/', true)).toBe('system');
	expect(open(new Map(), '/prices', true)).toBe('system');
});

test('coming for an app first is not a choice for the panel', () => {
	const store = new Map<string, string>();
	expect(open(store, '/apps/x')).toBe('system');
	expect(open(store, '/apps/x/prices')).toBe('system');
	expect(open(store, '/login')).toBe('dark');
	expect(open(store, '/apps/x')).toBe('dark'); // now it is somebody who uses the panel
});

test('a choice is kept everywhere', () => {
	// From an app's page to its editor without a new page, and the switch there.
	const came = new Map<string, string>();
	open(came, '/apps/x');
	came.set('mode-watcher-mode', 'light');
	expect(open(came, '/workflows')).toBe('light');
	came.set('mode-watcher-mode', 'system');
	expect(open(came, '/workflows')).toBe('system');
	for (const chosen of ['light', 'dark', 'system']) {
		const store = new Map([['mode-watcher-mode', chosen]]);
		for (const path of ['/', '/apps/x', '/workflows']) expect(open(store, path)).toBe(chosen);
	}
});
