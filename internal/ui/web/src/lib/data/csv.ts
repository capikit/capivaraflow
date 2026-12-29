import { refusal } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import { timezone } from './days.js';

/** Sends a CSV file into a table, with times read on this computer's clock;
 *  with create, a table is made for it, in the project and folder given. */
export async function sendCSV(table: string, file: File, create?: { projectId: string; folderId: string }): Promise<number> {
	const q = new URLSearchParams({ tz: timezone(), ...(create ? { create: '1', ...create } : {}) });
	const res = await fetch('/api/v1' + wsPath(`/tables/${table}/import?${q}`), {
		method: 'POST',
		credentials: 'same-origin',
		headers: { 'Content-Type': 'text/csv', 'X-Requested-With': 'capivaraflow' },
		body: file
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new Error(refusal(data, res));
	return data.imported;
}
