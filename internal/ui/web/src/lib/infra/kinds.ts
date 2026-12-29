import { parse, stringify } from 'yaml';

// The infrastructure kinds as the server describes them (GET /infra/kinds),
// the objects it lists, and the small conversions the panels need.

export interface KindField {
	name: string;
	label?: string;
	section?: string;
	type: string; // string, int, number, bool, strings, map, target, object
	help: string;
	enum?: string[];
	required?: boolean;
	writeOnly?: boolean;
	/** The field this one takes the place of: writing one empties the other. */
	instead?: string;
	/** What the field left out stands for, when that is not nothing. */
	default?: unknown;
}

export interface KindAction {
	name: string;
	help: string;
	mode: 'call' | 'stream' | 'tunnel' | 'terminal';
	args?: KindField[];
	write?: boolean;
	scope?: 'kind';
}

export interface Kind {
	name: string;
	title: string;
	help: string;
	create: boolean;
	edit: boolean;
	delete: boolean;
	imageNames?: boolean;
	domainNames?: boolean;
	fields: KindField[];
	actions?: KindAction[];
}

export interface ResourceStatus {
	state: 'ready' | 'progressing' | 'failed' | 'stopped' | 'idle' | 'unknown';
	reason?: string;
	message?: string;
	summary?: string;
	details?: unknown;
}

export interface ResourceMeta {
	createdAt?: string;
	updatedAt?: string;
	owner?: string;
	managedBy?: { workflow: string; workflowName?: string; node?: string };
	/** The workflow that let it go (no owner since). */
	releasedFrom?: string;
	version?: number;
}

/** An object as the API sends it: flat, its spec fields next to kind and name. */
export type Resource = {
	kind: string;
	name: string;
	project?: string;
	labels?: Record<string, string>;
	status?: ResourceStatus;
	meta?: ResourceMeta;
	[field: string]: unknown;
};

export interface Change {
	field: string;
	before?: unknown;
	after?: unknown;
}

export interface Filled {
	what: string; // image, port, volume, secret
	value: string;
}

export interface Outcome {
	kind: string;
	name: string;
	action: 'created' | 'updated' | 'unchanged' | 'deleted' | 'released';
	dryRun?: boolean;
	changes?: Change[];
	message: string;
	/** What the template of a new container wrote. */
	filled?: Filled[];
	/** The domains that lead to a container being deleted. */
	domains?: string[];
}

const reserved = new Set(['kind', 'name', 'project', 'labels', 'status', 'meta']);

/** The path of a kind, or of one resource of it (names may hold / and :). */
export const kindPath = (kind: string, name?: string) =>
	`/infra/${kind}` + (name === undefined ? '' : `/${encodeURIComponent(name)}`);

/** tone is how a state is drawn by StateDot. */
export function tone(s?: ResourceStatus): 'ok' | 'busy' | 'bad' | 'off' {
	switch (s?.state) {
		case 'ready':
			return 'ok';
		case 'progressing':
			return 'busy';
		case 'failed':
			return 'bad';
		default:
			return 'off';
	}
}

/**
 * The YAML a resource is edited as: no status or meta; kind, name, project
 * and labels first, then its fields in the kind's order.
 */
export function toYAML(r: Resource, k?: Kind): string {
	const order = ['kind', 'name', 'project', 'labels', ...(k?.fields ?? []).map((f) => f.name)];
	const rank = (key: string) => {
		const i = order.indexOf(key);
		return i < 0 ? order.length : i;
	};
	const keys = Object.keys(r)
		.filter((key) => key !== 'status' && key !== 'meta')
		.sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
	const out: Record<string, unknown> = {};
	for (const key of keys) out[key] = r[key];
	return stringify(out, { lineWidth: 0 });
}

/** A starting file for a new resource of a kind. */
export function template(k: Kind): string {
	const example = examples[k.name];
	if (example) return example;
	let s = `kind: ${k.name}\nname: \n`;
	for (const f of k.fields) if (f.required) s += `${f.name}: \n`;
	return s;
}

const examples: Record<string, string> = {
	container: 'kind: container\nname: \nimage: nginx:1.27-alpine\nport: 80\n',
	domain: 'kind: domain\nname: \nto: \n',
	job: 'kind: job\nname: \nimage: alpine:3\ncommand: [echo, hello]\n',
	volume: 'kind: volume\nname: \n',
	secret: 'kind: secret\nname: \ndata:\n  password: \n',
	config: 'kind: config\nname: \ndata:\n  LOG_LEVEL: info\n',
	network: 'kind: network\nname: \n',
	// no example address: one left in by mistake would be let in by a firewall
	addresses: 'kind: addresses\nname: \ncidrs: []\n',
	firewall: 'kind: firewall\nname: \ndomains: []\nallow: []\nmode: observe\n',
	image: 'kind: image\nname: alpine:3\n',
	build: 'kind: build\nname: \ndockerfile: |\n  FROM alpine:3\n'
};

/** parseOne reads the one resource a YAML text holds. */
export function parseOne(text: string): Resource {
	const v = parse(text);
	if (!v || typeof v !== 'object' || Array.isArray(v)) throw new Error('yaml');
	return v as Resource;
}

/**
 * patchOf is what an edited file changes, as a JSON merge patch: the fields
 * it holds, and null for the fields it no longer has (they are removed).
 */
export function patchOf(before: Resource, after: Resource): Record<string, unknown> {
	const patch: Record<string, unknown> = { ...after };
	delete patch.status;
	delete patch.meta;
	for (const k of Object.keys(before)) {
		if (!reserved.has(k) && !(k in after)) patch[k] = null;
	}
	// A label taken out is sent empty, which removes it.
	const removed = Object.keys(before.labels ?? {}).filter((k) => !(k in (after.labels ?? {})));
	if (removed.length) patch.labels = { ...(after.labels ?? {}), ...Object.fromEntries(removed.map((k) => [k, ''])) };
	if (before.project && !after.project) patch.project = 'none';
	return patch;
}

/** show writes a value of a change or an action's answer for people. */
export function show(v: unknown): string {
	if (v === undefined || v === null) return '—';
	if (typeof v === 'string') return v;
	return stringify(v, { lineWidth: 0 }).trimEnd();
}

/** argValues turns an action form's text into its arguments. */
export function argValues(args: KindField[], form: Record<string, unknown>): Record<string, unknown> {
	const out: Record<string, unknown> = {};
	for (const a of args) {
		const v = form[a.name];
		if (v === undefined || v === '' || v === false) continue;
		if (a.type === 'int' || a.type === 'number') out[a.name] = Number(v);
		else if (a.type === 'strings') out[a.name] = String(v).split(/\s+/).filter(Boolean);
		else out[a.name] = v;
	}
	return out;
}

/** The sections of a kind's form, in the order its fields come. */
export function sectionsOf(k: Kind): string[] {
	const out: string[] = ['general'];
	for (const f of k.fields) {
		const s = f.section || 'general';
		if (!out.includes(s)) out.push(s);
	}
	return out;
}

/** mapRows turns a map field into rows; a nested value is written as YAML. */
export function mapRows(v: unknown): { key: string; value: string }[] {
	if (!v || typeof v !== 'object' || Array.isArray(v)) return [];
	return Object.entries(v as Record<string, unknown>).map(([key, val]) => ({
		key,
		value: val !== null && typeof val === 'object' ? stringify(val, { lineWidth: 0, collectionStyle: 'flow' }).trim() : String(val ?? '')
	}));
}

/** rowsToMap is the map the rows make: rows without a key are left out, a
 * value in braces is read as YAML ({secret: db, key: password}). */
export function rowsToMap(rows: { key: string; value: string }[]): Record<string, unknown> | undefined {
	const out: Record<string, unknown> = {};
	for (const r of rows) {
		const key = r.key.trim();
		if (!key) continue;
		let val: unknown = r.value;
		if (/^\s*\{.*\}\s*$/.test(r.value)) {
			try {
				val = parse(r.value);
			} catch {
				/* kept as text */
			}
		}
		out[key] = val;
	}
	return Object.keys(out).length ? out : undefined;
}

const states: Record<string, string> = {
	ready: 'Ready',
	progressing: 'Starting',
	failed: 'Failed',
	stopped: 'Stopped',
	idle: 'Idle',
	unknown: 'Unknown'
};

/** The i18n key of a resource's state, in the word that fits its kind: a job
 *  under way runs, it is not about to start; nor is a container that answers
 *  while another version takes its place. */
export function stateLabel(r: Pick<Resource, 'kind' | 'status'>): string {
	const s = r.status;
	if (s?.state === 'progressing') {
		if (s.reason === 'Paused') return 'infra.reason.Paused';
		if (s.reason === 'Updating') return 'infra.reason.Updating';
		if (r.kind === 'job') return 'Running';
		if (r.kind === 'build') return 'Building';
	}
	return states[s?.state ?? 'unknown'];
}

/** The service of a container is made by it, and a workflow's resources by
 * the workflow: they change through their owner. */
export const ownedElsewhere = (r: Resource) => !!r.meta?.owner || !!r.meta?.managedBy;

/** The address of a resource's own page. */
export const resourceHref = (kind: string, name: string) => `/infra/${kind}/${encodeURIComponent(name)}`;

/** A kind counted by state (GET /infra/summary). */
export type Tally = { total: number; ok: number; busy: number; bad: number; off: number };
/** The overview of the workspace's infrastructure (GET /infra/summary). */
export type Summary = {
	kinds: Record<string, Tally>;
	containers: Tally;
	failed: { kind: string; name: string; reason?: string; message?: string }[];
	unavailable?: string[];
};
