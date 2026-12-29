// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { argValues, kindPath, mapRows, parseOne, patchOf, rowsToMap, sectionsOf, show, stateLabel, template, tone, toYAML } from './kinds.js';
import { test } from 'bun:test';

describe('kinds', () => {
	it('escapes names in paths', () => {
		expect(kindPath('image', 'ghcr.io/me/app:2')).toBe('/infra/image/ghcr.io%2Fme%2Fapp%3A2');
		expect(kindPath('volume')).toBe('/infra/volume');
	});
	it('draws states', () => {
		expect(tone({ state: 'ready' })).toBe('ok');
		expect(tone({ state: 'progressing' })).toBe('busy');
		expect(tone({ state: 'failed' })).toBe('bad');
		expect(tone({ state: 'idle' })).toBe('off');
		expect(tone(undefined)).toBe('off');
	});
	it('says a state in the word that fits', () => {
		const say = (kind: string, reason?: string) => stateLabel({ kind, status: { state: 'progressing', reason } });
		expect(say('container', 'Starting')).toBe('Starting');
		expect(say('container', 'Updating')).toBe('infra.reason.Updating');
		expect(say('container', 'Paused')).toBe('infra.reason.Paused');
		expect(say('job')).toBe('Running');
		expect(stateLabel({ kind: 'container' })).toBe('Unknown');
	});
	it('edits a resource as its file', () => {
		const r = { kind: 'container', name: 'api', image: 'a:1', copies: 2, status: { state: 'ready' }, meta: {} };
		const y = toYAML(r);
		expect(y).toContain('copies: 2');
		expect(y).not.toContain('status');
		expect(toYAML(r, { fields: [{ name: 'image' }, { name: 'copies' }] })).toBe('kind: container\nname: api\nimage: a:1\ncopies: 2\n');
		expect(parseOne(y)).toEqual({ kind: 'container', name: 'api', image: 'a:1', copies: 2 });
		expect(() => parseOne('- a\n- b')).toThrow();
		expect(() => parseOne('')).toThrow();
	});
	it('removes what the file no longer has', () => {
		const before = { kind: 'container', name: 'api', project: 'Web', labels: { a: 'b' }, image: 'a:1', ports: [80] };
		const p = patchOf(before, { kind: 'container', name: 'api', image: 'a:2', status: {} });
		expect(p).toEqual({ kind: 'container', name: 'api', image: 'a:2', ports: null, labels: { a: '' }, project: 'none' });
		expect(patchOf(before, { ...before, labels: { c: 'd' } }).labels).toEqual({ c: 'd', a: '' });
	});
	it('starts new files', () => {
		expect(template({ name: 'container', fields: [] })).toContain('port: 80');
		expect(template({ name: 'thing', fields: [{ name: 'size', required: true }, { name: 'x' }] })).toBe('kind: thing\nname: \nsize: \n');
	});
	it('shows values and reads action forms', () => {
		expect(show(null)).toBe('—');
		expect(show('hi')).toBe('hi');
		expect(show({ a: 1 })).toBe('a: 1');
		const args = [
			{ name: 'tail', type: 'int' },
			{ name: 'cmd', type: 'strings' },
			{ name: 'noCache', type: 'bool' },
			{ name: 'path', type: 'string' }
		];
		expect(argValues(args, { tail: '20', cmd: 'ls  -l', noCache: false, path: '' })).toEqual({ tail: 20, cmd: ['ls', '-l'] });
		expect(argValues(args, { noCache: true, path: 'a' })).toEqual({ noCache: true, path: 'a' });
	});
});

describe('form helpers', () => {
	test('sections in the order the fields come, general first', () => {
		const k = {
			name: 'job', title: 'Job', help: '', create: true, edit: true, delete: true,
			fields: [{ name: 'image', type: 'string', help: '', section: 'general' }, { name: 'env', type: 'map', help: '', section: 'run' }, { name: 'retries', type: 'int', help: '', section: 'runs' }, { name: 'command', type: 'strings', help: '', section: 'run' }]
		};
		expect(sectionsOf(k)).toEqual(['general', 'run', 'runs']);
	});
	test('a map goes to rows and back; braces are YAML', () => {
		const rows = mapRows({ MODE: 'prod', DB: { secret: 'db', key: 'password' } });
		expect(rows[0]).toEqual({ key: 'MODE', value: 'prod' });
		expect(rows[1].value).toBe('{ secret: db, key: password }');
		expect(rowsToMap([...rows, { key: '', value: 'x' }])).toEqual({ MODE: 'prod', DB: { secret: 'db', key: 'password' } });
		expect(rowsToMap([{ key: ' ', value: '' }])).toBeUndefined();
		expect(rowsToMap([{ key: 'A', value: '{ not yaml' }])).toEqual({ A: '{ not yaml' });
		expect(mapRows(null)).toEqual([]);
	});
});
