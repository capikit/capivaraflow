import { api } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';

// What names a table: nothing adjusts it when the table, or one of its
// columns, is renamed or deleted, so whoever does it is told first.
interface Use {
	id: string;
	name: string;
	steps?: string[];
}
interface Uses {
	workflows: Use[];
	apps: Use[];
}

const ask = (table: string, column = '') =>
	api.get<Uses>(wsPath(`/tables/${table}/uses${column ? `?column=${encodeURIComponent(column)}` : ''}`)).catch(() => null);

/** "Workflow Welcome (Save the person, Count)", one for each thing. */
const list = (u: Uses, not?: Uses): string[] => {
	const others = (all: Use[], out: Use[] = []) => all.filter((x) => !out.some((y) => y.id === x.id));
	return [
		...others(u.workflows, not?.workflows).map((w) => t('data.use.workflow', { name: w.name, steps: (w.steps ?? []).join(', ') })),
		...others(u.apps, not?.apps).map((a) => t('data.use.app', { name: a.name }))
	];
};
const lines = (head: string, items: string[]) => [t(head), ...items.map((x) => `• ${x}`)].join('\n');

/** Said before a table is deleted. */
export async function usesOfTable(table: string): Promise<string> {
	const u = await ask(table);
	if (!u) return '';
	const all = list(u);
	return all.length ? lines('data.usedBy', all) : t('data.usedBy.none');
}

/** Said before a column is renamed or deleted: what names it, and what uses
 *  the table without naming it, which may read or write whole rows. */
export async function usesOfColumn(table: string, column: string): Promise<string> {
	const [named, whole] = await Promise.all([ask(table, column), ask(table)]);
	if (!named || !whole) return '';
	const mine = list(named);
	const others = list(whole, named);
	return [
		mine.length ? lines('data.column.usedBy', mine) : t('data.column.usedBy.none'),
		others.length ? lines('data.column.others', others) : ''
	]
		.filter(Boolean)
		.join('\n\n');
}
