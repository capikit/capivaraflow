import type { AppBlock, AppStyle } from '#lib/types.js';

// What was copied in the app editor: a block (Ctrl+C) or a style. Blocks are
// also kept in the browser, so one can be pasted into another app.
const KEY = 'capivaraflow.app.clipboard';

function stored(): AppBlock | null {
	try {
		return JSON.parse(localStorage.getItem(KEY) ?? 'null');
	} catch {
		return null;
	}
}

export const clip = $state<{ block: AppBlock | null; style: AppStyle | null }>({ block: stored(), style: null });

export function copyBlock(b: AppBlock) {
	clip.block = structuredClone(b);
	try {
		localStorage.setItem(KEY, JSON.stringify(clip.block));
	} catch {
		// Too big for the browser's store: it still pastes in this tab.
	}
}
