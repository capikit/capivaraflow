import { getContext, setContext } from 'svelte';
import type { Editor } from './editor.svelte';

const KEY = Symbol('editor');
export interface EditorUI {
	ed: Editor;
	openPalette: (opts?: { connectFrom?: { source: string; port: string }; position?: { x: number; y: number } }) => void;
}
export const setEditorUI = (v: EditorUI) => setContext(KEY, v);
export const editorUI = () => getContext<EditorUI>(KEY);
