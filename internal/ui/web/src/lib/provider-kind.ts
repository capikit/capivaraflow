import { session } from '#lib/session.svelte.js';

/** The kind of one of the workspace's AI providers ('' when it is gone). */
export function providerKind(id: string | undefined): string {
	return (id && session.providers.find((p) => p.id === id)?.kind) || '';
}
