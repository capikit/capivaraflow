import { beforeNavigate, goto } from '$app/navigation';
import { chooseAction } from '#lib/ask/ask.svelte.js';
import { t } from '#lib/i18n/index.svelte.js';

// Whether the editors save each change on their own. A choice of the person,
// kept per browser; on unless they switched it off.
const KEY = 'capivaraflow.autosave';

export const autosave = $state({ on: localStorage.getItem(KEY) !== 'off' });

export function setAutosave(on: boolean) {
	autosave.on = on;
	localStorage.setItem(KEY, on ? 'on' : 'off');
}

/**
 * For an editor, called while its page is set up: asks before leaving with
 * changes not saved (save and leave, leave without saving, or stay) and
 * saves on Ctrl+S. Returns what to call when the page goes away.
 */
export function guardUnsaved(unsaved: () => boolean, save: () => Promise<unknown>): () => void {
	let leaving = false;
	beforeNavigate((nav) => {
		if (!unsaved() || leaving) return;
		nav.cancel();
		// Closing the tab or reloading: the browser asks in its own words.
		if (nav.type === 'leave' || !nav.to) return;
		const to = nav.to.url;
		chooseAction({ title: t('unsaved.title'), body: t('unsaved.body'), action: t('Save and leave'), alt: t('Leave without saving') }).then(async (answer) => {
			if (!answer) return;
			if (answer === true) {
				await save();
				if (unsaved()) return;
			}
			leaving = true;
			await goto(to);
		});
	});
	const onKey = (e: KeyboardEvent) => {
		if ((e.ctrlKey || e.metaKey) && !e.shiftKey && e.key.toLowerCase() === 's') {
			e.preventDefault();
			if (unsaved()) save();
		}
	};
	window.addEventListener('keydown', onKey);
	return () => window.removeEventListener('keydown', onKey);
}
