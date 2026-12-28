<script lang="ts">
	// The published versions of a workflow: what each one did, beside the draft,
	// and the way back to one. Going back changes the draft alone; what is
	// published goes on working until the draft is published.
	import { ArrowLeft, ChevronRight, History, Undo2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { i18n, relTime, t } from '#lib/i18n/index.svelte.js';
	import { nodeType } from '#lib/session.svelte.js';
	import { stepColor, summary } from '#lib/node-meta.js';
	import type { Graph } from '#lib/types.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import type { Editor } from './editor.svelte.js';
	import { besideDraft } from './order';

	type Version = { id: string; number: number; message: string; createdAt: string; graph: Graph };

	let { open = $bindable(false), ed, editable }: { open?: boolean; ed: Editor; editable: boolean } = $props();
	let versions = $state<Version[] | null>(null);
	let failed = $state(false);
	let chosen = $state<Version | null>(null);
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		failed = false;
		chosen = null;
		api
			.get<Version[]>(ed.path('/versions'))
			.then((v) => (versions = v))
			.catch(() => (failed = true));
	});

	const steps = $derived(chosen ? besideDraft(chosen.graph, ed.graph) : []);
	const when = (v: Version) => new Date(v.createdAt).toLocaleString(i18n.locale, { dateStyle: 'medium', timeStyle: 'short' });

	async function back(v: Version) {
		busy = true;
		try {
			await ed.save(); // what was in the draft stays one Undo away
			if (ed.unsaved) return;
			await api.post(ed.path(`/versions/${v.id}/restore`), {});
			open = false;
			toast.success(t('versions.back.done', { n: v.number }));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="border-b p-4 pr-12">
			<Dialog.Title>{chosen ? t('versions.one', { n: chosen.number }) : t('Versions')}</Dialog.Title>
			<Dialog.Description>{chosen ? [when(chosen), chosen.message].filter(Boolean).join(' · ') : t('versions.body')}</Dialog.Description>
		</Dialog.Header>
		<div class="min-h-0 flex-1 overflow-y-auto p-4">
			{#if failed}
				<p class="text-sm text-destructive">{t('error.generic')}</p>
			{:else if chosen}
				<ol class="grid gap-2">
					{#each steps as s (s.now + s.step.id)}
						{@const nt = nodeType(s.step.type)}
						{@const does = summary(nt, s.step, t).filter(Boolean).join(' · ')}
						<li class="flex min-h-12 items-center gap-3 rounded-lg border px-3 py-2.5 {s.now === 'new' ? 'border-dashed' : ''}">
							<StepIcon type={nt} node={s.step} class="size-4 shrink-0" style="color: {stepColor(nt)}" />
							<span class="min-w-0 flex-1">
								<span class="flex flex-wrap items-center gap-x-2 gap-y-1">
									<span class="min-w-0 font-medium break-words">{s.step.name}</span>
									{#if s.now !== 'same'}<Badge variant={s.now === 'new' ? 'outline' : 'secondary'}>{t('versions.step.' + s.now)}</Badge>{/if}
								</span>
								{#if does}<span class="block truncate text-xs text-muted-foreground">{does}</span>{/if}
							</span>
						</li>
					{/each}
				</ol>
			{:else if !versions}
				<div class="grid gap-2"><Skeleton class="h-14" /><Skeleton class="h-14" /></div>
			{:else if !versions.length}
				<Empty.Root>
					<Empty.Header>
						<Empty.Media variant="icon"><History /></Empty.Media>
						<Empty.Title>{t('versions.none')}</Empty.Title>
						<Empty.Description>{t('versions.none.d')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<ul class="grid gap-2">
					{#each versions as v (v.id)}
						<li>
							<button
								type="button"
								onclick={() => (chosen = v)}
								class="group flex min-h-12 w-full items-center gap-3 rounded-lg border px-3 py-2.5 text-left transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
							>
								<span class="min-w-0 flex-1">
									<span class="flex flex-wrap items-center gap-x-2 gap-y-1">
										<span class="font-medium">{t('versions.one', { n: v.number })}</span>
										{#if v.id === ed.wf?.publishedVersionId}<Badge>{t('Published')}</Badge>{/if}
									</span>
									<span class="block text-xs break-words text-muted-foreground">{[relTime(v.createdAt), v.message].filter(Boolean).join(' · ')}</span>
								</span>
								<ChevronRight class="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5" />
							</button>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
		{#if chosen}
			{@const v = chosen}
			<Dialog.Footer class="border-t p-4">
				<Button variant="outline" onclick={() => (chosen = null)}><ArrowLeft data-icon="inline-start" />{t('versions.all')}</Button>
				{#if editable}
					<Button onclick={() => back(v)} disabled={busy || steps.every((s) => s.now === 'same')}><Undo2 data-icon="inline-start" />{t('versions.back')}</Button>
				{/if}
			</Dialog.Footer>
		{/if}
	</Dialog.Content>
</Dialog.Root>
