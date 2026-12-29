<script lang="ts">
	import { confirmAction, askText } from '#lib/ask/ask.svelte.js';
	import { onMount } from 'svelte';
	import { Plus, Trash2, KeyRound, Pencil, Plug } from '@lucide/svelte';
	import PageHeader from '#lib/components/PageHeader.svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { catColor } from '#lib/node-meta.js';
	import StepIcon from '#lib/components/StepIcon.svelte';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import type { Credential } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CredentialForm from '#lib/editor/CredentialForm.svelte';
	import { Trial } from '#lib/connections/trial.svelte.js';
	import TrialResult from '#lib/connections/TrialResult.svelte';
	import { Spinner } from '#lib/components/ui/spinner/index.js';

	let list = $state<Credential[] | null>(null);
	let open = $state(false);
	let editing = $state<Credential | null>(null);
	const load = async () => (list = await api.get<Credential[]>(wsPath('/credentials')));
	onMount(() => {
		load();
		// Back from the service after giving a connection access.
		const q = new URLSearchParams(location.search);
		if (q.has('connected')) toast.success(t('Account connected'));
		if (q.has('oauthError')) toast.error(t('oauth.failed', { why: q.get('oauthError') ?? '' }), { duration: 15000 });
		if (q.has('connected') || q.has('oauthError')) history.replaceState(history.state, '', location.pathname);
	});
	// What came of trying each connection of the list, by its id.
	let trials = $state<Record<string, Trial>>({});
	function test(c: Credential) {
		trials[c.id] ??= new Trial();
		void trials[c.id].run(c.id);
	}
	const ct = (name: string) => session.credentialTypes.find((c) => c.name === name);

	async function remove(c: Credential) {
		const at = wsPath(`/credentials/${c.id}`);
		try {
			// Steps that use it stop working: whoever deletes it sees which ones.
			const { uses } = await api.get<{ uses?: { workflow: string; steps: string[] }[] }>(at);
			const list = (uses ?? []).map((u) => `${u.workflow} (${u.steps.join(', ')})`).join('; ');
			const body = list ? t('refusal.connection_used', { list }) : undefined;
			if (!(await confirmAction({ title: t('confirm.delete', { name: c.name }), body, action: t(list ? 'Delete anyway' : 'Delete'), destructive: true }))) return;
			await api.del(at + '?confirm=1');
			toast.success(t('Deleted'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
		load();
	}
</script>

<svelte:head><title>{t('Credentials')} · capivaraflow</title></svelte:head>

<div class="h-full overflow-y-auto">
	<div class="page-frame">
		<PageHeader icon={Plug} title={t('Connections')} count={list?.length} lead={t('cred.secure')}>
			{#snippet tools()}
				<div class="flex-1"></div>
				{#if can('edit')}<Button class="h-10" onclick={() => (open = true)}><Plus data-icon="inline-start" />{t('New connection')}</Button>{/if}
			{/snippet}
		</PageHeader>

		{#if list && !list.length}
			<Empty.Root class="mt-8 border border-dashed">
				<Empty.Header>
					<Empty.Media variant="icon"><KeyRound /></Empty.Media>
					<Empty.Description>{t('empty.credentials')}</Empty.Description>
				</Empty.Header>
			</Empty.Root>
		{:else if list}
			<ul class="mt-6 divide-y rounded-xl border bg-card">
				{#each list as c (c.id)}
					{@const type = ct(c.type)}
					{@const tool = session.nodeTypes.find((n) => n.product && n.credentials?.includes(c.type))}
					<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
					<li {...props} class="px-4 py-3">
						<div class="flex items-center gap-3">
						<span class="grid size-9 place-items-center rounded-lg" style:background="color-mix(in oklch, {catColor('http')} 13%, var(--card))" style:color={catColor('http')}><StepIcon type={tool ?? { type: c.type, icon: type?.icon ?? '', params: [] }} class="size-4" /></span>
						<div class="min-w-0 flex-1">
							<div class="text-sm font-medium wrap-anywhere">{c.name}</div>
							<div class="flex flex-wrap gap-x-3 text-xs text-muted-foreground"><span>{type?.displayName ?? c.type}</span><span>{relTime(c.createdAt)}</span>{#if c.connected === false}<span class="text-destructive">{t('Not connected')}</span>{/if}</div>
						</div>
						{#if type?.tests && can('edit')}
							<Button variant="outline" size="sm" class="max-sm:h-10" disabled={trials[c.id]?.busy} onclick={() => test(c)} aria-label={t('cred.test', { name: c.name })}>
								{#if trials[c.id]?.busy}<Spinner data-icon="inline-start" />{/if}{t('Test')}
							</Button>
						{/if}
						{#if can('credentials')}
							<Button variant="ghost" size="icon-sm" class="max-sm:size-10" onclick={() => (editing = c)} aria-label={t('Edit')}><Pencil /></Button>
							<Button variant="ghost" size="icon-sm" class="max-sm:size-10" onclick={() => remove(c)} aria-label={t('Delete')}><Trash2 /></Button>
						{/if}
						</div>
						{#if trials[c.id]}<div class="mt-2 pl-12 max-sm:pl-0"><TrialResult trial={trials[c.id]} /></div>{/if}
					</li>
					{/snippet}</ContextMenu.Trigger>
					{#if can('credentials')}
					<ContextMenu.Content class="w-52">
						<ContextMenu.Item onSelect={() => (editing = c)}><Pencil />{t('Edit')}</ContextMenu.Item>
						<ContextMenu.Separator />
						<ContextMenu.Item variant="destructive" onSelect={() => remove(c)}><Trash2 />{t('Delete')}</ContextMenu.Item>
					</ContextMenu.Content>
					{/if}
					</ContextMenu.Root>
				{/each}
			</ul>
		{/if}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[min(90dvh,48rem)] flex-col sm:max-w-lg">
		<Dialog.Header><Dialog.Title>{t('New connection')}</Dialog.Title><Dialog.Description>{t('cred.secure')}</Dialog.Description></Dialog.Header>
		{#if open}
			<CredentialForm note={false} oncreated={() => { open = false; load(); }} oncancel={() => (open = false)} />
		{/if}
	</Dialog.Content>
</Dialog.Root>

<Dialog.Root open={!!editing} onOpenChange={(o) => { if (!o) editing = null; }}>
	<Dialog.Content class="flex max-h-[min(90dvh,48rem)] flex-col sm:max-w-lg">
		<Dialog.Header><Dialog.Title>{t('cred.edit.title', { name: editing?.name ?? '' })}</Dialog.Title><Dialog.Description>{t('cred.secure')}</Dialog.Description></Dialog.Header>
		{#if editing}
			{#key editing.id}
				<CredentialForm note={false} edit={editing} oncreated={() => { if (editing) trials[editing.id]?.clear(); editing = null; load(); }} oncancel={() => (editing = null)} />
			{/key}
		{/if}
	</Dialog.Content>
</Dialog.Root>
