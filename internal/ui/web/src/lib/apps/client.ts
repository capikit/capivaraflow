import { api } from '#lib/api.js';

// Calls an app's blocks make, the same for the editor preview and visitors.
const base = (slug: string, block: string) => `/apps/${encodeURIComponent(slug)}/blocks/${encodeURIComponent(block)}`;

export const appData = <T = any>(slug: string, block: string) => api.get<T>(base(slug, block) + '/data');
export const submitForm = (slug: string, block: string, values: Record<string, unknown>) =>
	api.post<{ ok: boolean; message?: string; output?: string }>(base(slug, block) + '/submit', { values });
export const pressButton = (slug: string, block: string) =>
	api.post<{ ok: boolean; message?: string; output?: string }>(base(slug, block) + '/press', {});
