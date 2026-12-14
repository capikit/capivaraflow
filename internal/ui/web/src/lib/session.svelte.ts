import { api } from './api';
import type { User, Workspace, NodeType, CredentialType, Provider } from './types';
import { setLocale, type Locale } from './i18n/index.svelte';

// App-wide state: who is signed in, which workspace is open, and catalogs
// that rarely change (node and credential types).
export const session = $state({
	user: null as User | null,
	workspaces: [] as Workspace[],
	wsId: '' as string,
	nodeTypes: [] as NodeType[],
	credentialTypes: [] as CredentialType[],
	providers: [] as Provider[],
	loaded: false
});

export function ws(): Workspace | undefined {
	return session.workspaces.find((w) => w.id === session.wsId);
}

export function can(action: 'view' | 'edit' | 'credentials' | 'members' | 'workspace'): boolean {
	const role = ws()?.role;
	if (!role) return false;
	const rank = { viewer: 0, editor: 1, admin: 2, owner: 3 }[role];
	const need = { view: 0, edit: 1, credentials: 2, members: 2, workspace: 2 }[action];
	return rank >= need;
}

export function wsPath(p: string) {
	return `/workspaces/${session.wsId}${p}`;
}

export async function loadSession() {
	// Two round trips instead of four: who is signed in, then everything that
	// depends on it at once. The page draws its frame meanwhile.
	const me = await api.get<{ user: User; workspaces: Workspace[] }>('/auth/me');
	session.user = me.user;
	session.workspaces = me.workspaces;
	const saved = localStorage.getItem('llmflow.ws');
	session.wsId = me.workspaces.find((w) => w.id === saved)?.id ?? me.workspaces[0]?.id ?? '';
	if (me.user.locale && !localStorage.getItem('llmflow.locale') && ['en', 'pt-BR', 'es'].includes(me.user.locale)) {
		setLocale(me.user.locale as Locale);
	}
	await Promise.all([loadCatalog(), loadProviders()]);
	session.loaded = true;
}

/** Loads the step and connection types (again after a module changes). */
export async function loadCatalog() {
	const [nt, ct] = await Promise.all([
		api.get<NodeType[]>('/node-types'),
		api.get<CredentialType[]>('/credential-types')
	]);
	session.nodeTypes = nt;
	session.credentialTypes = ct;
}

export async function loadProviders() {
	if (!session.wsId) return;
	session.providers = await api.get<Provider[]>(wsPath('/providers'));
}

export function switchWorkspace(id: string) {
	session.wsId = id;
	localStorage.setItem('llmflow.ws', id);
	loadProviders();
}

export function nodeType(type: string): NodeType | undefined {
	return session.nodeTypes.find((n) => n.type === type);
}
