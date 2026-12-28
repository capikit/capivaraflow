// @ts-nocheck
import { expect, test } from 'bun:test';
import { declared, declaredKind } from './declared';

test('a step card says what the step declares', () => {
	expect(declared('name: db\ntemplate: postgres')).toEqual(['db', 'postgres']);
	expect(declared('name: api\nimage: acme/api:2\ncopies: 2')).toEqual(['api', 'acme/api:2 × 2']);
	expect(declared('name: shop.localhost\nto: container/shop')).toEqual(['shop.localhost', '→ shop']);
	expect(declared('name: shop.localhost\nto:\n  /: container/shop\n  /api: service/api\n  /x: {app: y}')).toEqual([
		'shop.localhost',
		'/ → shop, /api → api, /x'
	]);
	expect(declared('name: report\nimage: a\nschedule: "0 3 * * *"')).toEqual(['report', '0 3 * * *']);
	expect(declared('name: files')).toEqual(['files']);
});

test('nothing to say yet', () => {
	for (const y of [undefined, '', 'name: [', 'image: a', 'text']) expect(declared(y)).toEqual([]);
});

test('which steps declare a resource', () => {
	expect(['infra.container', 'infra.domain', 'infra.action', 'infra.apply', 'image.build', undefined].map(declaredKind)).toEqual([
		'container',
		'domain',
		'',
		'',
		'',
		''
	]);
});
