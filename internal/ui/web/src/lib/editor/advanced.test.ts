// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { expect, test } from 'bun:test';
import type { ParamSpec } from '#lib/types.js';
import { splitAdvanced } from './advanced.js';

const specs: ParamSpec[] = [
	{ name: 'url', label: 'URL', type: 'string', required: true },
	{ name: 'timeout', label: 'Timeout', type: 'number', default: 60, advanced: true },
	{ name: 'full', label: 'Full response', type: 'boolean', advanced: true },
	{ name: 'tags', label: 'Tags', type: 'collection', advanced: true }
];

test('advanced settings are set apart, in their order', () => {
	const s = splitAdvanced(specs, {});
	expect(s.main.map((p) => p.name)).toEqual(['url']);
	expect(s.advanced.map((p) => p.name)).toEqual(['timeout', 'full', 'tags']);
	expect(s.changed).toBe(0);
});

test('only what differs from the default counts as changed', () => {
	expect(splitAdvanced(specs, { url: 'x', timeout: 60, full: false, tags: [] }).changed).toBe(0);
	expect(splitAdvanced(specs, { timeout: 5, full: true, tags: [{ name: 'a' }] }).changed).toBe(3);
});
