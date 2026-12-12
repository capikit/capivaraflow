<script lang="ts">
	import { onMount } from 'svelte';
	import { Plus, Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { session, wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { iconFor } from '#lib/node-meta.js';
	import type { Credential } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CredentialForm from '#lib/editor/CredentialForm.svelte';

	let list = $state<Credential[] | null>(null);
	let open = $state(false);
	const load = async () => (list = await api.get<Credential[]>(wsPath('/credentials')));
	onMount(load);
	const ct = (name: string) => session.credentialTypes.find((c) => c.name === name);

	async function remove(c: Credential) {
		if (!confirm(t('confirm.delete', { name: c.name }))) return;
		await api.del(wsPath(`/credentials/${c.id}`));
		toast.success(t('Deleted'));
		load();
	}
</script>

<svelte:head><title>{t('Credentials')} · llmflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="mx-auto max-w-3xl px-6 pt-10 pb-16 sm:px-10">
		<header class="flex items-end justify-between gap-4">
			<div>
				<h1 class="text-2xl font-semibold tracking-tight">{t('Credentials')}</h1>
				<p class="mt-1 text-sm text-muted-foreground">{t('cred.secure')}</p>
			</div>
			{#if can('edit')}<Button variant="outline" onclick={() => (open = true)}><Plus />{t('New credential')}</Button>{/if}
		</header>

		{#if list && !list.length}
			<p class="mt-12 max-w-md text-sm text-muted-foreground">{t('empty.credentials')}</p>
		{:else if list}
			<ul class="mt-6 divide-y rounded-xl border bg-card">
				{#each list as c (c.id)}
					{@const type = ct(c.type)}
					{@const Icon = iconFor(type?.icon)}
					<li class="flex items-center gap-3 px-4 py-3">
						<span class="grid size-8 place-items-center rounded-lg bg-muted text-muted-foreground"><Icon class="size-4" /></span>
						<div class="min-w-0 flex-1">
							<div class="truncate text-sm font-medium">{c.name}</div>
							<div class="flex gap-3 text-xs text-muted-foreground"><span>{type?.displayName ?? c.type}</span><span>{relTime(c.createdAt)}</span></div>
						</div>
						{#if can('credentials')}
							<Button variant="ghost" size="icon-sm" onclick={() => remove(c)} aria-label={t('Delete')}><Trash2 /></Button>
						{/if}
					</li>
				{/each}
			</ul>
		{/if}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header><Dialog.Title>{t('New credential')}</Dialog.Title></Dialog.Header>
		{#if open}
			<CredentialForm oncreated={() => { open = false; load(); }} oncancel={() => (open = false)} />
		{/if}
	</Dialog.Content>
</Dialog.Root>
