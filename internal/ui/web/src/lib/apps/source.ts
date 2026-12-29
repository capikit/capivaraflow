import { getContext, setContext } from 'svelte';
import type { AppBlock, AppFilter } from '#lib/types.js';

// Where the blocks and the filters of a page read from. Visitors ask for the
// blocks of the app as it is saved (client.ts). A page the server does not
// have yet (one being edited, an earlier version being looked at) says what
// it draws instead: preview.ts.
export interface Source {
	/** The filters of the page on the screen: they narrow what its blocks show. */
	filters: () => AppFilter[];
	data(block: Pick<AppBlock, 'id' | 'type' | 'props'>, query: string): Promise<any>;
	options(filter: AppFilter): Promise<string[]>;
}

const KEY = Symbol('app source');
export const provideSource = (source: Source) => setContext(KEY, source);
/** Without a provider, the page is the saved app. */
export const useSource = (): Source | undefined => getContext<Source | undefined>(KEY);

const CHANGED = Symbol('app data changed');
/** What a page does when somebody changed data on it (sent a form, pressed a
 *  button, wrote in a table): every block may show something else now. */
export const provideChanged = (again: () => void) => setContext(CHANGED, again);
export const useChanged = (): (() => void) | undefined => getContext<(() => void) | undefined>(CHANGED);
