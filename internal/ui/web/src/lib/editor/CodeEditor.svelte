<script lang="ts" module>
	/** A problem on a line: from the checks as you type, or from a failed run. */
	export interface Problem {
		line: number;
		message: string;
		severity: 'error' | 'warning' | 'info' | 'hint';
	}
	/** What the editor can be told to do (menus, the command palette, buttons). */
	export type EditorCommand =
		| 'undo' | 'redo' | 'find' | 'gotoLine' | 'toggleComment' | 'toggleBlockComment' | 'format' | 'foldAll' | 'unfoldAll'
		| 'selectAll' | 'selectNext' | 'selectMatches' | 'addCursorAbove' | 'addCursorBelow' | 'moveLineUp' | 'moveLineDown'
		| 'copyLineUp' | 'copyLineDown' | 'deleteLine' | 'indentMore' | 'indentLess' | 'upperCase' | 'lowerCase' | 'trimTrailing'
		| 'sortLines' | 'nextProblem' | 'previousProblem' | 'matchingBracket';
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { EditorState, Compartment, type Extension } from '@codemirror/state';
	import {
		EditorView,
		keymap,
		lineNumbers,
		highlightActiveLine,
		highlightActiveLineGutter,
		highlightWhitespace,
		highlightTrailingWhitespace,
		drawSelection,
		dropCursor,
		rectangularSelection,
		crosshairCursor,
		highlightSpecialChars,
		placeholder as cmPlaceholder
	} from '@codemirror/view';
	import * as cmd from '@codemirror/commands';
	import { bracketMatching, foldAll, foldGutter, foldKeymap, indentOnInput, indentRange, indentUnit, syntaxHighlighting, unfoldAll } from '@codemirror/language';
	import { closeBrackets, closeBracketsKeymap, completionKeymap } from '@codemirror/autocomplete';
	import { gotoLine, highlightSelectionMatches, openSearchPanel, search, searchKeymap, selectMatches, selectNextOccurrence } from '@codemirror/search';
	import { forEachDiagnostic, lintGutter, lintKeymap, nextDiagnostic, previousDiagnostic, setDiagnostics, type Diagnostic } from '@codemirror/lint';
	import { showMinimap } from '@replit/codemirror-minimap';
	import { classHighlighter } from '@lezer/highlight';
	import { cn } from '#lib/utils.js';
	import { i18n } from '#lib/i18n/index.svelte.js';
	import { language as langOf, languageExtension, type Indent } from './code/languages.js';
	import { phrases } from './code/phrases.js';
	import { indentGuides } from './code/guides.js';

	let {
		value = '',
		language = 'javascript',
		readonly = false,
		placeholder = '',
		class: className = '',
		style = '',
		wrap = false,
		indent,
		whitespace = false,
		guides = true,
		minimap = false,
		onchange,
		onproblems,
		onpalette,
		oncursor,
		onrun,
		onsave
	}: {
		value?: string;
		language?: string;
		readonly?: boolean;
		placeholder?: string;
		class?: string;
		style?: string;
		/** called with the new text when the editor loses focus or after a pause in typing */
		onchange?: (v: string) => void;
		/** line, column, how many characters are selected and how many lines the text has */
		oncursor?: (pos: { line: number; col: number; selected: number; lines: number }) => void;
		/** wrap long lines instead of scrolling sideways */
		wrap?: boolean;
		/** How the text is indented; the language's own way when left out. */
		indent?: Indent;
		/** Show spaces and tabs. */
		whitespace?: boolean;
		/** Vertical lines at each level of indentation. */
		guides?: boolean;
		/** A small map of the whole text on the right. */
		minimap?: boolean;
		/** The problems the checks found, whenever they change. */
		onproblems?: (list: Problem[]) => void;
		/** F1 or Ctrl+Shift+P */
		onpalette?: () => void;
		/** Ctrl+Enter */
		onrun?: () => void;
		/** Ctrl+S */
		onsave?: () => void;
	} = $props();

	let host: HTMLDivElement;
	let view: EditorView | null = null;
	const langConf = new Compartment();
	const roConf = new Compartment();
	const wrapConf = new Compartment();
	let timer: ReturnType<typeof setTimeout> | null = null;
	let last = '';

	const indentConf = new Compartment();
	const viewConf = new Compartment();
	const how = $derived(indent ?? langOf(language).indent);
	const indentExt = (h: Indent): Extension => [indentUnit.of(h === 'tab' ? '\t' : ' '.repeat(Number(h))), EditorState.tabSize.of(h === 'tab' ? 4 : Number(h))];
	const viewExt = (): Extension => [
		whitespace ? [highlightWhitespace(), highlightTrailingWhitespace()] : [],
		guides ? indentGuides : [],
		minimap ? showMinimap.of({ create: () => ({ dom: document.createElement('div') }), displayText: 'blocks', showOverlay: 'mouse-over' }) : []
	];
	let told = '';
	function tellProblems() {
		if (!view || !onproblems) return;
		const list: Problem[] = [];
		const doc = view.state.doc;
		forEachDiagnostic(view.state, (d, from) => list.push({ line: doc.lineAt(Math.min(from, doc.length)).number, message: d.message, severity: d.severity }));
		list.sort((a, b) => a.line - b.line);
		const key = JSON.stringify(list);
		if (key !== told) {
			told = key;
			onproblems(list);
		}
	}

	function flush() {
		if (!view) return;
		const v = view.state.doc.toString();
		if (v !== last) {
			last = v;
			onchange?.(v);
		}
	}

	onMount(() => {
		last = value ?? '';
		view = new EditorView({
			parent: host,
			state: EditorState.create({
				doc: last,
				extensions: [
					lineNumbers(),
					highlightActiveLineGutter(),
					foldGutter(),
					highlightSpecialChars(),
					cmd.history(),
					drawSelection(),
					dropCursor(),
					// Several cursors: Ctrl+click adds one, Alt+drag selects a column,
					// Ctrl+D takes the next occurrence.
					EditorState.allowMultipleSelections.of(true),
					rectangularSelection(),
					crosshairCursor(),
					lintGutter(),
					search({ top: true }),
					EditorState.phrases.of(phrases(i18n.locale)),
					indentConf.of(indentExt(how)),
					viewConf.of(viewExt()),
					indentOnInput(),
					bracketMatching(),
					closeBrackets(),
					highlightActiveLine(),
					highlightSelectionMatches(),
					syntaxHighlighting(classHighlighter),
					keymap.of([
						{ key: 'Mod-Enter', run: () => (flush(), onrun?.(), !!onrun) },
						{ key: 'Mod-s', run: () => (flush(), onsave?.(), true) },
						{ key: 'F1', run: () => (onpalette?.(), !!onpalette) },
						{ key: 'Mod-Shift-p', run: () => (onpalette?.(), !!onpalette) },
						{ key: 'Mod-g', run: gotoLine },
						{ key: 'Mod-h', run: openSearchPanel },
						{ key: 'Shift-Alt-f', run: () => run('format') },
						{ key: 'Mod-Alt-ArrowUp', run: cmd.addCursorAbove },
						{ key: 'Mod-Alt-ArrowDown', run: cmd.addCursorBelow },
						{ key: 'F8', run: nextDiagnostic },
						{ key: 'Shift-F8', run: previousDiagnostic }
					]),
					wrapConf.of(wrap ? EditorView.lineWrapping : []),
					keymap.of([...lintKeymap, ...closeBracketsKeymap, ...cmd.defaultKeymap, ...searchKeymap, ...cmd.historyKeymap, ...foldKeymap, ...completionKeymap, cmd.indentWithTab]),
					cmPlaceholder(placeholder),
					langConf.of(languageExtension(language)),
					roConf.of([EditorState.readOnly.of(readonly), EditorView.editable.of(!readonly)]),
					EditorView.updateListener.of((u) => {
						if (u.docChanged) {
							if (timer) clearTimeout(timer);
							timer = setTimeout(flush, 600);
						}
						if (u.selectionSet || u.docChanged) {
							const pos = u.state.selection.main.head;
							const line = u.state.doc.lineAt(pos);
							const sel = u.state.selection.ranges.reduce((n, r) => n + (r.to - r.from), 0);
							oncursor?.({ line: line.number, col: pos - line.from + 1, selected: sel, lines: u.state.doc.lines });
						}
						tellProblems();
					}),
					EditorView.domEventHandlers({ blur: () => flush() })
				]
			})
		});
		oncursor?.({ line: 1, col: 1, selected: 0, lines: view.state.doc.lines });
		return () => {
			if (timer) clearTimeout(timer);
			flush();
			view?.destroy();
			view = null;
		};
	});

	// Follow changes from outside (undo/redo, the assistant) when not focused.
	$effect(() => {
		const v = value ?? '';
		if (view && v !== last && !view.hasFocus) {
			last = v;
			view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: v } });
		}
	});

	$effect(() => {
		view?.dispatch({ effects: langConf.reconfigure(languageExtension(language)) });
	});

	$effect(() => {
		view?.dispatch({ effects: indentConf.reconfigure(indentExt(how)) });
	});

	$effect(() => {
		view?.dispatch({ effects: viewConf.reconfigure(viewExt()) });
	});

	$effect(() => {
		view?.dispatch({ effects: roConf.reconfigure([EditorState.readOnly.of(readonly), EditorView.editable.of(!readonly)]) });
	});

	$effect(() => {
		view?.dispatch({ effects: wrapConf.reconfigure(wrap ? EditorView.lineWrapping : []) });
	});

	/** Rewrites every line through fn, as one step of undo. */
	function eachLine(fn: (lines: string[]) => string[]) {
		if (!view) return false;
		const sel = view.state.selection.main;
		const whole = sel.empty;
		const a = whole ? 1 : view.state.doc.lineAt(sel.from).number;
		const b = whole ? view.state.doc.lines : view.state.doc.lineAt(sel.to).number;
		const from = view.state.doc.line(a).from;
		const to = view.state.doc.line(b).to;
		const before = view.state.sliceDoc(from, to);
		const after = fn(before.split('\n')).join('\n');
		if (after !== before) view.dispatch({ changes: { from, to, insert: after }, userEvent: 'input' });
		return true;
	}
	function changeCase(up: boolean) {
		if (!view) return false;
		view.dispatch(view.state.changeByRange((r) => {
			const text = view!.state.sliceDoc(r.from, r.to);
			return { changes: { from: r.from, to: r.to, insert: up ? text.toUpperCase() : text.toLowerCase() }, range: r };
		}));
		return true;
	}
	/** Tidies the text: JSON is rebuilt, code is re-indented, everything loses the spaces at line ends. */
	function format(): boolean {
		if (!view) return false;
		const doc = view.state.doc.toString();
		if (language === 'json') {
			try {
				const out = JSON.stringify(JSON.parse(doc), null, how === 'tab' ? '\t' : Number(how));
				if (out !== doc) view.dispatch({ changes: { from: 0, to: doc.length, insert: out } });
				return true;
			} catch {
				return false; // the checks already point at the line
			}
		}
		if (['javascript', 'go', 'php', 'css'].includes(language)) {
			const changes = indentRange(view.state, 0, doc.length);
			if (!changes.empty) view.dispatch({ changes });
		}
		const text = view.state.doc.toString();
		const tidy = text.split('\n').map((l) => l.replace(/[ \t]+$/, '')).join('\n').replace(/\n{3,}$/, '\n');
		if (tidy !== text) view.dispatch({ changes: { from: 0, to: text.length, insert: tidy } });
		return true;
	}
	/** Does what a menu, a button or the command palette asked; false when it could not. */
	export function run(name: EditorCommand): boolean {
		if (!view) return false;
		const v = view;
		const edits: EditorCommand[] = ['undo', 'redo', 'toggleComment', 'toggleBlockComment', 'format', 'moveLineUp', 'moveLineDown', 'copyLineUp', 'copyLineDown', 'deleteLine', 'indentMore', 'indentLess', 'upperCase', 'lowerCase', 'trimTrailing', 'sortLines'];
		if (readonly && edits.includes(name)) return false;
		const table: Record<EditorCommand, () => boolean> = {
			undo: () => cmd.undo(v), redo: () => cmd.redo(v), find: () => openSearchPanel(v), gotoLine: () => gotoLine(v),
			toggleComment: () => cmd.toggleComment(v), toggleBlockComment: () => cmd.toggleBlockComment(v), format,
			foldAll: () => foldAll(v), unfoldAll: () => unfoldAll(v), selectAll: () => cmd.selectAll(v),
			selectNext: () => selectNextOccurrence(v), selectMatches: () => selectMatches(v),
			addCursorAbove: () => cmd.addCursorAbove(v), addCursorBelow: () => cmd.addCursorBelow(v),
			moveLineUp: () => cmd.moveLineUp(v), moveLineDown: () => cmd.moveLineDown(v), copyLineUp: () => cmd.copyLineUp(v), copyLineDown: () => cmd.copyLineDown(v),
			deleteLine: () => cmd.deleteLine(v), indentMore: () => cmd.indentMore(v), indentLess: () => cmd.indentLess(v),
			upperCase: () => changeCase(true), lowerCase: () => changeCase(false),
			trimTrailing: () => eachLine((ls) => ls.map((l) => l.replace(/[ \t]+$/, ''))),
			sortLines: () => eachLine((ls) => [...ls].sort((a, b) => a.localeCompare(b))),
			nextProblem: () => nextDiagnostic(v), previousProblem: () => previousDiagnostic(v), matchingBracket: () => cmd.cursorMatchingBracket(v)
		};
		const ok = table[name]();
		// The find bar and the go-to-line box take the focus themselves.
		if (name !== 'find' && name !== 'gotoLine') v.focus();
		return ok;
	}
	/** The whole text as it is now. */
	export function text(): string {
		return view?.state.doc.toString() ?? value ?? '';
	}
	/** Replaces the whole text (a file opened from disk, "discard changes"). */
	export function replace(next: string) {
		if (!view || readonly) return;
		view.dispatch({ changes: { from: 0, to: view.state.doc.length, insert: next } });
		flush();
	}

	export function focus() {
		view?.focus();
	}
	/** Writes text at the cursor (over the selection, if any). */
	export function insert(text: string) {
		if (!view || readonly) return;
		view.dispatch(view.state.replaceSelection(text));
		view.focus();
	}
	/** Sends what was typed to onchange now, without waiting for the pause. */
	export function commit() {
		flush();
	}
	/** Marks lines with a problem (a failed run); an empty list clears them. */
	export function mark(problems: { line: number; message: string }[]) {
		if (!view) return;
		const doc = view.state.doc;
		const list: Diagnostic[] = problems
			.filter((p) => p.line >= 1 && p.line <= doc.lines)
			.map((p) => ({ from: doc.line(p.line).from, to: doc.line(p.line).to, severity: 'error', message: p.message }));
		view.dispatch(setDiagnostics(view.state, list));
	}
	export function goto(line: number) {
		if (!view || line < 1 || line > view.state.doc.lines) return;
		const at = view.state.doc.line(line).from;
		view.dispatch({ selection: { anchor: at }, effects: EditorView.scrollIntoView(at, { y: 'center' }) });
		view.focus();
	}
</script>

<div bind:this={host} {style} class={cn('code-editor overflow-hidden rounded-md border border-input bg-background text-[12.5px]', className)}></div>
