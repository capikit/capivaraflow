// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { readSummary } from './summary';

describe('summaries of the server', () => {
	test('the ones with words of their own', () => {
		expect(readSummary('2 running')).toEqual({ key: 'infra.said.running', vars: { n: '2' }, paused: false });
		expect(readSummary('last run: success (paused)')).toEqual({ key: 'infra.said.lastRun', vars: { status: 'success' }, paused: true });
		expect(readSummary('never ran')?.key).toBe('infra.said.neverRan');
		expect(readSummary('1 key')?.key).toBe('infra.said.key');
		expect(readSummary('12 keys')?.vars).toEqual({ n: '12' });
		expect(readSummary('empty')?.key).toBe('infra.said.empty');
	});
	test('what a network, a firewall, a service and a volume say', () => {
		expect(readSummary('10.89.1.0/24, 2 using it')).toEqual({ key: 'infra.said.usingNet', vars: { net: '10.89.1.0/24', n: '2' }, paused: false });
		expect(readSummary('1 address or range')?.key).toBe('infra.said.address');
		expect(readSummary('14 addresses or ranges')?.vars).toEqual({ n: '14' });
		expect(readSummary('guards everything that comes in')?.key).toBe('infra.said.guardsAll');
		expect(readSummary('guards shop.localhost, port 5432')?.vars).toEqual({ what: 'shop.localhost, port 5432' });
		expect(readSummary('1/2 ready, 1 paused')?.vars).toEqual({ ready: '1', desired: '2', n: '1' });
		expect(readSummary('0/2 ready, 2 of the version before')).toEqual({ key: 'infra.said.before', vars: { ready: '0', desired: '2', n: '2' }, paused: false });
		expect(readSummary('shop:80, shop:81 (2 ready)')?.vars).toEqual({ at: 'shop:80, shop:81', n: '2' });
		expect(readSummary('web:80 → 3 ready')?.vars).toEqual({ at: 'web:80', n: '3' });
		expect(readSummary('12.3 MB of 2048 MB')?.vars).toEqual({ used: '12.3 MB', all: '2048 MB' });
	});
	test('the rest stays as it came', () => {
		expect(readSummary('→ shop.localhost')).toBeNull();
		expect(readSummary('')).toBeNull();
	});
});
