// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { fits, grouped, phase, quickActions, actionIcon } from './menu.js';
import type { Resource } from './kinds.js';

const res = (state: string, reason?: string, extra: Partial<Resource> = {}): Resource =>
	({ kind: 'deployment', name: 'web', status: { state, reason }, ...extra }) as Resource;

describe('resource menu', () => {
	test('phase reads paused, stopped, busy and running', () => {
		expect(phase(res('progressing', 'Paused'))).toBe('paused');
		expect(phase(res('stopped'))).toBe('stopped');
		expect(phase(res('ready', undefined, { stopped: true }))).toBe('stopped');
		expect(phase(res('progressing'))).toBe('busy');
		expect(phase(res('ready'))).toBe('running');
		expect(phase(res('failed'))).toBe('other');
	});

	test('only the actions that fit the state', () => {
		const names = (r: Resource) =>
			['start', 'stop', 'pause', 'resume', 'shell', 'restart', 'logs'].filter((n) => fits('deployment', { name: n }, r));
		expect(names(res('ready'))).toEqual(['stop', 'pause', 'shell', 'restart', 'logs']);
		expect(names(res('progressing', 'Paused'))).toEqual(['stop', 'resume', 'logs']);
		expect(names(res('stopped', undefined, { stopped: true }))).toEqual(['start', 'logs']);
		// a pod that ended by itself runs again with restart, not start
		expect(names(res('stopped', 'Completed'))).toEqual(['restart', 'logs']);
		// 0 replicas: neither (Edit changes it)
		expect(names(res('stopped', undefined, { replicas: 0 }))).toEqual(['logs']);
		// a failed one can be restarted, not entered
		expect(names(res('failed'))).toEqual(['stop', 'pause', 'restart', 'logs']);
		// a job's stop is for a run going on
		expect(fits('job', { name: 'stop' }, { ...res('ready'), kind: 'job' })).toBe(false);
		expect(fits('job', { name: 'stop' }, { ...res('progressing'), kind: 'job' })).toBe(true);
	});

	test("a deployment's pod is operated through its deployment", () => {
		const pod = { ...res('ready'), kind: 'pod', meta: { owner: 'deployment/web' } };
		for (const n of ['start', 'stop', 'restart', 'rollback', 'attach', 'detach']) expect(fits('pod', { name: n }, pod)).toBe(false);
		expect(fits('pod', { name: 'logs' }, pod)).toBe(true);
		expect(fits('pod', { name: 'shell' }, pod)).toBe(true);
	});

	test('attach what nobody owns, detach what a workflow owns', () => {
		const managed = res('ready', undefined, { meta: { managedBy: { workflow: 'w1' } } });
		expect(fits('config', { name: 'attach' }, res('ready'))).toBe(true);
		expect(fits('config', { name: 'attach' }, managed)).toBe(false);
		expect(fits('config', { name: 'detach' }, managed)).toBe(true);
		expect(fits('config', { name: 'detach' }, res('ready'))).toBe(false);
	});

	test('groups in order, without empty ones', () => {
		const g = grouped([{ name: 'signal' }, { name: 'attach' }, { name: 'restart' }, { name: 'logs' }, { name: 'rollback' }]);
		expect(g.map((x) => x.group)).toEqual(['see', 'operate', 'change', 'workflow', 'advanced']);
		expect(grouped([{ name: 'logs' }]).map((x) => x.group)).toEqual(['see']);
	});

	test('quick actions and icons', () => {
		expect(quickActions('deployment')).toEqual(['logs', 'shell']);
		expect(quickActions('secret')).toEqual([]);
		expect(actionIcon('pause')).not.toBe(actionIcon('nothing-known'));
	});
});
