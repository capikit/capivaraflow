import { api, MODULES_CHANGED } from './api';
import type { User, Workspace, NodeType, CredentialType, ModuleInfo, Provider } from './types';
import { setLocale, setModuleTexts, i18n, tn, type Locale } from './i18n/index.svelte';

// App-wide state: who is signed in, which workspace is open, and catalogs
// that rarely change (node and credential types).
export const session = $state({
	user: null as User | null,
	workspaces: [] as Workspace[],
	wsId: '' as string,
	nodeTypes: [] as NodeType[],
	credentialTypes: [] as CredentialType[],
	modules: [] as ModuleInfo[],
	providers: [] as Provider[],
	/** Nothing starts by itself on this server (its setting paused). */
	paused: false,
	loaded: false
});

export function ws(): Workspace | undefined {
	return session.workspaces.find((w) => w.id === session.wsId);
}

/** What the person may do in this workspace, as the server decides it
 *  (rolePerms, internal/domain/user.go): what it refuses is not offered. */
export function can(action: 'view' | 'edit' | 'credentials' | 'members' | 'workspace'): boolean {
	const role = ws()?.role;
	if (!role) return false;
	const rank = { viewer: 0, editor: 1, admin: 2, owner: 3 }[role];
	const need = { view: 0, edit: 1, credentials: 2, members: 2, workspace: 3 }[action];
	return rank >= need;
}

export function wsPath(p: string) {
	return `/workspaces/${session.wsId}${p}`;
}

/** Forgets who was signed in, so nothing of the last session is drawn again. */
export function clearSession() {
	session.user = null;
	session.workspaces = [];
	session.wsId = '';
	session.providers = [];
	session.loaded = false;
}

export async function loadSession() {
	// Two round trips instead of four: who is signed in, then everything that
	// depends on it at once. Nothing of the panel is drawn before the first answers.
	const me = await api.get<{ user: User; workspaces: Workspace[]; paused?: boolean }>('/auth/me');
	session.user = me.user;
	session.paused = !!me.paused;
	session.workspaces = me.workspaces;
	const saved = localStorage.getItem('capivaraflow.ws');
	session.wsId = me.workspaces.find((w) => w.id === saved)?.id ?? me.workspaces[0]?.id ?? '';
	if (me.user.locale && !localStorage.getItem('capivaraflow.locale') && ['en', 'pt-BR', 'es'].includes(me.user.locale)) {
		setLocale(me.user.locale as Locale);
	}
	await Promise.all([loadCatalog(), loadProviders()]);
	session.loaded = true;
}

/** Loads the step and connection types (again after a module changes). */
export async function loadCatalog() {
	const [nt, ct, mods] = await Promise.all([
		api.get<NodeType[]>('/node-types'),
		api.get<CredentialType[]>('/credential-types'),
		api.get<ModuleInfo[]>('/modules'),
		loadModuleTexts(i18n.locale)
	]);
	rawNodeTypes = nt;
	rawCredentialTypes = ct;
	session.modules = mods;
}

// A module came, changed or left while this screen was open. Several streams
// may tell it at once: the catalog is loaded a single time.
let reloading: ReturnType<typeof setTimeout> | undefined;
if (typeof window !== 'undefined')
	window.addEventListener(MODULES_CHANGED, () => {
		clearTimeout(reloading);
		reloading = setTimeout(() => {
			if (session.user) loadCatalog().catch(() => {});
		}, 200);
	});

/** Makes an official module's steps available on this server (administrators). */
export async function installOfficial(m: ModuleInfo) {
	await api.put(`/modules/${m.module}`, {});
	await loadCatalog();
}

/** The texts modules bring in the person's language; English is what the types already say. */
let textsOf = '';
async function loadModuleTexts(locale: Locale) {
	textsOf = locale;
	const texts =
		locale === 'en'
			? {}
			: await api.get<Record<string, string>>(`/modules/texts?locale=${locale}`);
	if (textsOf === locale) setModuleTexts(texts); // the language may have changed again
}

// The catalog as the server sent it; session.nodeTypes is it in the user's
// language, redone when the language changes.
let rawNodeTypes = $state.raw<NodeType[]>([]);
let rawCredentialTypes = $state.raw<CredentialType[]>([]);
type Param = NodeType['params'][number];
function localParams(ps: Param[] | undefined): Param[] | undefined {
	return ps?.map((p) => ({
		...p,
		label: tn(p.label),
		description: tn(p.description),
		placeholder: tn(p.placeholder),
		options: p.options?.map((o) => ({ ...o, label: tn(o.label) })),
		fields: localParams(p.fields)
	}));
}
$effect.root(() => {
	$effect(() => {
		if (session.loaded && i18n.locale !== textsOf) void loadModuleTexts(i18n.locale);
	});
	$effect(() => {
		i18n.locale;
		session.nodeTypes = rawNodeTypes.map((n) => ({
			...n,
			displayName: tn(n.displayName),
			description: tn(n.description),
			params: localParams(n.params) ?? []
		}));
		session.credentialTypes = rawCredentialTypes.map((c) => ({
			...c,
			displayName: tn(c.displayName),
			fields: localParams(c.fields) ?? [],
			oauth: c.oauth && { ...c.oauth, help: tn(c.oauth.help) }
		}));
	});
});

export async function loadProviders() {
	session.providers = session.wsId ? await api.get<Provider[]>(wsPath('/providers')) : [];
}

/** Changes the language of the panel and of the account: other browsers start
 *  in it, and what the server names for the person is written in it. */
export function chooseLocale(l: Locale) {
	setLocale(l);
	if (session.user) session.user.locale = l;
	api.patch('/auth/me', { locale: l }).catch(() => {});
}

/** Shows another workspace ('' when the person is in none). */
export function switchWorkspace(id: string) {
	session.wsId = id;
	localStorage.setItem('capivaraflow.ws', id);
	loadProviders();
}

export function nodeType(type: string): NodeType | undefined {
	return session.nodeTypes.find((n) => n.type === type);
}
