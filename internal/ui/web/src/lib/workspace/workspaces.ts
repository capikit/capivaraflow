// Making a workspace, and what the panel does when one is no longer there for
// the person (deleted, or left).
import { goto } from '$app/navigation';
import { toast } from 'svelte-sonner';
import { api, ApiError } from '#lib/api.js';
import { askText } from '#lib/ask/ask.svelte.js';
import { dock } from '#lib/assistant/dock.svelte.js';
import { session, switchWorkspace } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type { Workspace } from '#lib/types.js';

/** What a workspace holds and what is at work in it, as the server counts it
 *  (internal/domain/workspace.go). */
export interface Contents {
	projects: number;
	workflows: number;
	active: number;
	tables: number;
	rows: number;
	apps: number;
	connections: number;
	providers: number;
	rooms: number;
	pictures: number;
	members: number;
	infra: Record<string, number>;
	runs: number;
	answers: number;
	manifests: number;
}

/** Asks for a name and makes a workspace, which becomes the one shown. */
export async function newWorkspace() {
	const name = await askText({ title: t('ws.new'), body: t('ws.new.d'), label: t('Name'), action: t('Create'), max: 200 });
	if (!name) return;
	try {
		const made = await api.post<Workspace>('/workspaces', { name });
		session.workspaces.push(made);
		switchWorkspace(made.id);
		await goto('/');
		toast.success(t('ws.created', { name: made.name }));
	} catch (e) {
		toast.error(e instanceof ApiError ? e.message : t('error.generic'));
	}
}

/** Takes a workspace the person no longer has off the panel, and shows the
 *  first of the others. */
export async function leaveBehind(id: string) {
	dock.hide();
	session.workspaces = session.workspaces.filter((w) => w.id !== id);
	switchWorkspace(session.workspaces[0]?.id ?? '');
	await goto('/');
}
