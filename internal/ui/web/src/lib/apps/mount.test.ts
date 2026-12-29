// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { test, expect } from 'bun:test';
import { appHref, mountedRoute, ownHref } from './mount';

const whole = { id: 'a1', base: '' };
const menu = { id: 'a1', base: '/card%C3%A1pio/hoje' };

test('an app on a whole domain has every address of it', () => {
	const at = (path: string) => mountedRoute(path, whole);
	expect(at('/')).toBe('/apps/a1');
	expect(at('/prices/')).toBe('/apps/a1/prices');
	expect(at('/apps/a1')).toBeUndefined();
	expect(at('/apps/a1/prices')).toBeUndefined();
	expect([appHref('a1', '', whole), appHref('a1', 'prices', whole), appHref('b2', '', whole)]).toEqual(['/', '/prices', '/apps/b2']);
	expect(ownHref('/api/v1/apps/a1', whole)).toBe('/api/v1/apps/a1');
});

test('an app on a path has what is under it, and no more', () => {
	const at = (path: string) => mountedRoute(path, menu);
	for (const path of ['/card%C3%A1pio/hoje', '/card%c3%a1pio/hoje/', '//cardápio/hoje']) expect(at(path)).toBe('/apps/a1');
	expect(at('/card%C3%A1pio/hoje/prices')).toBe('/apps/a1/prices');
	// Pages of whoever has the rest of the domain, also when the panel has one
	// with that name; %ZZ is no way to write a letter.
	for (const path of ['/', '/data', '/apps/a1', '/card%C3%A1pio', '/card%C3%A1pio/hoje2', '/%ZZ/hoje']) expect(at(path)).toBe('/apps/a1/-/-');
	expect([appHref('a1', '', menu), appHref('a1', 'prices', menu)]).toEqual(['/card%C3%A1pio/hoje', '/card%C3%A1pio/hoje/prices']);
	expect(ownHref('/api/v1/media/m1', menu)).toBe('/card%C3%A1pio/hoje/api/v1/media/m1');
	for (const own of ['/guide/pt-BR/flow.webp', '/icon-192.png']) expect(ownHref(own, menu)).toBe('/card%C3%A1pio/hoje' + own);
	for (const other of ['https://example.com/api/v1/x', '/logo.png', '#prices', '/guide/prices', '/guide/en/x.webp?y']) expect(ownHref(other, menu)).toBe(other);
});

test('the panel has its own addresses', () => {
	expect(mountedRoute('/data', null)).toBeUndefined();
	expect(appHref('a1', 'prices', null)).toBe('/apps/a1/prices');
	expect(ownHref('/api/v1/health', null)).toBe('/api/v1/health');
});
