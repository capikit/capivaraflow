import type { Resource } from './kinds.js';

// The way in to a resource from outside: the routes that reach its
// service, the service, the deployment or pod behind it, and its pods.
// Built from the lists of those four kinds (route, service, deployment,
// pod).

export interface Chain {
	routes: Resource[];
	/** A route to a low-code app ends there. */
	app?: string;
	service?: Resource;
	workloadKind: 'deployment' | 'pod';
	workload?: Resource;
	pods: Resource[];
}

export interface Lists {
	route: Resource[];
	service: Resource[];
	deployment: Resource[];
	pod: Resource[];
}

/** The kinds that have a way in. */
export const chained = new Set(['route', 'service', 'deployment', 'pod']);

const target = (r: Resource) => (r.to ?? {}) as { service?: string; app?: string };

/** buildChain finds the chain of a resource in the lists. */
export function buildChain(kind: string, r: Resource, l: Lists): Chain {
	if (kind === 'route' && target(r).app) return { routes: [r], app: target(r).app, workloadKind: 'deployment', pods: [] };

	let service: Resource | undefined;
	let wk: 'deployment' | 'pod' = 'deployment';
	let wname = '';
	if (kind === 'route') {
		service = l.service.find((s) => s.name === target(r).service);
	} else if (kind === 'service') {
		service = r;
	} else if (kind === 'deployment') {
		wname = r.name;
	} else {
		const owner = r.meta?.owner ?? '';
		if (owner.startsWith('deployment/')) wname = owner.slice('deployment/'.length);
		else [wk, wname] = ['pod', r.name];
	}
	if (service) {
		const [k, n] = String(service.selector ?? '').split('/');
		if (k === 'pod' || k === 'deployment') [wk, wname] = [k, n];
	} else if (wname) {
		const sel = `${wk}/${wname}`;
		service = l.service.find((s) => s.selector === sel) ?? l.service.find((s) => s.name === wname);
	}
	const workload = wname ? l[wk].find((x) => x.name === wname) : undefined;
	const pods = wk === 'pod' ? (workload ? [workload] : []) : l.pod.filter((p) => p.meta?.owner === `deployment/${wname}`);
	let routes = service ? l.route.filter((x) => target(x).service === service!.name) : [];
	if (kind === 'route' && !routes.some((x) => x.name === r.name)) routes = [r, ...routes];
	return { routes, service, workloadKind: wk, workload, pods };
}
