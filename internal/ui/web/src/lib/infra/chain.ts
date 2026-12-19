import type { Resource } from './kinds.js';

// The way in to a resource from outside: the routes that reach its
// services, the services, the deployments or pods behind them, and their
// pods. Built from the lists of those four kinds (route, service,
// deployment, pod). A route may share its traffic among services, and a
// service of one's own reaches every deployment and pod with some labels,
// so each step may hold several.

export type WorkloadKind = 'deployment' | 'pod';

export interface Workload {
	kind: WorkloadKind;
	resource: Resource;
}

export interface Chain {
	routes: Resource[];
	/** A route to a low-code app ends there. */
	app?: string;
	services: Resource[];
	workloads: Workload[];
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

type Target = { service?: string; app?: string; split?: { service?: string }[] };
const target = (r: Resource) => (r.to ?? {}) as Target;

/** The services a route sends its traffic to. */
export function routeServices(r: Resource): string[] {
	const t = target(r);
	if (t.split?.length) return t.split.map((s) => s.service ?? '').filter(Boolean);
	return t.service ? [t.service] : [];
}

const match = (s: Resource) => (s.match ?? {}) as Record<string, string>;

/** Whether a service of one's own reaches a resource with these labels. */
export function reaches(s: Resource, labels: Record<string, string> | undefined): boolean {
	const m = Object.entries(match(s));
	return m.length > 0 && m.every(([k, v]) => labels?.[k] === v);
}

const ownerOf = (p: Resource) => p.meta?.owner ?? '';

/** The deployments and pods a service leads to. */
function behind(s: Resource, l: Lists): Workload[] {
	const [k, n] = String(s.selector ?? '').split('/');
	if (k === 'deployment' || k === 'pod') {
		const found = l[k].find((x) => x.name === n);
		return found ? [{ kind: k, resource: found }] : [];
	}
	return [
		...l.deployment.filter((d) => reaches(s, d.labels)).map((d) => ({ kind: 'deployment' as const, resource: d })),
		...l.pod.filter((p) => !ownerOf(p) && reaches(s, p.labels)).map((p) => ({ kind: 'pod' as const, resource: p }))
	];
}

/** The services that lead to a deployment or pod. */
function infront(w: Workload, l: Lists): Resource[] {
	const sel = `${w.kind}/${w.resource.name}`;
	return l.service.filter((s) => s.selector === sel || reaches(s, w.resource.labels));
}

function unique<T>(list: T[], key: (x: T) => string): T[] {
	const seen = new Set<string>();
	return list.filter((x) => {
		const k = key(x);
		if (seen.has(k)) return false;
		seen.add(k);
		return true;
	});
}

/** buildChain finds the chain of a resource in the lists. */
export function buildChain(kind: string, r: Resource, l: Lists): Chain {
	if (kind === 'route' && target(r).app) return { routes: [r], app: target(r).app, services: [], workloads: [], pods: [] };

	let services: Resource[] = [];
	let workloads: Workload[] = [];
	if (kind === 'route') {
		const names = routeServices(r);
		services = l.service.filter((s) => names.includes(s.name));
	} else if (kind === 'service') {
		services = [r];
	} else {
		let w: Workload | undefined;
		if (kind === 'deployment') w = { kind: 'deployment', resource: r };
		else if (ownerOf(r).startsWith('deployment/')) {
			const d = l.deployment.find((x) => x.name === ownerOf(r).slice('deployment/'.length));
			w = d ? { kind: 'deployment', resource: d } : undefined;
		} else w = { kind: 'pod', resource: r };
		if (w) {
			workloads = [w];
			services = infront(w, l);
		}
	}
	if (kind === 'route' || kind === 'service') workloads = services.flatMap((s) => behind(s, l));
	workloads = unique(workloads, (w) => `${w.kind}/${w.resource.name}`);
	services = unique(services, (s) => s.name);

	const pods = unique(
		workloads.flatMap((w) => (w.kind === 'pod' ? [w.resource] : l.pod.filter((p) => ownerOf(p) === `deployment/${w.resource.name}`))),
		(p) => p.name
	);
	const names = new Set(services.map((s) => s.name));
	let routes = l.route.filter((x) => routeServices(x).some((n) => names.has(n)));
	if (kind === 'route' && !routes.some((x) => x.name === r.name)) routes = [r, ...routes];
	return { routes, services, workloads, pods };
}
