// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { buildChain, reaches, routeServices } from './chain';
import type { Resource } from './kinds';

const r = (kind: string, name: string, extra: Record<string, unknown> = {}): Resource => ({ kind, name, ...extra });
const lists = {
	route: [
		r('route', 'api', { to: { service: 'api', port: 8080 } }),
		r('route', 'site', { to: { app: 'shop' } }),
		r('route', 'web', { to: { split: [{ service: 'v1', port: 80, weight: 9 }, { service: 'web', port: 80, weight: 1 }] } })
	],
	service: [
		r('service', 'api', { selector: 'deployment/api' }),
		r('service', 'db', { selector: 'pod/db' }),
		r('service', 'web', { match: { app: 'web' } }),
		r('service', 'v1', { selector: 'deployment/web-v1' })
	],
	deployment: [r('deployment', 'api'), r('deployment', 'web-v1', { labels: { app: 'web' } }), r('deployment', 'web-v2', { labels: { app: 'web', v: '2' } })],
	pod: [
		r('pod', 'api-1', { meta: { owner: 'deployment/api' } }),
		r('pod', 'api-2', { meta: { owner: 'deployment/api' } }),
		r('pod', 'db'),
		r('pod', 'web-v1-1', { labels: { app: 'web' }, meta: { owner: 'deployment/web-v1' } }),
		r('pod', 'web-v2-1', { labels: { app: 'web', v: '2' }, meta: { owner: 'deployment/web-v2' } }),
		r('pod', 'lone', { labels: { app: 'web' } })
	]
};
const names = (l: { name: string }[]) => l.map((x) => x.name);
const wnames = (c) => c.workloads.map((w) => `${w.kind}/${w.resource.name}`);

describe('buildChain', () => {
	test('a deployment: its routes, service and pods', () => {
		const c = buildChain('deployment', lists.deployment[0], lists);
		expect(names(c.routes)).toEqual(['api']);
		expect(names(c.services)).toEqual(['api']);
		expect(wnames(c)).toEqual(['deployment/api']);
		expect(names(c.pods)).toEqual(['api-1', 'api-2']);
	});
	test("a deployment's pod leads to its deployment", () => {
		const c = buildChain('pod', lists.pod[1], lists);
		expect(wnames(c)).toEqual(['deployment/api']);
		expect(c.routes).toHaveLength(1);
	});
	test('a pod alone, through the service that selects it', () => {
		const c = buildChain('pod', lists.pod[2], lists);
		expect(wnames(c)).toEqual(['pod/db']);
		expect(names(c.services)).toEqual(['db']);
		expect(names(c.pods)).toEqual(['db']);
		expect(c.routes).toEqual([]);
	});
	test('a service and a route find the rest', () => {
		expect(buildChain('service', lists.service[0], lists).pods).toHaveLength(2);
		const c = buildChain('route', lists.route[0], lists);
		expect(names(c.services)).toEqual(['api']);
		expect(wnames(c)).toEqual(['deployment/api']);
	});
	test('a route to an app ends there; a route to nothing keeps itself', () => {
		expect(buildChain('route', lists.route[1], lists).app).toBe('shop');
		const c = buildChain('route', r('route', 'x', { to: { service: 'ghost' } }), lists);
		expect(names(c.routes)).toEqual(['x']);
		expect(c.services).toEqual([]);
	});
	test('a service by labels reaches every deployment and lone pod with them', () => {
		const c = buildChain('service', lists.service[2], lists);
		expect(wnames(c)).toEqual(['deployment/web-v1', 'deployment/web-v2', 'pod/lone']);
		expect(names(c.pods)).toEqual(['web-v1-1', 'web-v2-1', 'lone']);
		expect(names(c.routes)).toEqual(['web']);
	});
	test('a split route leads to all its services, without repeats', () => {
		const c = buildChain('route', lists.route[2], lists);
		expect(names(c.services)).toEqual(['web', 'v1']);
		expect(wnames(c)).toEqual(['deployment/web-v1', 'deployment/web-v2', 'pod/lone']);
		const d = buildChain('deployment', lists.deployment[1], lists);
		expect(names(d.services)).toEqual(['web', 'v1']);
		expect(names(d.routes)).toEqual(['web']);
	});
	test('helpers', () => {
		expect(routeServices(lists.route[1])).toEqual([]);
		expect(reaches(r('service', 'x'), { app: 'web' })).toBe(false);
		expect(reaches(lists.service[2], undefined)).toBe(false);
	});
});
