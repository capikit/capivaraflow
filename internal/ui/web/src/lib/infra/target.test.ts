// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { matching, rowsOf, targetsOf, toOf } from './target.js';
import { answers, imageAt, type Template } from './templates.js';

describe('where a domain leads', () => {
	it('is one line for each path, or a name', () => {
		expect(rowsOf(undefined)).toEqual([{ path: '/', to: '' }]);
		expect(rowsOf('site')).toEqual([{ path: '/', to: 'site' }]);
		expect(rowsOf({ '/': 'site', '/api': 'api' })).toEqual([{ path: '/', to: 'site' }, { path: '/api', to: 'api' }]);
		expect(toOf([{ path: '/', to: 'site' }])).toBe('site');
		expect(toOf([{ path: '/', to: 'site' }, { path: 'api', to: 'api' }, { path: '/x', to: '' }])).toEqual({ '/': 'site', '/api': 'api' });
		expect(toOf([{ path: '/', to: '' }])).toBeUndefined();
	});
	it('is left to the file when a form cannot say it', () => {
		expect(rowsOf({ '/': { a: 90, b: 10 } })).toBeNull();
		expect(rowsOf({ a: 90, b: 10 })).toBeNull();
	});
	it('names the kind only when a container and an app have one name', () => {
		const list = targetsOf(['site', 'api'], ['site', 'shop']);
		expect(list.map((o) => o.value)).toEqual(['container/site', 'api', 'app/site', 'shop']);
		expect(matching('container/api', list)).toBe('api');
		expect(matching('app/site', list)).toBe('app/site');
		expect(matching('gone', list)).toBe('gone');
	});
});

describe('a template', () => {
	const pg = { template: 'postgres', container: { image: 'postgres:17' } } as unknown as Template;
	it('is made at another version', () => {
		expect(imageAt(pg, '16')).toBe('postgres:16');
		expect(imageAt({ ...pg, container: { image: 'example.com:5000/db' } }, '2')).toBe('example.com:5000/db:2');
	});
	it('asks for a container that signs in as it needs', () => {
		const list = [{ kind: 'container', name: 'db', login: { type: 'mysql' } }, { kind: 'container', name: 'web' }];
		expect(answers({ help: '', login: ['mysql'] }, list)).toEqual(['db']);
	});
});
