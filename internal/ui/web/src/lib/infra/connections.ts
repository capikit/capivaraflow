import { api } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import type { Credential, ParamOption } from '#lib/types.js';

/** The connection type that holds a container registry login. */
export const registryType = 'dockerRegistry';

/** Connections an application or job form offers (names only). */
export type ConnectionChoices = {
	/** every connection, for env values and files */
	all: ParamOption[];
	/** container registry logins, for the optional registry field */
	registries: ParamOption[];
};

/**
 * connectionOptions lists the workspace's connections for application and
 * job forms. Applications and jobs refer to a connection by name; its values
 * are never sent to the browser.
 */
export async function connectionOptions(): Promise<ConnectionChoices> {
	try {
		const list = await api.get<Credential[]>(wsPath('/credentials'));
		const opt = (c: Credential) => ({ value: c.name, label: c.name });
		return {
			all: list.map(opt),
			registries: list.filter((c) => c.type === registryType).map(opt)
		};
	} catch {
		return { all: [], registries: [] };
	}
}
