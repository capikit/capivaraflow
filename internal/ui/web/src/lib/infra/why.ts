import type { Resource } from './kinds.js';

// Whether something works, as the server follows it (the action why of a
// container or a domain): the path a visitor takes, and where it breaks the
// cause and what solves it.

/** A sentence of the server: a code the dictionary knows, and its words. */
export interface Said {
	code: string;
	args?: Record<string, string>;
	text: string;
}

export interface Stop extends Said {
	what: 'domain' | 'https' | 'firewall' | 'port' | 'copies' | 'app' | 'panel' | 'redirect';
	state: 'ok' | 'failed' | 'starting' | 'off' | 'note';
}

export interface Solve extends Said {
	command?: string;
	kind?: string;
	name?: string;
	/** Done to it with a button. */
	action?: string;
	/** The fields a button changes. */
	set?: Record<string, unknown>;
}

export interface Why {
	kind: string;
	name: string;
	works: boolean;
	summary?: string;
	path: Stop[];
	/** What is wrong. When it works, this is about a new version that does
	 * not, while the one before goes on answering. */
	reason?: Said;
	cause?: Said;
	solve?: Solve;
	lines?: string[];
	refused?: Refused;
}

/** The last update of a container, when it was given up on: the version
 * before is back in its place (back, with the number now since then). */
export interface Refused {
	version: number;
	reason: Said;
	lines?: string[];
	back?: number;
	now?: number;
}

/** One stretch of the path: a way in (a domain with its HTTPS and firewall,
 * or a published port), or what answers in the end. */
export type Stretch = Stop[];

/** stretches splits the path where a new way in starts and where they all
 * meet, so that several domains do not read as one long line. */
export function stretches(path: Stop[]): Stretch[] {
	const out: Stretch[] = [];
	const ends = new Set(['copies', 'app', 'panel', 'redirect']);
	for (const s of path) {
		const starts = s.what === 'domain' || s.what === 'port' || ends.has(s.what);
		if (starts || !out.length) out.push([s]);
		else out[out.length - 1].push(s);
	}
	return out;
}

/** What the button of a solution does: act now, open the form, go to the
 * other resource, or nothing (there are only words). */
export function remedy(w: Why): 'act' | 'set' | 'edit' | 'go' | null {
	const s = w.solve;
	if (!s?.kind || !s.name) return null;
	if (s.action) return 'act';
	if (s.set && Object.keys(s.set).length) return 'set';
	return s.kind === w.kind && s.name === w.name ? 'edit' : 'go';
}

/** The copies of a container, from its status. */
export interface Copy {
	id: string;
	name: string;
	state: string;
	ready: boolean;
	exitCode: number;
	startedAt?: string;
	check?: 'starting' | 'unready' | 'unhealthy';
}
export const copiesOf = (r: Resource): Copy[] => ((r.status?.details as { replicas?: Copy[] } | undefined)?.replicas ?? []);
