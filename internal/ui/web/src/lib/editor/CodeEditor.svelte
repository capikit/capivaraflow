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
		highlightSpecialChars,
		placeholder as cmPlaceholder
	} from '@codemirror/view';
	import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
	import { bracketMatching, foldGutter, foldKeymap, indentOnInput, indentUnit, syntaxHighlighting } from '@codemirror/language';
	import { autocompletion, closeBrackets, closeBracketsKeymap, completeFromList, completionKeymap, type CompletionContext } from '@codemirror/autocomplete';
	import { highlightSelectionMatches, searchKeymap } from '@codemirror/search';
	import { javascript, localCompletionSource as jsLocal, snippets as jsSnippets } from '@codemirror/lang-javascript';
	import { python, localCompletionSource as pyLocal, globalCompletion as pyGlobal } from '@codemirror/lang-python';
	import { json } from '@codemirror/lang-json';
	import { sql } from '@codemirror/lang-sql';
	import { classHighlighter } from '@lezer/highlight';
	import { cn } from '#lib/utils.js';

	let {
		value = '',
		language = 'javascript',
		readonly = false,
		placeholder = '',
		class: className = '',
		onchange,
		oncursor
	}: {
		value?: string;
		language?: string;
		readonly?: boolean;
		placeholder?: string;
		class?: string;
		/** called with the new text when the editor loses focus or after a pause in typing */
		onchange?: (v: string) => void;
		oncursor?: (pos: { line: number; col: number }) => void;
	} = $props();

	let host: HTMLDivElement;
	let view: EditorView | null = null;
	const langConf = new Compartment();
	const roConf = new Compartment();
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

	function llmflowCompletions(lang: string) {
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
				return [python(), indentUnit.of('    '), autocompletion({ override: [llmflowCompletions('python'), pyLocal, pyGlobal] })];
			case 'json':
				return [json(), autocompletion()];
			case 'sql':
				return [sql(), autocompletion()];
			case 'shell':
			case 'plain':
				return [autocompletion()];
			default:
				return [javascript(), autocompletion({ override: [llmflowCompletions('javascript'), jsLocal, completeFromList(jsSnippets)] })];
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
					indentOnInput(),
					bracketMatching(),
					closeBrackets(),
					highlightActiveLine(),
					highlightSelectionMatches(),
					syntaxHighlighting(classHighlighter),
					keymap.of([...closeBracketsKeymap, ...defaultKeymap, ...searchKeymap, ...historyKeymap, ...foldKeymap, ...completionKeymap, indentWithTab]),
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
							oncursor?.({ line: line.number, col: pos - line.from + 1 });
						}
					}),
					EditorView.domEventHandlers({ blur: () => flush() })
				]
			})
		});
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

	export function focus() {
		view?.focus();
	}
</script>

<div bind:this={host} class={cn('code-editor overflow-hidden rounded-md border border-input bg-background text-[12.5px]', className)}></div>
