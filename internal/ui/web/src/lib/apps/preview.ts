import { api } from '#lib/api.js';
import { wsPath } from '#lib/session.svelte.js';
import type { AppFilter } from '#lib/types.js';
import { appData } from './client.js';
import type { Source } from './source.js';

/** Reads for a page as it is on the screen, saved or not. Its videos are the
 *  exception: a file is only played from the saved app. */
export function preview(app: () => string, filters: () => AppFilter[]): Source {
	const ask = <T>(body: object, query = '') => api.post<T>(wsPath(`/apps/${encodeURIComponent(app())}/preview`) + (query ? '?' + query : ''), body);
	return {
		filters,
		data: (block, query) =>
			block.type === 'video'
				? appData(app(), block.id, query)
				: ask({ block: { id: block.id, type: block.type, props: block.props }, filters: filters() }, query),
		options: (filter) => ask<{ options?: string[] }>({ filter }).then((r) => r.options ?? [])
	};
}
