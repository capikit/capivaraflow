// @ts-nocheck: run with `bun test`, whose types svelte-check does not load.
import { describe, expect, it } from 'bun:test';
import { revisionChanges, revisionState, revisionWho, rolloutNote } from './revisions.js';

describe('revisions', () => {
	it('sums up what a revision changed', () => {
		expect(revisionChanges({ changes: [] })).toEqual([{ key: 'First version' }]);
		expect(revisionChanges({ changes: ['image', 'env'] })).toEqual([
			{ key: 'change.image' },
			{ key: 'change.env' }
		]);
		expect(revisionChanges({ changes: ['image'], restoredFrom: 2 })).toEqual([
			{ key: 'Back to revision {n}', n: 2 }
		]);
	});
	it('shows states and who', () => {
		expect(revisionState({ state: 'failed' }).tone).toBe('bad');
		expect(revisionState({ state: 'progressing' }).tone).toBe('busy');
		expect(revisionState({ state: 'progressing' }, false).tone).toBe('off');
		expect(revisionWho({ actor: 'system' })).toBe('capivaraflow');
		expect(revisionWho({ actor: 'u1', actorName: 'Ana' })).toBe('Ana');
		expect(revisionWho({ actor: 'wf1' })).toBe('');
	});
	it('notes only failed or undone updates', () => {
		expect(rolloutNote({ revision: 3, state: 'complete' })).toBeNull();
		expect(rolloutNote({ revision: 3, state: 'rolled-back', restoredFrom: 1, reason: 'x' })).toEqual({
			key: 'infra.rollout.rolledBack',
			n: 1,
			reason: 'x'
		});
		expect(rolloutNote({ revision: 2, state: 'failed', reason: 'y' })?.n).toBe(2);
	});
});
