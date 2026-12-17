import { api } from '#lib/api.js';
import { session, wsPath } from '#lib/session.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';
import type { ProjectSummary } from '#lib/types.js';

// The project the whole panel shows: every project ('' = all), the items in
// no project ('none'), or one project (its id). One choice per workspace,
// kept in this browser; the list pages also show it in their address as
// ?project=, so a link opens the same view.

export const NONE = 'none';

export const scope = $state({
	/** '' every project, 'none' items in no project, or a project id. */
	project: '',
	projects: [] as ProjectSummary[],
	/** The workspace the choice and the projects were loaded for. */
	ws: ''
});

const key = (ws: string) => `capivaraflow.project.${ws}`;

/** Reads the workspace's saved choice and loads its projects. */
export async function loadScope() {
	const ws = session.wsId;
	if (!ws) return;
	if (scope.ws !== ws) {
		scope.ws = ws;
		scope.project = localStorage.getItem(key(ws)) ?? '';
		scope.projects = [];
	}
	await refreshProjects();
}

/** Loads the projects again (after one is created, renamed or deleted). */
export async function refreshProjects() {
	const ws = session.wsId;
	const list = await api.get<ProjectSummary[]>(wsPath('/projects')).catch(() => null);
	if (!list || ws !== session.wsId) return;
	scope.projects = list;
	// A project deleted elsewhere: back to every project.
	if (scope.project && scope.project !== NONE && !list.some((p) => p.id === scope.project)) setScope('');
}

export function setScope(v: string) {
	// An id that is not a project of this workspace (an old link): every project.
	if (v && v !== NONE && scope.projects.length && !scope.projects.some((p) => p.id === v)) v = '';
	scope.project = v;
	if (!scope.ws) return;
	if (v) localStorage.setItem(key(scope.ws), v);
	else localStorage.removeItem(key(scope.ws));
}

/** The name of the choice, for the selector and empty states. */
export function scopeLabel(v = scope.project): string {
	if (!v) return t('All projects');
	if (v === NONE) return t('No project');
	return scope.projects.find((p) => p.id === v)?.name ?? t('All projects');
}

/** Whether an item of projectId is shown with the current choice. */
export function inScope(projectId: string | undefined, v = scope.project): boolean {
	if (!v) return true;
	if (v === NONE) return !projectId || !scope.projects.some((p) => p.id === projectId);
	return projectId === v;
}

/** The project new items go into: the one chosen, or none. */
export function newProjectId(): string {
	return scope.project && scope.project !== NONE ? scope.project : '';
}

export type ProjectGroup<T> = { key: string; name: string; items: T[] };

/**
 * Items grouped by project, in the projects' order with "No project" last,
 * keeping only the chosen project's group (or every group with items).
 */
export function byProject<T>(items: T[], projectOf: (x: T) => string | undefined): ProjectGroup<T>[] {
	const known = new Set(scope.projects.map((p) => p.id));
	return [...scope.projects.map((p) => ({ key: p.id, name: p.name })), { key: NONE, name: t('No project') }]
		.filter((g) => !scope.project || g.key === scope.project)
		.map((g) => ({
			...g,
			items: items.filter((x) => {
				const p = projectOf(x);
				return g.key === NONE ? !p || !known.has(p) : p === g.key;
			})
		}))
		.filter((g) => g.items.length || g.key === scope.project);
}
