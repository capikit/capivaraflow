<script lang="ts">
	import { Undo2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import type { ServiceRevision, ServiceView } from '#lib/types.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import StateDot from './StateDot.svelte';
	import { fail } from './actions.js';
	import { revisionState, revisionWho, revisionChanges } from './revisions.js';

	// An application's revisions, newest first, each with a way back to it.
	let {
		open = $bindable(false),
		service,
		reload
	}: { open?: boolean; service: ServiceView | null; reload: () => unknown } = $props();
	let revisions = $state<ServiceRevision[] | null>(null);
	let busy = $state(false);

	async function load() {
		if (!service) return;
		try {
			revisions = await api.get<ServiceRevision[]>(wsPath(`/services/${service.id}/revisions`));
		} catch (e) {
			fail(e);
		}
	}
	$effect(() => {
		if (!open || !service) return;
		revisions = null;
		load();
		const timer = setInterval(load, 3000);
		return () => clearInterval(timer);
	});

	async function rollback(r: ServiceRevision) {
		if (!service) return;
		const ok = await confirmAction({
			title: t('Go back to revision {n}?', { n: r.number }),
			body: t('infra.rollback.confirm', { image: r.spec.image }),
			action: t('Roll back')
		});
		if (!ok) return;
		busy = true;
		try {
			await api.post(wsPath(`/services/${service.id}/rollback`), { revision: r.number });
			toast.success(t('Rolling {name} back to revision {n}', { name: service.name, n: r.number }));
			await Promise.all([load(), reload()]);
		} catch (e) {
			fail(e);
		} finally {
			busy = false;
		}
	}
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex data-[side=right]:w-full flex-col gap-0 sm:max-w-2xl">
		<Sheet.Header class="border-b">
			<Sheet.Title>{t('History')}: {service?.name}</Sheet.Title>
			<Sheet.Description>{t('infra.history.body')}</Sheet.Description>
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-y-auto p-4">
			{#if revisions === null}
				<Skeleton class="h-24" />
			{:else if !revisions.length}
				<Empty.Root>
					<Empty.Header><Empty.Title>{t('infra.history.empty')}</Empty.Title></Empty.Header>
				</Empty.Root>
			{:else}
				<ol class="grid gap-2">
					{#each revisions as r (r.id)}
						{@const current = r.number === service?.revision}
						{@const st = revisionState(r, current)}
						<li class="rounded-lg border p-3" class:bg-muted={current}>
							<div class="flex flex-wrap items-center gap-x-3 gap-y-1">
								<span class="font-medium tabular-nums">{t('Revision {n}', { n: r.number })}</span>
								{#if current}<Badge variant="secondary">{t('Current')}</Badge>{/if}
								<StateDot tone={st.tone} label={t(st.label)} />
								<span class="ms-auto text-xs text-muted-foreground">{relTime(r.createdAt)}</span>
							</div>
							<p class="mt-1 text-xs text-muted-foreground">
								{[
									t('revision.source.' + r.source),
									revisionWho(r),
									revisionChanges(r)
										.map((c) => t(c.key, { n: c.n ?? '' }))
										.join(', ')
								]
									.filter(Boolean)
									.join(' · ')}
							</p>
							<p class="mt-1 truncate font-mono text-xs">{r.spec.image}</p>
							{#if r.reason}
								<p class="mt-2 rounded-md bg-muted/60 px-2 py-1 font-mono text-xs text-muted-foreground">
									{r.reason}
								</p>
							{/if}
							{#if !current && can('edit')}
								<div class="mt-2">
									<Button variant="outline" size="sm" disabled={busy} onclick={() => rollback(r)}>
										<Undo2 data-icon="inline-start" />{t('Roll back to this')}
									</Button>
								</div>
							{/if}
						</li>
					{/each}
				</ol>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
