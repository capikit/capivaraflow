import { getContext, setContext } from 'svelte';
import type { Editor } from './editor.svelte';

/** Where a new step comes after; into: the step it goes before, in the middle of a line. */
export interface ConnectFrom {
	source: string;
	port: string;
	into?: { target: string; port: string };
}

export interface TestRun {
	upTo?: string;
	from?: string;
	check?: boolean;
}

const KEY = Symbol('editor');
export interface EditorUI {
	ed: Editor;
	openPalette: (opts?: { connectFrom?: ConnectFrom; position?: { x: number; y: number } }) => void;
	/** Runs the draft, asking first for what starts it when that is needed.
	 *  upTo: stop after that step. from: begin with that one. check: change
	 *  nothing and show what would change. */
	test: (how?: TestRun) => Promise<void>;
}
export const setEditorUI = (v: EditorUI) => setContext(KEY, v);
export const editorUI = () => getContext<EditorUI>(KEY);
