import type { JobRun } from '#lib/types.js';

/** runState is how a run is shown: a tone and an i18n key. */
export function runState(r: JobRun): { tone: 'ok' | 'busy' | 'bad'; label: string } {
	if (r.status === 'running') return { tone: 'busy', label: 'Running' };
	if (r.status === 'success') return { tone: 'ok', label: 'Succeeded' };
	return { tone: 'bad', label: 'Failed' };
}

/** duration is how long a finished run took, like 3s, 2m 5s or 1h 4m. */
export function duration(r: JobRun): string {
	if (!r.finishedAt) return '';
	const s = Math.max(0, Math.round((Date.parse(r.finishedAt) - Date.parse(r.startedAt)) / 1000));
	if (s < 60) return `${s}s`;
	if (s < 3600) return `${Math.floor(s / 60)}m ${s % 60}s`;
	return `${Math.floor(s / 3600)}h ${Math.floor((s % 3600) / 60)}m`;
}
