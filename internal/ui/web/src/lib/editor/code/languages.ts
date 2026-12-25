// The languages the code editor knows: highlighting, suggestions, checks as
// you type, the indentation each one is written with, and the file names that
// tell which one a file is.
import type { Extension } from '@codemirror/state';
import { StreamLanguage } from '@codemirror/language';
import { autocompletion, completeFromList, type CompletionContext } from '@codemirror/autocomplete';
import { linter, type Diagnostic } from '@codemirror/lint';
import { javascript, localCompletionSource as jsLocal, snippets as jsSnippets } from '@codemirror/lang-javascript';
import { python, localCompletionSource as pyLocal, globalCompletion as pyGlobal } from '@codemirror/lang-python';
import { json, jsonParseLinter } from '@codemirror/lang-json';
import { go } from '@codemirror/lang-go';
import { php } from '@codemirror/lang-php';
import { sql } from '@codemirror/lang-sql';
import { ruby } from '@codemirror/legacy-modes/mode/ruby';
import { shell } from '@codemirror/legacy-modes/mode/shell';
import { yaml } from '@codemirror/legacy-modes/mode/yaml';
import { dockerFile } from '@codemirror/legacy-modes/mode/dockerfile';
import { toml } from '@codemirror/legacy-modes/mode/toml';
import { properties } from '@codemirror/legacy-modes/mode/properties';
import { nginx } from '@codemirror/legacy-modes/mode/nginx';
import { xml, html } from '@codemirror/legacy-modes/mode/xml';
import { css } from '@codemirror/legacy-modes/mode/css';
import { parseDocument } from 'yaml';

/** How a language is indented: a number of spaces, or a tab. */
export type Indent = '2' | '4' | 'tab';

export interface Language {
	id: string;
	label: string;
	/** The name the editor's tab shows for a piece of code without a file. */
	file: string;
	indent: Indent;
	/** Whether "Format document" can rebuild the text (JSON), not only tidy it. */
	formats?: boolean;
}

export const LANGUAGES: Language[] = [
	{ id: 'javascript', label: 'JavaScript', file: 'main.js', indent: '2' },
	{ id: 'python', label: 'Python', file: 'main.py', indent: '4' },
	{ id: 'go', label: 'Go', file: 'main.go', indent: 'tab' },
	{ id: 'ruby', label: 'Ruby', file: 'main.rb', indent: '2' },
	{ id: 'php', label: 'PHP', file: 'main.php', indent: '4' },
	{ id: 'shell', label: 'Shell', file: 'main.sh', indent: '2' },
	{ id: 'sql', label: 'SQL', file: 'query.sql', indent: '2' },
	{ id: 'json', label: 'JSON', file: 'data.json', indent: '2', formats: true },
	{ id: 'yaml', label: 'YAML', file: 'file.yaml', indent: '2' },
	{ id: 'dockerfile', label: 'Dockerfile', file: 'Dockerfile', indent: '4' },
	{ id: 'toml', label: 'TOML', file: 'file.toml', indent: '2' },
	{ id: 'ini', label: 'INI', file: 'file.conf', indent: '2' },
	{ id: 'nginx', label: 'Nginx', file: 'nginx.conf', indent: '4' },
	{ id: 'html', label: 'HTML', file: 'index.html', indent: '2' },
	{ id: 'xml', label: 'XML', file: 'file.xml', indent: '2' },
	{ id: 'css', label: 'CSS', file: 'style.css', indent: '2' },
	{ id: 'plain', label: 'Text', file: 'file.txt', indent: '2' }
];

export const language = (id: string): Language => LANGUAGES.find((l) => l.id === id) ?? LANGUAGES[0];

const BY_EXT: Record<string, string> = {
	js: 'javascript', mjs: 'javascript', cjs: 'javascript', ts: 'javascript', py: 'python', go: 'go', rb: 'ruby', php: 'php',
	sh: 'shell', bash: 'shell', zsh: 'shell', env: 'shell', sql: 'sql', json: 'json', yaml: 'yaml', yml: 'yaml', toml: 'toml',
	ini: 'ini', conf: 'ini', cfg: 'ini', cnf: 'ini', properties: 'ini', html: 'html', htm: 'html', xml: 'xml', svg: 'xml', css: 'css'
};

/** The language a file name points at ('plain' when it says nothing). */
export function detect(name: string): string {
	const base = (name.split('/').pop() ?? '').toLowerCase();
	if (!base) return 'plain';
	if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
	if (base === 'nginx.conf' || name.includes('/nginx/')) return 'nginx';
	if (base.startsWith('.env')) return 'shell';
	return BY_EXT[base.includes('.') ? base.split('.').pop()! : ''] ?? 'plain';
}

// Names the Code step provides, offered by autocompletion.
const globals: Record<string, { label: string; detail: string }[]> = {
	javascript: [
		{ label: 'items', detail: 'input items [{ json }]' },
		{ label: '$json', detail: 'current item' },
		{ label: '$input', detail: 'input helpers' },
		{ label: '$node', detail: 'output of another step' },
		{ label: '$vars', detail: 'workspace variables' },
		{ label: '$now', detail: 'current time' },
		{ label: '$h', detail: 'helpers: uuid, sha256, base64, slug, formatDate, addDays, startOf' },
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

function stepNames(lang: string) {
	return (ctx: CompletionContext) => {
		const word = ctx.matchBefore(/[\w$.]*/);
		if (!word || (word.from === word.to && !ctx.explicit)) return null;
		return { from: word.from, options: (globals[lang] ?? []).map((g) => ({ label: g.label, detail: g.detail, type: 'variable' })) };
	};
}

// YAML is read with a real parser as you type: a wrong indent or a tab shows
// on its line before the file reaches the server.
const yamlLinter = linter((view) => {
	const text = view.state.doc.toString();
	if (!text.trim()) return [];
	const out: Diagnostic[] = [];
	const add = (list: { pos: [number, number]; message: string }[], severity: 'error' | 'warning') => {
		for (const e of list) {
			const from = Math.min(e.pos[0], text.length);
			const to = Math.min(Math.max(e.pos[1], from + 1), text.length);
			out.push({ from, to: Math.max(to, from), severity, message: e.message.split('\n')[0].replace(/ at line \d+, column \d+:?$/, '') });
		}
	};
	try {
		const doc = parseDocument(text, { prettyErrors: false });
		add(doc.errors, 'error');
		add(doc.warnings, 'warning');
	} catch {
		// Several documents in one file are fine here; the parser only takes one.
	}
	return out;
});

/** What CodeMirror needs for a language. */
export function languageExtension(id: string): Extension {
	switch (id) {
		case 'python':
			return [python(), autocompletion({ override: [stepNames('python'), pyLocal, pyGlobal] })];
		case 'json':
			return [json(), linter(jsonParseLinter()), autocompletion()];
		case 'go':
			return [go(), autocompletion()];
		case 'php':
			return [php(), autocompletion()];
		case 'ruby':
			return [StreamLanguage.define(ruby), autocompletion()];
		case 'shell':
			return [StreamLanguage.define(shell), autocompletion()];
		case 'sql':
			return [sql(), autocompletion()];
		case 'yaml':
			return [StreamLanguage.define(yaml), yamlLinter, autocompletion()];
		case 'dockerfile':
			return [StreamLanguage.define(dockerFile), autocompletion()];
		case 'toml':
			return [StreamLanguage.define(toml), autocompletion()];
		case 'ini':
			return [StreamLanguage.define(properties), autocompletion()];
		case 'nginx':
			return [StreamLanguage.define(nginx), autocompletion()];
		case 'html':
			return [StreamLanguage.define(html), autocompletion()];
		case 'xml':
			return [StreamLanguage.define(xml), autocompletion()];
		case 'css':
			return [StreamLanguage.define(css), autocompletion()];
		case 'plain':
			return [autocompletion()];
		default:
			return [javascript(), autocompletion({ override: [stepNames('javascript'), jsLocal, completeFromList(jsSnippets)] })];
	}
}
