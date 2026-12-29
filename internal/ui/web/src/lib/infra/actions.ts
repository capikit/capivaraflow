import { toast } from 'svelte-sonner';
import { api, ApiError } from '#lib/api.js';
import { confirmAction } from '#lib/ask/ask.svelte.js';
import { wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import { kindPath, type Outcome } from './kinds.js';

// Shared actions of the infrastructure panels: each reports its outcome
// in a toast and calls done (usually a reload) when it worked.

export function fail(e: unknown) {
	toast.error(e instanceof ApiError ? e.message : t('error.generic'));
}

export async function act(path: string, message: string, done: () => unknown) {
	try {
		await api.post(wsPath(path));
		toast.success(message);
		await done();
	} catch (e) {
		fail(e);
	}
}

export async function remove(path: string, name: string, done: () => unknown, note?: string | (() => Promise<string | undefined>)) {
	const body = typeof note === 'function' ? await note() : note;
	if (
		!(await confirmAction({
			title: t('confirm.delete', { name }),
			body,
			action: t('Delete'),
			destructive: true
		}))
	)
		return;
	try {
		await api.del(wsPath(path));
		toast.success(t('Deleted {name}', { name }));
		await done();
	} catch (e) {
		fail(e);
	}
}

/** What deleting a resource leaves behind, said before it is done: a
 * volume's files go, and the image of a build that nothing uses; a
 * container's stay, and the domains that lead to it lead nowhere. */
export async function deleteNote(kind: string, name: string): Promise<string | undefined> {
	if (kind === 'volume') return t('infra.volume.delete.body');
	if (kind === 'build') return t('image.delete.body');
	if (kind !== 'container') return undefined;
	const plan = await api.del<Outcome>(wsPath(kindPath(kind, name) + '?dryRun=1')).catch(() => null);
	const domains = plan?.domains ?? [];
	return [t('infra.container.delete.body'), domains.length ? t('infra.container.delete.domains', { domains: domains.join(', ') }) : ''].filter(Boolean).join(' ');
}
