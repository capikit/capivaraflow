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

/** What a restarting server lets finish first (GET /health while draining). */
export interface Restarting { running: number; answering: number; until?: string; /** asked to restart now */ cut?: boolean }

const DISMISSED = 'capivaraflow.update.dismissed';
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

interface Health { status?: string; version?: string; running?: number; answering?: number; until?: string }
async function health(): Promise<Health | null> {
	return fetch('/api/v1/health').then((r) => (r.ok ? r.json() : null));
}

class Updates {
	status = $state<UpdateStatus | null>(null);
	checking = $state(false);
	installing = $state<string | null>(null);
	failed = $state('');
	/** Set while the server restarts and waits for running work to finish. */
	restarting = $state<Restarting | null>(null);
	#watching = false;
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
		// Restarting already (an update asked for elsewhere): show what it waits
		// for, and reload once it is back.
		if (!this.installing && this.#note(await health().catch(() => null))) this.#watch();
	}

	/** Keeps what a draining server waits for; says whether it is draining. */
	#note(h: Health | null): boolean {
		if (h?.status !== 'draining') return false;
		this.restarting = { running: h.running ?? 0, answering: h.answering ?? 0, until: h.until, cut: this.restarting?.cut };
		return true;
	}

	/** When the restart ends at the latest, with a margin for coming back. */
	#deadline(fallback: number): number {
		const until = Date.parse(this.restarting?.until ?? '');
		return Number.isNaN(until) ? fallback : Math.max(fallback, until + 5 * 60_000);
	}

	async #watch() {
		if (this.#watching) return;
		this.#watching = true;
		let deadline = this.#deadline(Date.now() + 5 * 60_000);
		while (Date.now() < deadline) {
			await sleep(2000);
			const h = await health().catch(() => null);
			if (h?.status === 'ok') {
				location.reload();
				return;
			}
			if (this.#note(h)) deadline = this.#deadline(deadline);
		}
		this.#watching = false;
	}

	/** Stops the restart's wait: what still runs is cut and the server restarts now. */
	async restartNow() {
		await api.post('/restart/now', {});
		if (this.restarting) this.restarting = { ...this.restarting, cut: true };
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
		// it may first wait for running work to finish: as long as it says
		let until = Date.now() + 5 * 60_000;
		while (Date.now() < until) {
			await sleep(2000);
			try {
				const h = await health();
				if (this.#note(h)) until = this.#deadline(until);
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
		this.restarting = null;
		this.failed = version;
	}
}

export const updates = new Updates();
