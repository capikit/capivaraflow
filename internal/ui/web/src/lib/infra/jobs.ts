import type { JobRun } from '#lib/types.js';

/**
 * pendingRetry tells whether a failed attempt waits to be tried again. A
 * failed attempt keeps its retry time once the next one started, so this
 * holds only for a job's newest run (latest); for a list, use waitingRetries.
 */
export function pendingRetry(r: JobRun, latest: boolean): boolean {
	return latest && r.status === 'error' && !!r.retryAt;
}

/** waitingRetries: the ids of failed attempts whose next attempt has not started. */
export function waitingRetries(runs: JobRun[]): Set<string> {
	const key = (r: JobRun, n: number) => `${r.retryOf || r.id}/${n}`;
	const seen = new Set(runs.map((r) => key(r, r.attempt ?? 1)));
	return new Set(
		runs
			.filter((r) => pendingRetry(r, true) && !seen.has(key(r, (r.attempt ?? 1) + 1)))
			.map((r) => r.id)
	);
}

/** runState is how a run is shown: a tone and an i18n key. */
export function runState(
	r: JobRun,
	waiting = false
): { tone: 'ok' | 'busy' | 'bad'; label: string } {
	if (r.status === 'running') return { tone: 'busy', label: 'Running' };
	if (r.status === 'success') return { tone: 'ok', label: 'Succeeded' };
	if (waiting) return { tone: 'busy', label: 'Retrying' };
	return { tone: 'bad', label: 'Failed' };
}

/** attempt is a retried job's attempt as {n, total}, or null without retries. */
export function attempt(r: JobRun): { n: number; total: number } | null {
	if (!r.attempts || r.attempts <= 1) return null;
	return { n: r.attempt ?? 1, total: r.attempts };
}

/** duration is how long a finished run took, like 3s, 2m 5s or 1h 4m. */
export function duration(r: JobRun): string {
	if (!r.finishedAt) return '';
	const s = Math.max(0, Math.round((Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 1000));
	if (s < 60) return `${s}s`;
	if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
	return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}
