// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, test } from 'bun:test';
import { buildChain } from './chain';
import type { Resource } from './kinds';

const r = (kind: string, name: string, extra: Record<string, unknown> = {}): Resource => ({ kind, name, ...extra });
const lists = {
	route: [r('route', 'api', { to: { service: 'api', port: 8080 } }), r('route', 'site', { to: { app: 'shop' } })],
	service: [r('service', 'api', { selector: 'deployment/api' }), r('service', 'db', { selector: 'pod/db' })],
	deployment: [r('deployment', 'api')],
	pod: [
		r('pod', 'api-1', { meta: { owner: 'deployment/api' } }),
		r('pod', 'api-2', { meta: { owner: 'deployment/api' } }),
		r('pod', 'db')
	]
};

describe('buildChain', () => {
	test('a deployment: its routes, service and pods', () => {
		const c = buildChain('deployment', lists.deployment[0], lists);
		expect(c.routes.map((x) => x.name)).toEqual(['api']);
		expect(c.service?.name).toBe('api');
		expect(c.workload?.name).toBe('api');
		expect(c.pods.map((x) => x.name)).toEqual(['api-1', 'api-2']);
	});
	test("a deployment's pod leads to its deployment", () => {
		const c = buildChain('pod', lists.pod[1], lists);
		expect(c.workloadKind).toBe('deployment');
		expect(c.workload?.name).toBe('api');
		expect(c.routes).toHaveLength(1);
	});
	test('a pod alone, through the service that selects it', () => {
		const c = buildChain('pod', lists.pod[2], lists);
		expect(c.workloadKind).toBe('pod');
		expect(c.service?.name).toBe('db');
		expect(c.pods.map((x) => x.name)).toEqual(['db']);
		expect(c.routes).toEqual([]);
	});
	test('a service and a route find the rest', () => {
		expect(buildChain('service', lists.service[0], lists).pods).toHaveLength(2);
		const c = buildChain('route', lists.route[0], lists);
		expect(c.service?.name).toBe('api');
		expect(c.workload?.name).toBe('api');
	});
	test('a route to an app ends there; a route to nothing keeps itself', () => {
		expect(buildChain('route', lists.route[1], lists).app).toBe('shop');
		const lone = r('route', 'x', { to: { service: 'ghost' } });
		const c = buildChain('route', lone, lists);
		expect(c.routes.map((x) => x.name)).toEqual(['x']);
		expect(c.service).toBeUndefined();
	});
});
