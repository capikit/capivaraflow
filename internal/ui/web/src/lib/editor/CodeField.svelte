<script lang="ts">
	// A code field inside a form: the same editor as the code window, with a
	// strip on top that says the language and gives the three things most used
	// (find, format, open the full window). Everything else is in the window.
	import { Maximize2, Search, WandSparkles } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { Button } from '#lib/components/ui/button/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';
	import CodeEditor, { type Problem } from './CodeEditor.svelte';
	import CodeStudio, { type StudioContext } from './CodeStudio.svelte';
	import { detect, language as langOf } from './code/languages.js';

	let {
		value,
		language,
		languageLabel,
		filename,
		title,
		readonly = false,
		placeholder = '',
		studio,
		class: className = '',
		onchange
	}: {
		value: string;
		language: string;
		languageLabel?: string;
		/** The file this text is, when it is one: it picks the language of plain text. */
		filename?: string;
		title: string;
		readonly?: boolean;
		placeholder?: string;
		studio?: StudioContext;
		class?: string;
		onchange: (v: string) => void;
	} = $props();

	const lang = $derived(language === 'plain' && filename ? detect(filename) : language);
	const label = $derived(lang === language && languageLabel ? languageLabel : t(langOf(lang).label));
	let editor = $state<ReturnType<typeof CodeEditor>>();
	let expanded = $state(false);
	let problems = $state<Problem[]>([]);
	const errors = $derived(problems.filter((p) => p.severity === 'error'));
</script>

{#snippet tool(text: string, Icon: any, onclick: () => void)}
	<Tip {text}>
		{#snippet trigger(tip)}<Button {...tip} variant="ghost" size="icon-xs" class="text-muted-foreground" {onclick} aria-label={text}><Icon /></Button>{/snippet}
	</Tip>
{/snippet}

<div class={cn('code-field overflow-hidden rounded-md border border-input bg-background focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/30', className)}>
	<div class="flex h-7 items-center gap-0.5 border-b bg-muted/40 pr-1 pl-2.5 text-xs">
		<span class="font-medium">{label}</span>
		{#if errors.length}
			<button class="ml-2 truncate text-destructive hover:underline" onclick={() => editor?.goto(errors[0].line)}>
				{t('Line {n}', { n: errors[0].line })}: {errors[0].message}
			</button>
		{/if}
		<span class="ml-auto"></span>
		{@render tool(t('Find and replace'), Search, () => editor?.run('find'))}
		{#if !readonly}
			{@render tool(t('Format the document'), WandSparkles, () => editor?.run('format') === false && toast.error(t('code.format.failed')))}
		{/if}
		{@render tool(t('Open in full editor'), Maximize2, () => (editor?.commit(), (expanded = true)))}
	</div>
	<CodeEditor
		bind:this={editor}
		{value}
		language={lang}
		{readonly}
		{placeholder}
		class="max-h-80 rounded-none border-0 shadow-none! [&_.cm-editor]:max-h-80 [&_.cm-scroller]:min-h-32"
		{onchange}
		onproblems={(l) => (problems = l)}
		onpalette={() => (expanded = true)}
	/>
</div>
{#if expanded}
	<CodeStudio bind:open={expanded} {title} {value} language={lang} languageLabel={lang === language ? languageLabel : undefined} {filename} {readonly} {studio} {onchange} />
{/if}
