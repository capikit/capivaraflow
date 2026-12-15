// Release updates for instance administrators: the server checks GitHub twice
// a day; an admin approves an update and the system updater installs it, then
// capivaraflow restarts and the page reloads on the new version.
import { api } from '#lib/api.js';

export interface Release { version: string; name: string; notes: string; url: string; publishedAt?: string }
export interface UpdateStatus {
	current: string; latest?: Release; available: boolean; canApply: boolean;
	checkedAt?: string; error?: string; pending?: string; disabled?: boolean;
	/** How the last update ended; a failed one says whether the previous version is back. */
	last?: { version: string; from: string; ok: boolean; error?: string; rolledBack?: boolean; at: string };
}

const DISMISSED = 'capivaraflow.update.dismissed';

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

	/** Asks for the update and waits for capivaraflow to come back on the new version. */
	async install(version: string) {
		this.failed = '';
		const from = this.status?.current;
		const asked = Date.now();
		// the server makes a backup before asking for the update, which can take a while
		this.installing = version;
		try {
			await api.post('/update', { version });
		} catch (e) {
			this.installing = null;
			throw e;
		}
		const until = Date.now() + 5 * 60_000;
		while (Date.now() < until) {
			await new Promise((r) => setTimeout(r, 2000));
			try {
				const h = await fetch('/api/v1/health').then((r) => (r.ok ? r.json() : null));
				if (h?.version && h.version !== from) {
					location.reload();
					return;
				}
				// still the old version: either it has not restarted yet, or the new
				// one did not come up and the updater put this one back
				if (h?.version) {
					const s = await api.get<UpdateStatus>('/update').catch(() => null);
					if (s?.last && s.last.version === version && !s.last.ok && Date.parse(s.last.at) >= asked - 5000) {
						this.status = s;
						break;
					}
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
