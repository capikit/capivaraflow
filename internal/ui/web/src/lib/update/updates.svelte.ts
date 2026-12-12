// Release updates for instance administrators: the server checks GitHub twice
// a day; an admin approves an update and the system updater installs it, then
// llmflow restarts and the page reloads on the new version.
import { api } from '#lib/api.js';

export interface Release { version: string; name: string; notes: string; url: string; publishedAt?: string }
export interface UpdateStatus {
	current: string; latest?: Release; available: boolean; canApply: boolean;
	checkedAt?: string; error?: string; pending?: string; disabled?: boolean;
}

const DISMISSED = 'llmflow.update.dismissed';

class Updates {
	status = $state<UpdateStatus | null>(null);
	checking = $state(false);
	installing = $state<string | null>(null);
	failed = $state('');
	dismissed = $state(typeof localStorage !== 'undefined' ? localStorage.getItem(DISMISSED) ?? '' : '');

	async load(refresh = false) {
		this.checking = refresh;
		try {
			this.status = await api.get<UpdateStatus>('/update' + (refresh ? '?refresh=1' : ''));
		} catch {
			this.status = null;
		} finally {
			this.checking = false;
		}
	}

	/** Whether the banner should show: a newer release the admin has not set aside. */
	get notice() {
		const s = this.status;
		return !!s?.available && !!s.latest && s.latest.version !== this.dismissed;
	}

	dismiss() {
		const v = this.status?.latest?.version ?? '';
		this.dismissed = v;
		localStorage.setItem(DISMISSED, v);
	}

	/** Asks for the update and waits for llmflow to come back on the new version. */
	async install(version: string) {
		this.failed = '';
		const from = this.status?.current;
		await api.post('/update', { version });
		this.installing = version;
		const until = Date.now() + 5 * 60_000;
		while (Date.now() < until) {
			await new Promise((r) => setTimeout(r, 2000));
			try {
				const h = await fetch('/api/v1/health').then((r) => (r.ok ? r.json() : null));
				if (h?.version && h.version !== from) {
					location.reload();
					return;
				}
			} catch {
				/* restarting */
			}
		}
		this.installing = null;
		this.failed = version;
	}
}

export const updates = new Updates();
