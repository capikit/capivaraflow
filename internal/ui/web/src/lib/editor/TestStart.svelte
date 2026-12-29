<script lang="ts">
	// What a test starts with, when the workflow waits for something to arrive:
	// a form is filled in, a web call or a message is written here. Without it
	// the test would go on with nothing, and save or send empty answers.
	import { Play, ExternalLink } from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { nodeType } from '#lib/session.svelte.js';
	import type { GraphNode } from '#lib/types.js';
	import type { Editor } from './editor.svelte.js';
	import type { TestRun } from './context';

	let { ed }: { ed: Editor } = $props();
	let open = $state(false);
	let start = $state<GraphNode>();
	let how = $state<TestRun>({});
	let text = $state('');
	let fromLast = $state(false);
	let invalid = $state(false);
	const path = $derived(String(start?.params?.path ?? '').trim().replace(/^\/+|\/+$/g, ''));

	/** The step a test begins with, as the server picks it: started by hand first. */
	function first(): GraphNode | undefined {
		const fed = new Set(ed.graph.edges.map((e) => e.target));
		const own = ed.graph.nodes.filter((n) => !n.disabled && !fed.has(n.id) && nodeType(n.type)?.kind === 'trigger');
		return own.find((n) => n.type === 'trigger.manual') ?? own[0];
	}

	/** An example of what a form sends, for a check run: nobody fills it in. */
	function answers(form: GraphNode) {
		const kinds: Record<string, unknown> = { email: 'ana@example.com', number: 10, checkbox: true, date: new Date().toISOString().slice(0, 10) };
		const out: Record<string, unknown> = {};
		for (const f of (form.params?.fields ?? []) as Record<string, any>[]) {
			const name = f.name?.trim() || String(f.label ?? '').trim().toLowerCase().replace(/[^a-z0-9_]+/g, '_').replace(/^_+|_+$/g, '');
			const choices = Array.isArray(f.options) ? f.options : String(f.options ?? '').split(/\n|,/);
			if (name) out[name] = f.type === 'select' ? String(choices[0] ?? '').trim() : (kinds[f.type] ?? f.label ?? name);
		}
		return out;
	}

	/** Runs the draft, or first asks for what it starts with. */
	export async function test(as: TestRun = {}) {
		how = as;
		start = as.from ? ed.graph.nodes.find((n) => n.id === as.from) : first();
		const form = start?.type === 'trigger.form';
		const sample = start && (form ? answers(start) : nodeType(start.type)?.sample);
		if (!start || start.pinnedData?.length || !sample) return begin();
		const last = ed.runs[start.id]?.output?.main?.[0];
		fromLast = !!last && Object.keys(last).length > 0;
		text = JSON.stringify(fromLast ? last : sample, null, 2);
		invalid = false;
		open = true;
	}

	const begin = (data?: Record<string, unknown>) => ed.run(how.from, how.check, { upTo: how.upTo, data });

	function run() {
		let data: unknown;
		try {
			data = JSON.parse(text);
		} catch {
			/* said below */
		}
		invalid = !data || typeof data !== 'object' || Array.isArray(data);
		if (invalid) return;
		open = false;
		begin(data as Record<string, unknown>);
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-lg">
		{#if start?.type === 'trigger.form' && !how.check}
			<Dialog.Header>
				<Dialog.Title>{t('test.form.title')}</Dialog.Title>
				<Dialog.Description>{path ? t('test.form.body') : t('test.form.path')}</Dialog.Description>
			</Dialog.Header>
			<Dialog.Footer>
				{#if fromLast}
					<Button variant="outline" onclick={run}><Play data-icon="inline-start" />{t('test.form.last')}</Button>
				{/if}
				{#if path}
					<Button href={`/form-test/${path.split('/').map(encodeURIComponent).join('/')}`} target="_blank" onclick={() => (open = false)}>
						<ExternalLink data-icon="inline-start" />{t('test.form.open')}
					</Button>
				{/if}
			</Dialog.Footer>
		{:else}
			<Dialog.Header>
				<Dialog.Title>{t('test.data.title')}</Dialog.Title>
				<Dialog.Description>{fromLast ? t('test.data.last') : t('test.data.body')}</Dialog.Description>
			</Dialog.Header>
			<Field.Field data-invalid={invalid ? 'true' : undefined}>
				<Field.Label for="test-data">{t('test.data.label')}</Field.Label>
				<Textarea id="test-data" rows={12} class="max-h-[50dvh] font-mono text-xs" spellcheck={false} bind:value={text} />
				{#if invalid}<Field.Error>{t('test.data.invalid')}</Field.Error>{/if}
			</Field.Field>
			<Dialog.Footer>
				<Button onclick={run}><Play data-icon="inline-start" />{t(how.check ? 'Check run' : 'Test run')}</Button>
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
