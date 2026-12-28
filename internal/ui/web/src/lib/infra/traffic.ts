// The access log of domains, as the Access tab shows it.

export interface Access {
	id: string;
	at: string;
	method: string;
	host: string;
	path: string;
	status: number;
	durationMs: number;
	bytes: number;
	ip: string;
	tls: boolean;
	agent?: string;
	service?: string;
}

/** What a firewall did since the server started (its status.details). */
export interface FirewallStats {
	passed: number;
	refused: number;
	wouldRefuse: number;
	last?: { at: string; route: string; address: string; why: string; observed?: boolean }[];
}

export interface Usage {
	route: string;
	requests: number;
	clientErrors: number;
	errors: number;
	bytes: number;
	avgMs: number;
	maxMs: number;
	last: string;
}

/** 1536 → "1.5 KB". */
export function bytes(n: number): string {
	if (!Number.isFinite(n) || n < 1024) return `${Math.max(0, Math.round(n || 0))} B`;
	const units = ['KB', 'MB', 'GB', 'TB'];
	let v = n / 1024;
	let i = 0;
	while (v >= 1024 && i < units.length - 1) {
		v /= 1024;
		i++;
	}
	return `${v < 10 ? v.toFixed(1) : Math.round(v)} ${units[i]}`;
}

/** 850 → "850 ms", 2300 → "2.3 s". */
export function duration(ms: number): string {
	if (ms < 1000) return `${Math.max(0, Math.round(ms))} ms`;
	return `${(ms / 1000).toFixed(ms < 10000 ? 1 : 0)} s`;
}

/** How an answer reads: server errors stand out, client errors less. */
export function statusTone(code: number): 'error' | 'warn' | 'ok' {
	if (code >= 500) return 'error';
	if (code >= 400) return 'warn';
	return 'ok';
}

/** The arguments of the logs action; empty choices are left out. */
export function logArgs(f: { since: string; status: string; path: string }): Record<string, unknown> {
	const out: Record<string, unknown> = { limit: 200 };
	if (f.since) out.since = f.since;
	if (f.status) out.status = f.status;
	if (f.path.trim()) out.path = f.path.trim();
	return out;
}
