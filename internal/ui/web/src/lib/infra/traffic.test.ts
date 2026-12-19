// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { bytes, duration, logArgs, statusTone } from './traffic';

describe('traffic', () => {
	test('bytes', () => {
		expect(bytes(0)).toBe('0 B');
		expect(bytes(1023)).toBe('1023 B');
		expect(bytes(1536)).toBe('1.5 KB');
		expect(bytes(50 * 1024 * 1024)).toBe('50 MB');
		expect(bytes(NaN)).toBe('0 B');
	});
	test('duration', () => {
		expect(duration(850)).toBe('850 ms');
		expect(duration(2300)).toBe('2.3 s');
		expect(duration(42000)).toBe('42 s');
	});
	test('statusTone', () => {
		expect(statusTone(503)).toBe('error');
		expect(statusTone(404)).toBe('warn');
		expect(statusTone(301)).toBe('ok');
	});
	test('logArgs', () => {
		expect(logArgs({ since: '', status: '', path: ' ' })).toEqual({ limit: 200 });
		expect(logArgs({ since: '1h', status: '5xx', path: '/api ' })).toEqual({ limit: 200, since: '1h', status: '5xx', path: '/api' });
	});
});
