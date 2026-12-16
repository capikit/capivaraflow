// Every command of the code window, once: the menus, the command palette and
// the shortcuts list are all drawn from this table. Labels are i18n keys.
import type { EditorCommand } from '../CodeEditor.svelte';

export type Menu = 'file' | 'edit' | 'selection' | 'view' | 'go';
/** Commands the window itself carries out (the rest go to the editor). */
export type WindowCommand =
	| 'open' | 'download' | 'copyAll' | 'discard' | 'close' | 'palette' | 'wrap' | 'minimap' | 'whitespace' | 'guides'
	| 'larger' | 'smaller' | 'resetSize' | 'side' | 'bottom' | 'run' | 'shortcuts';

export interface Command {
	id: EditorCommand | WindowCommand;
	label: string;
	menu: Menu;
	keys?: string;
	/** Starts a new group in its menu. */
	sep?: boolean;
	/** Changes the text: off when the code is read only. */
	edits?: boolean;
	/** A setting that is on or off. */
	toggle?: boolean;
	/** Only where the code can be run with data (a workflow step). */
	studio?: boolean;
}

export const COMMANDS: Command[] = [
	{ id: 'open', label: 'Open a file…', menu: 'file', edits: true },
	{ id: 'download', label: 'Download', menu: 'file' },
	{ id: 'copyAll', label: 'Copy everything', menu: 'file' },
	{ id: 'discard', label: 'Discard changes', menu: 'file', sep: true, edits: true },
	{ id: 'close', label: 'Close', menu: 'file', keys: 'Esc', sep: true },

	{ id: 'undo', label: 'Undo', menu: 'edit', keys: 'Ctrl+Z', edits: true },
	{ id: 'redo', label: 'Redo', menu: 'edit', keys: 'Ctrl+Shift+Z', edits: true },
	{ id: 'find', label: 'Find and replace', menu: 'edit', keys: 'Ctrl+F', sep: true },
	{ id: 'toggleComment', label: 'Comment the line', menu: 'edit', keys: 'Ctrl+/', sep: true, edits: true },
	{ id: 'toggleBlockComment', label: 'Comment the block', menu: 'edit', keys: 'Shift+Alt+A', edits: true },
	{ id: 'format', label: 'Format the document', menu: 'edit', keys: 'Shift+Alt+F', sep: true, edits: true },
	{ id: 'trimTrailing', label: 'Remove spaces at line ends', menu: 'edit', edits: true },
	{ id: 'sortLines', label: 'Sort the lines', menu: 'edit', edits: true },
	{ id: 'upperCase', label: 'Make upper case', menu: 'edit', edits: true },
	{ id: 'lowerCase', label: 'Make lower case', menu: 'edit', edits: true },
	{ id: 'indentMore', label: 'Indent', menu: 'edit', keys: 'Ctrl+]', sep: true, edits: true },
	{ id: 'indentLess', label: 'Outdent', menu: 'edit', keys: 'Ctrl+[', edits: true },

	{ id: 'selectAll', label: 'Select all', menu: 'selection', keys: 'Ctrl+A' },
	{ id: 'selectNext', label: 'Select the next occurrence', menu: 'selection', keys: 'Ctrl+D' },
	{ id: 'selectMatches', label: 'Select every occurrence', menu: 'selection', keys: 'Ctrl+Shift+L' },
	{ id: 'addCursorAbove', label: 'Add a cursor above', menu: 'selection', keys: 'Ctrl+Alt+↑', sep: true },
	{ id: 'addCursorBelow', label: 'Add a cursor below', menu: 'selection', keys: 'Ctrl+Alt+↓' },
	{ id: 'moveLineUp', label: 'Move the line up', menu: 'selection', keys: 'Alt+↑', sep: true, edits: true },
	{ id: 'moveLineDown', label: 'Move the line down', menu: 'selection', keys: 'Alt+↓', edits: true },
	{ id: 'copyLineUp', label: 'Copy the line up', menu: 'selection', keys: 'Shift+Alt+↑', edits: true },
	{ id: 'copyLineDown', label: 'Copy the line down', menu: 'selection', keys: 'Shift+Alt+↓', edits: true },
	{ id: 'deleteLine', label: 'Delete the line', menu: 'selection', keys: 'Ctrl+Shift+K', edits: true },

	{ id: 'palette', label: 'Command palette…', menu: 'view', keys: 'F1' },
	{ id: 'wrap', label: 'Wrap long lines', menu: 'view', sep: true, toggle: true },
	{ id: 'minimap', label: 'Minimap', menu: 'view', toggle: true },
	{ id: 'whitespace', label: 'Show spaces and tabs', menu: 'view', toggle: true },
	{ id: 'guides', label: 'Indentation guides', menu: 'view', toggle: true },
	{ id: 'side', label: 'Input data', menu: 'view', sep: true, toggle: true, studio: true },
	{ id: 'bottom', label: 'Panel below', menu: 'view', toggle: true },
	{ id: 'foldAll', label: 'Fold everything', menu: 'view', sep: true },
	{ id: 'unfoldAll', label: 'Unfold everything', menu: 'view' },
	{ id: 'larger', label: 'Larger text', menu: 'view', sep: true },
	{ id: 'smaller', label: 'Smaller text', menu: 'view' },
	{ id: 'resetSize', label: 'Reset the text size', menu: 'view' },
	{ id: 'shortcuts', label: 'Keyboard shortcuts', menu: 'view', sep: true },

	{ id: 'gotoLine', label: 'Go to line…', menu: 'go', keys: 'Ctrl+G' },
	{ id: 'matchingBracket', label: 'Go to the matching bracket', menu: 'go', keys: 'Ctrl+Shift+\\' },
	{ id: 'nextProblem', label: 'Next problem', menu: 'go', keys: 'F8', sep: true },
	{ id: 'previousProblem', label: 'Previous problem', menu: 'go', keys: 'Shift+F8' },
	{ id: 'run', label: 'Run', menu: 'go', keys: 'Ctrl+Enter', sep: true, studio: true }
];

export const MENUS: { id: Menu; label: string }[] = [
	{ id: 'file', label: 'File' },
	{ id: 'edit', label: 'Edit' },
	{ id: 'selection', label: 'Selection' },
	{ id: 'view', label: 'View' },
	{ id: 'go', label: 'Go' }
];
