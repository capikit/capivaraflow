import { toast } from 'svelte-sonner';
import { api, ApiError } from '#lib/api.js';
import { confirmAction } from '#lib/ask/ask.svelte.js';
import { wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';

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

export async function remove(path: string, name: string, done: () => unknown, body?: string) {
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
