import type { HandleClientError } from '@sveltejs/kit/hooks';

// When the server was updated or restarted while this page was open, the
// code for the next screen may no longer exist. Reload once to pick up the
// current build instead of showing an error.
const chunkFailure = /dynamically imported module|Importing a module script failed|error loading dynamically imported/i;

export const handleError: HandleClientError = ({ error }) => {
	const message = error instanceof Error ? error.message : String(error);
	if (chunkFailure.test(message) && !sessionStorage.getItem('llmflow.reloaded')) {
		sessionStorage.setItem('llmflow.reloaded', '1');
		location.reload();
		return { message: 'reloading' };
	}
	return { message };
};
