import { api } from '#lib/api.js';
import { ws, wsPath } from '#lib/session.svelte.js';
import { kindPath, type Resource } from './kinds.js';
import type { Choices, Template } from './templates.js';

/** What the form of a kind offers to pick from; what cannot be read is left out. */
export async function choicesFor(kind: string): Promise<Choices> {
	// The panel's own domain is one of the System workspace.
	const out: Choices = { templates: [], containers: [], apps: [], panel: kind === 'domain' && !!ws()?.system };
	if (kind !== 'container' && kind !== 'domain') return out;
	const containers = api.get<Resource[]>(wsPath(kindPath('container'))).catch(() => []);
	if (kind === 'container') {
		const list = await api
			.post<{ result?: Template[] } | Template[]>(wsPath(`${kindPath('container')}/actions/templates`), { args: {} })
			.catch(() => []);
		out.templates = (Array.isArray(list) ? list : list.result) ?? [];
	} else {
		out.apps = (await api.get<{ name: string; slug: string }[]>(wsPath('/apps')).catch(() => [])) ?? [];
	}
	out.containers = (await containers) ?? [];
	return out;
}
