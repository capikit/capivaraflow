// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { anchorOf, innerLink } from './links';

describe('links inside an app', () => {
	const at = (p: string) => '/apps/1' + (p ? '/' + p : '');
	const go = (h: string) => innerLink(h, ['', 'cli'], at);
	test('a heading is reached by its words, whatever the accents and marks', () => {
		expect(anchorOf('Visão geral: o começo')).toBe('h-visao-geral-o-comeco');
		expect(go('#Visão-geral')).toBe('#h-visao-geral');
		expect(go('#vis%C3%A3o-geral')).toBe('#h-visao-geral');
		expect(go('#%zz')).toBe('#h-zz');
		expect(anchorOf('日本')).toBe('h-app');
	});
	test('a page is reached where the app is served', () => {
		expect(go('/')).toBe('/apps/1');
		expect(go('/cli/')).toBe('/apps/1/cli');
		expect(go('/CLI#The run command')).toBe('/apps/1/cli#h-the-run-command');
	});
	test('other addresses are left alone', () => {
		for (const h of ['/other', '//example.com', 'https://example.com', 'mailto:a@example.com', '#', '']) expect(go(h)).toBeUndefined();
	});
});
