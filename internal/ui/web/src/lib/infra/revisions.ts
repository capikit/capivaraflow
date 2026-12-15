import type { RolloutStatus, ServiceRevision } from '#lib/types.js';

type Tone = 'ok' | 'busy' | 'bad' | 'off';

/**
 * revisionState is how a revision's rollout is shown: a tone and an i18n
 * key. An older revision still "progressing" was replaced before it got
 * ready.
 */
export function revisionState(r: ServiceRevision, current = true): { tone: Tone; label: string } {
	if (r.state === 'complete') return { tone: 'ok', label: 'Rolled out' };
	if (r.state === 'failed') return { tone: 'bad', label: 'Failed' };
	if (!current) return { tone: 'off', label: 'Replaced before it was ready' };
	return { tone: 'busy', label: 'Rolling out' };
}

/** revisionWho is who made a revision, for display ('' when unknown). */
export function revisionWho(r: ServiceRevision): string {
	if (r.actorName) return r.actorName;
	if (r.actor === 'system') return 'capivaraflow';
	return '';
}

/**
 * revisionChanges sums up what a revision changed as i18n keys (with a
 * number for "back to revision n"): the first revision, a rollback, or the
 * changed parts (change.image, change.env…).
 */
export function revisionChanges(r: ServiceRevision): { key: string; n?: number }[] {
	if (r.restoredFrom) return [{ key: 'Back to revision {n}', n: r.restoredFrom }];
	if (!r.changes?.length) return [{ key: 'First version' }];
	return r.changes.map((c) => ({ key: 'change.' + c }));
}

/**
 * rolloutNote is what an application's card says about its rollout: only a
 * failed update, or one the orchestrator undid, needs a note.
 */
export function rolloutNote(ro?: RolloutStatus): { key: string; n?: number; reason?: string } | null {
	if (!ro) return null;
	if (ro.state === 'rolled-back')
		return { key: 'infra.rollout.rolledBack', n: ro.restoredFrom, reason: ro.reason };
	if (ro.state === 'failed') return { key: 'infra.rollout.failed', n: ro.revision, reason: ro.reason };
	return null;
}
