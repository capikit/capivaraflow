<script lang="ts">
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { fail } from './actions.js';
	import ResourceForm from './ResourceForm.svelte';
	import { parseOne, toYAML, type Kind, type Resource } from './kinds.js';

	// What a workflow's step declares, filled in with the same form as on the
	// Infrastructure page. The step keeps it as YAML; it is applied when the
	// workflow is published.
	let { open = $bindable(false), kind: kindName, text, onsave }: { open?: boolean; kind: string; text: string; onsave: (yaml: string) => void } = $props();

	let kind = $state<Kind | null>(null);
	let form = $state<ResourceForm>();
	let error = $state('');
	$effect(() => {
		if (!open) return;
		error = '';
		if (kind?.name === kindName) return;
		api.get<Kind[]>(wsPath('/infra/kinds')).then((l) => (kind = l.find((k) => k.name === kindName) ?? null), fail);
	});

	const read = $derived.by<{ start: Resource; text: string }>(() => {
		try {
			return { start: { ...parseOne(text || `name: ''`), kind: kindName }, text: '' };
		} catch {
			return { start: { kind: kindName, name: '' }, text };
		}
	});

	function save() {
		try {
			const o = form!.current();
			// The step is of one kind: its file does not say it.
			onsave(toYAML(o, kind!).replace(/^kind: .*\n/, ''));
			open = false;
		} catch {
			error = t('infra.yaml.invalid');
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[92dvh] flex-col gap-4 sm:h-[min(44rem,92dvh)] sm:max-w-4xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header>
			<Dialog.Title class="first-letter:uppercase">{t(`kind.${kindName}`)}</Dialog.Title>
			<Dialog.Description>{t(`kind.${kindName}.help`)}</Dialog.Description>
		</Dialog.Header>
		{#if kind && open}
			<ResourceForm bind:this={form} {kind} start={read.start} text={read.text} mode="step" />
		{:else}
			<Skeleton class="min-h-0 flex-1" />
		{/if}
		{#if error}<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>{/if}
		<Dialog.Footer class="gap-2">
			<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
			<Button disabled={!kind} onclick={save}>{t('infra.step.use')}</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
