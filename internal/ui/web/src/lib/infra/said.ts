import { t } from '#lib/i18n/index.svelte.js';
import type { ResourceStatus } from './kinds.js';

/** A status reason in words; a code the interface does not know shows as it is. */
export function reasonLabel(reason: string): string {
	const key = `infra.reason.${reason}`;
	const said = t(key);
	return said === key ? reason : said;
}

/** What a list says beside a resource's state, in the reader's language when
 * the server's answer has a code for it, else as the server put it. */
export function statusLine(s: ResourceStatus | undefined): string {
	if (!s) return '';
	if (s.reason) {
		const said = reasonLabel(s.reason);
		if (said !== s.reason) return said;
	}
	const ready = /^(\d+)\/(\d+) ready$/.exec(s.summary ?? '');
	if (ready) return t('infra.ready.count', { ready: ready[1], desired: ready[2] });
	if (s.state === 'stopped' && s.summary === 'stopped') return '';
	return s.message || s.summary || '';
}
