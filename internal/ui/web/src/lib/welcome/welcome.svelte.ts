import { api } from '#lib/api.js';
import { session } from '#lib/session.svelte.js';

// The tour shown on a person's first visit, and again from the account menu.
export const welcome = $state({ open: false });

/** Opens the tour for someone who has not seen it yet. */
export function welcomeIfNew() {
	if (session.user && !session.user.welcomed) welcome.open = true;
}

/** Closes the tour and remembers, on the server, that this person saw it. */
export function closeWelcome() {
	welcome.open = false;
	if (!session.user || session.user.welcomed) return;
	session.user.welcomed = true;
	api.patch('/auth/me', { welcomed: true }).catch(() => {
		/* it shows again next time, nothing is lost */
	});
}
