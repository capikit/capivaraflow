<script lang="ts">
	import { onMount } from 'svelte';
	import { CircleCheck, CircleAlert, FileCode } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import * as Item from '#lib/components/ui/item/index.js';

	// The server's manifests folder (administrators): YAML files the server
	// applies when they change, and what each one did.
	type File = { path: string; workspace?: string; status: 'applied' | 'error'; messages?: string[]; error?: string; appliedAt: string };
	type State = { enabled: boolean; dir?: string; files: File[] };

	let s = $state<State | null>(null);
	let failed = $state(false);

	async function load() {
		try {
			s = await api.get<State>('/manifests');
			failed = false;
		} catch {
			failed = true;
		}
	}
	onMount(() => {
		load();
		const timer = setInterval(load, 10000);
		return () => clearInterval(timer);
	});
</script>

<div class="rounded-xl border bg-card p-4">
	{#if failed}
		<p class="text-sm text-muted-foreground">{t('manifests.unavailable')}</p>
	{:else if !s}
		<Spinner />
	{:else if !s.enabled}
		<p class="text-[13px] text-muted-foreground">{t('manifests.off')}</p>
	{:else}
		<p class="text-[13px] text-pretty text-muted-foreground">
			{t('manifests.where')}
			<code class="rounded bg-muted px-1 py-0.5 font-mono text-xs break-all text-foreground">{s.dir}</code>
			<br />
			{t('manifests.how')}
		</p>
		{#if s.files.length}
			<Item.Group class="mt-4 gap-1.5">
				{#each s.files as f (f.path)}
					<Item.Root variant="outline" size="sm">
						<Item.Media variant="icon">
							{#if f.status === 'error'}<CircleAlert class="text-destructive" />{:else}<CircleCheck class="text-success" />{/if}
						</Item.Media>
						<Item.Content class="min-w-0">
							<Item.Title class="font-mono text-[13px] break-all">{f.path}</Item.Title>
							<Item.Description class="line-clamp-none">
								{#if f.workspace}{f.workspace} · {/if}{relTime(f.appliedAt)}
								<span class="block {f.status === 'error' ? 'text-destructive' : ''}">
									{f.status === 'error' ? f.error : (f.messages ?? []).join('; ')}
								</span>
							</Item.Description>
						</Item.Content>
					</Item.Root>
				{/each}
			</Item.Group>
		{:else}
			<p class="mt-4 text-sm text-muted-foreground"><FileCode class="mr-1 inline size-4" />{t('manifests.none')}</p>
		{/if}
	{/if}
</div>
