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
