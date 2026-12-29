// Providers come in two groups: official APIs that need only a key (or a
// local server address), and coding tools installed on the server that
// capivaraflow adapts (their own login, plan and agent loop).
import type { Provider, ProviderAccess } from '#lib/types.js';

export const ACCESS_GROUPS: { access: ProviderAccess; title: string; hint: string }[] = [
	{ access: 'api', title: 'provider.group.api', hint: 'provider.group.api.d' },
	{ access: 'cli', title: 'provider.group.cli', hint: 'provider.group.cli.d' }
];

/** Splits providers by access, keeping their order and dropping empty groups. */
export function groupProviders(list: Provider[]) {
	return ACCESS_GROUPS.map((g) => ({ ...g, items: list.filter((p) => (p.access ?? 'api') === g.access) })).filter((g) => g.items.length);
}

/** Why a provider that was just saved did not pass its test: a title and a hint
 *  (texts of the dictionary) and the words the provider, or the network, gave. */
export interface Refusal { title: string; hint?: string; said: string; untested?: boolean }

export function whyNot(e: unknown): Refusal {
	const { code, body, message } = e as { code?: string; body?: { error?: { problem?: string; said?: string } }; message?: string };
	const said = body?.error?.said ?? message ?? '';
	if (code === 'no_model_list') return { title: 'provider.test.nolist', hint: 'provider.test.nolist.d', said, untested: true };
	const problem = body?.error?.problem;
	if (problem === 'auth' || problem === 'access') return { title: 'provider.test.key', said };
	if (problem === 'network') return { title: 'provider.test.network', hint: 'provider.test.network.d', said };
	return { title: 'provider.test.failed', said };
}
