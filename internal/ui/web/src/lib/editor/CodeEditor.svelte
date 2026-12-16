<script lang="ts">
	import { onMount } from 'svelte';
	import { EditorState, Compartment, type Extension } from '@codemirror/state';
	import {
		EditorView,
		keymap,
		lineNumbers,
		highlightActiveLine,
		highlightActiveLineGutter,
		drawSelection,
		dropCursor,
		rectangularSelection,
		crosshairCursor,
		highlightSpecialChars,
		placeholder as cmPlaceholder
	} from '@codemirror/view';
	import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
	import { bracketMatching, foldGutter, foldKeymap, indentOnInput, indentUnit, syntaxHighlighting, StreamLanguage } from '@codemirror/language';
	import { autocompletion, closeBrackets, closeBracketsKeymap, completeFromList, completionKeymap, type CompletionContext } from '@codemirror/autocomplete';
	import { highlightSelectionMatches, searchKeymap } from '@codemirror/search';
	import { javascript, localCompletionSource as jsLocal, snippets as jsSnippets } from '@codemirror/lang-javascript';
	import { python, localCompletionSource as pyLocal, globalCompletion as pyGlobal } from '@codemirror/lang-python';
	import { json, jsonParseLinter } from '@codemirror/lang-json';
	import { go } from '@codemirror/lang-go';
	import { php } from '@codemirror/lang-php';
	import { ruby } from '@codemirror/legacy-modes/mode/ruby';
	import { shell } from '@codemirror/legacy-modes/mode/shell';
	import { yaml } from '@codemirror/legacy-modes/mode/yaml';
	import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile';
	import { linter, lintGutter, lintKeymap, setDiagnostics, type Diagnostic } from '@codemirror/lint';
	import { sql } from '@codemirror/lang-sql';
	import { classHighlighter } from '@lezer/highlight';
	import { cn } from '#lib/utils.js';

	let {
		value = '',
		language = 'javascript',
		readonly = false,
		placeholder = '',
		class: className = '',
		style = '',
		wrap = false,
		onchange,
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

	// Names the Code node provides, offered by autocompletion.
	const globals: Record<string, { label: string; detail: string }[]> = {
		javascript: [
			{ label: 'items', detail: 'input items [{ json }]' },
			{ label: '$json', detail: 'current item' },
			{ label: '$input', detail: 'input helpers' },
			{ label: '$node', detail: 'output of another step' },
			{ label: '$vars', detail: 'workspace variables' },
			{ label: '$now', detail: 'current time' },
			{ label: '$h', detail: 'helpers: uuid, sha256, base64, slug, formatDate, addDays' },
			{ label: 'console.log', detail: 'write to the execution log' }
		],
		python: [
			{ label: 'items', detail: 'input items [{"json": dict}]' },
			{ label: 'item', detail: 'current item (each mode)' },
			{ label: 'nodes', detail: 'outputs of other steps' },
			{ label: 'vars', detail: 'workspace variables' },
			{ label: 'execution', detail: 'execution info' },
			{ label: 'workflow', detail: 'workflow info' }
		]
	};

	function capivaraflowCompletions(lang: string) {
		return (ctx: CompletionContext) => {
			const word = ctx.matchBefore(/[\w$.]*/);
			if (!word || (word.from === word.to && !ctx.explicit)) return null;
			return {
				from: word.from,
				options: (globals[lang] ?? []).map((g) => ({ label: g.label, detail: g.detail, type: 'variable' }))
			};
		};
	}

	function langExt(lang: string): Extension {
		// Our globals first, then the language's own suggestions.
		switch (lang) {
			case 'python':
				return [python(), indentUnit.of('    '), autocompletion({ override: [capivaraflowCompletions('python'), pyLocal, pyGlobal] })];
			case 'json':
				return [json(), linter(jsonParseLinter()), autocompletion()];
			case 'go':
				return [go(), indentUnit.of('\t'), autocompletion()];
			case 'php':
				return [php(), indentUnit.of('    '), autocompletion()];
			case 'ruby':
				return [StreamLanguage.define(ruby), autocompletion()];
			case 'shell':
				return [StreamLanguage.define(shell), autocompletion()];
			case 'sql':
				return [sql(), autocompletion()];
			case 'yaml':
				return [StreamLanguage.define(yaml), indentUnit.of('  '), autocompletion()];
			case 'dockerfile':
				return [StreamLanguage.define(dockerFile), autocompletion()];
			case 'plain':
				return [autocompletion()];
			default:
				return [javascript(), autocompletion({ override: [capivaraflowCompletions('javascript'), jsLocal, completeFromList(jsSnippets)] })];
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
					history(),
					drawSelection(),
					dropCursor(),
					// Several cursors: Ctrl+click adds one, Alt+drag selects a column,
					// Ctrl+D takes the next occurrence.
					EditorState.allowMultipleSelections.of(true),
					rectangularSelection(),
					crosshairCursor(),
					lintGutter(),
					indentOnInput(),
					bracketMatching(),
					closeBrackets(),
					highlightActiveLine(),
					highlightSelectionMatches(),
					syntaxHighlighting(classHighlighter),
					keymap.of([
						{ key: 'Mod-Enter', run: () => (flush(), onrun?.(), !!onrun) },
						{ key: 'Mod-s', run: () => (flush(), onsave?.(), true) }
					]),
					wrapConf.of(wrap ? EditorView.lineWrapping : []),
					keymap.of([...lintKeymap, ...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab]),
					cmPlaceholder(placeholder),
					langConf.of(langExt(language)),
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
		view?.dispatch({ effects: langConf.reconfigure(langExt(language)) });
	});

	$effect(() => {
		view?.dispatch({ effects: roConf.reconfigure([EditorState.readOnly.of(readonly), EditorView.editable.of(!readonly)]) });
	});

	$effect(() => {
		view?.dispatch({ effects: wrapConf.reconfigure(wrap ? EditorView.lineWrapping : []) });
	});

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
