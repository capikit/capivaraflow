import { getContext, setContext } from 'svelte';
import type { ColumnType, DataTable } from '#lib/types.js';

// The columns a field can be filled with: whoever draws the fields knows the
// tables (an app's editor), the field only asks (ColumnPicker).

export type ColumnChoice = { name: string; type: ColumnType };

/** What capivaraflow fills in every table. */
const OWN: ColumnChoice[] = [
	{ name: 'id', type: 'number' },
	{ name: 'created_at', type: 'date' },
	{ name: 'updated_at', type: 'date' }
];

/** The columns of the tables named, each name once; none when no table is known. */
export function columnsOf(tables: Pick<DataTable, 'name' | 'columns'>[], names: unknown[]): ColumnChoice[] {
	const known = tables.filter((x) => names.includes(x.name));
	if (!known.length) return [];
	const byName = new Map<string, ColumnChoice>();
	for (const c of [...known.flatMap((x) => x.columns), ...OWN]) if (!byName.has(c.name)) byName.set(c.name, { name: c.name, type: c.type });
	return [...byName.values()];
}

const KEY = Symbol('columns');
export const provideColumns = (columns: () => ColumnChoice[]) => setContext(KEY, columns);
export const useColumns = (): (() => ColumnChoice[]) => getContext<(() => ColumnChoice[]) | undefined>(KEY) ?? (() => []);
