import { t } from '#lib/i18n/index.svelte.js';
import type { ResourceStatus } from './kinds.js';
import type { FirewallStats } from './traffic.js';
import { readSummary } from './summary.js';

/** A status reason in words; a code the interface does not know shows as it is. */
export function reasonLabel(reason: string): string {
	const key = `infra.reason.${reason}`;
	const said = t(key);
	return said === key ? reason : said;
}

/** Why a firewall refused a visitor, in the reader's language. */
export function refusalLabel(why: string): string {
	const through = /^it did not come through (.+)$/.exec(why);
	if (through) return t('infra.firewall.why.through', { through: through[1] });
	const key = { 'its address is denied': 'denied', 'its address is not allowed': 'notAllowed' }[why];
	return key ? t(`infra.firewall.why.${key}`) : why;
}

/** What a list says beside a resource's state, in the reader's language when
 * the server's answer has a code for it, else as the server put it. */
export function statusLine(s: ResourceStatus | undefined): string {
	if (!s) return '';
	const updating = s.reason === 'Updating'; // the state's own word says it
	if (s.reason && !updating) {
		const said = reasonLabel(s.reason);
		if (said !== s.reason) return said;
	}
	const ready = /^(\d+)\/(\d+) ready$/.exec(s.summary ?? '');
	if (ready) return t('infra.ready.count', { ready: ready[1], desired: ready[2] });
	if (s.state === 'stopped' && s.summary === 'stopped') return '';
	// A firewall's latest refusals are on its page, one on each line.
	if (s.message?.startsWith('latest: ')) return t('infra.said.refused', { n: (s.details as FirewallStats | undefined)?.refused ?? 0 });
	if (s.message && !updating) return s.message;
	const said = readSummary(s.summary ?? '');
	if (!said) return s.summary ?? '';
	const { status, ...vars } = said.vars;
	const line = t(said.key, status ? { status: t(`status.${status}`).toLowerCase() } : vars);
	return said.paused ? `${line} (${t('infra.reason.Paused').toLowerCase()})` : line;
}
