import { api } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import type { Credential, ParamOption } from '#lib/types.js';

/**
 * connectionOptions lists the workspace's connections for the "from a
 * connection" choices of application and job forms. Applications and jobs
 * refer to a connection by name; its values are never sent to the browser.
 */
export async function connectionOptions(): Promise<ParamOption[]> {
	try {
		const list = await api.get<Credential[]>(wsPath('/credentials'));
		return list.map((c) => ({ value: c.name, label: c.name }));
	} catch {
		return [];
	}
}
