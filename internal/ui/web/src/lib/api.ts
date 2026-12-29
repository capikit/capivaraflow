// Thin client for the capivaraflow REST API. Every mutation sends the
// X-Requested-With header the server requires for cookie sessions.
import { i18n, known, t, tn } from '#lib/i18n/index.svelte.js';
import { said } from '#lib/i18n/said.js';
import { alone, mounted, ownHref } from '#lib/apps/mount.js';
import { failures } from '#lib/failures.svelte.js';

export class ApiError extends Error {
	constructor(public status: number, public code: string, message: string, public field?: string, public body?: any, public method = '', public path = '') {
		super(message);
	}
}

/** What an answer that failed says, for a person, in their language. A "no"
 *  the interface has words for comes with its code and what goes in them. */
export function refusal(data: any, res: Response): string {
	const e = data?.error ?? {};
	// The server is about to restart for an update.
	if (e.code === 'restarting') return t('error.restarting');
	const key = 'refusal.' + e.code;
	if (!known(key)) return said(e.message ?? res.statusText, e.field, i18n.locale);
	const values = { ...e.values };
	if (typeof values.setting === 'string') values.setting = tn(values.setting);
	return t(key, values);
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
	let res: Response;
	try {
		res = await fetch(ownHref('/api/v1' + path), {
			method,
			credentials: 'same-origin',
			headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'capivaraflow' },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		// No answer at all: the network, or a server that is down.
		throw new ApiError(0, 'offline', t('error.offline'), undefined, undefined, method, path);
	}
	if (method === 'GET' && res.ok) failures.answered(path);
	if (res.status === 204) return undefined as T;
	const data = await res.json().catch(() => ({}));
	if (!res.ok) {
		const e = data?.error ?? {};
		// An app at an address of its own has no sign-in page there, and one on a
		// home screen would leave its window for it: the app's page asks.
		const asks = mounted || (alone && path.startsWith('/apps/'));
		if (res.status === 401 && !asks && !path.startsWith('/auth/login') && !path.startsWith('/setup')) {
			if (!location.pathname.startsWith('/login') && !location.pathname.startsWith('/setup')) {
				location.href = '/login?next=' + encodeURIComponent(location.pathname + location.search);
			}
		}
		throw new ApiError(res.status, e.code ?? 'error', refusal(data, res), e.field, data, method, path);
	}
	return data as T;
}

export const api = {
	get: <T>(p: string) => request<T>('GET', p),
	post: <T>(p: string, b: unknown = {}) => request<T>('POST', p, b),
	put: <T>(p: string, b: unknown) => request<T>('PUT', p, b),
	patch: <T>(p: string, b: unknown) => request<T>('PATCH', p, b),
	del: <T>(p: string) => request<T>('DELETE', p)
};

/** Told on every stream, whatever it is about: the steps this server has changed. */
export const MODULES_CHANGED = 'modules.changed';

/** Listens to a stream of server events. The browser reconnects by itself
 *  after a drop (a phone screen going off, a network change), but what was
 *  published meanwhile is lost: onReopen runs after each reconnection, so
 *  the caller can ask the server for the current state. onOpen runs the first
 *  time: from then on nothing is missed. */
export function subscribe(path: string, onEvent: (ev: { type: string; data: any }) => void, onReopen?: () => void, onOpen?: () => void) {
	const es = new EventSource(ownHref('/api/v1' + path));
	let opened = false;
	es.onopen = () => {
		if (opened) {
			onReopen?.();
			window.dispatchEvent(new Event(MODULES_CHANGED));
		} else onOpen?.();
		opened = true;
	};
	es.onmessage = (m) => {
		try {
			const ev = JSON.parse(m.data);
			if (ev.type === MODULES_CHANGED) window.dispatchEvent(new Event(MODULES_CHANGED));
			else onEvent(ev);
		} catch {
			/* ignore malformed */
		}
	};
	return () => es.close();
}
