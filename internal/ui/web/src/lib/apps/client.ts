import { api } from '#lib/api.js';

// Calls an app's blocks make, the same for the editor preview and visitors.
const base = (slug: string, block: string) => `/apps/${encodeURIComponent(slug)}/blocks/${encodeURIComponent(block)}`;

/** query: the page's filter values, as a query string ("f.<id>=value&…"). */
export const appData = <T = any>(slug: string, block: string, query = '') => api.get<T>(base(slug, block) + '/data' + (query ? '?' + query : ''));
export const filterOptions = (slug: string, filter: string) =>
	api.get<{ options: string[] }>(`/apps/${encodeURIComponent(slug)}/filters/${encodeURIComponent(filter)}/options`).then((r) => r.options ?? []);
/** running: the workflow goes on (it waits for somebody, or takes long), so its answer does not come to the page. */
type BlockRun = { ok: boolean; message?: string; output?: string; running?: boolean };
export const submitForm = (slug: string, block: string, values: Record<string, unknown>) =>
	api.post<BlockRun>(base(slug, block) + '/submit', { values });
export const pressButton = (slug: string, block: string) =>
	api.post<BlockRun>(base(slug, block) + '/press', {});

// Rows of an editable table block. The server only lets workspace members
// do what the block's author turned on, on the block's own columns.
export const addRow = (slug: string, block: string, values: Record<string, unknown>) => api.post<{ id: number; shown: boolean }>(base(slug, block) + '/rows', { values });
export const editRow = (slug: string, block: string, id: number, values: Record<string, unknown>) =>
	api.patch<{ id: number; shown: boolean }>(base(slug, block) + '/rows/' + id, { values });
export const deleteRow = (slug: string, block: string, id: number) => api.del(base(slug, block) + '/rows/' + id);
