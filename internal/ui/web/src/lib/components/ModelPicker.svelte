<script lang="ts">
	import { providersLink } from '#lib/settings-links.js';
	// One window chooses a model: every provider of the workspace with its
	// models, and a search across all of them. The assistant's model menu and
	// the agents of a room use it.
	import ProviderIcon from '#lib/components/ProviderIcon.svelte';
	import { Check, Loader } from '@lucide/svelte';
	import * as Command from '#lib/components/ui/command/index.js';
	import { api } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';

	let {
		open = $bindable(false),
		providerId = '',
		model = '',
		onchoose
	}: {
		open?: boolean;
		/** the chosen provider ('' for none) and model ('' for its default) */
		providerId?: string;
		model?: string;
		onchoose: (providerId: string, model: string) => void;
	} = $props();

	// Models of each provider, loaded when the window opens.
	let models = $state<Record<string, string[] | 'loading' | 'error'>>({});
	async function load(id: string) {
		if (models[id] && models[id] !== 'error') return;
		models[id] = 'loading';
		try {
			const res = await api.get<{ models: string[] }>(wsPath(`/providers/${id}/models`));
			models[id] = res.models ?? [];
		} catch {
			models[id] = 'error';
		}
	}
	$effect(() => {
		if (open) for (const p of session.providers) if (p.installed !== false) load(p.id);
	});
	function choose(id: string, m = '') {
		onchoose(id, m);
		open = false;
	}
</script>

<Command.Dialog bind:open title={t('Model')} description={t('Search models')} class="sm:max-w-lg">
	<Command.Input placeholder={t('Search models')} />
	<Command.List class="max-h-[60dvh]">
		<Command.Empty>{t('chat.models.none')}</Command.Empty>
		{#each session.providers as p (p.id)}
			{@const list = models[p.id]}
			<Command.Group heading={p.name}>
				{#if p.installed === false}
					<p class="px-2 py-1.5 text-[12.5px] text-muted-foreground">
						{t('provider.notInstalled')}
					</p>
				{:else}
					<Command.Item
						value="{p.name} {t('Default')} {p.defaultModel}"
						onSelect={() => choose(p.id)}
					>
						<ProviderIcon kind={p.kind} />
						<span class="min-w-0 flex-1">
							{p.defaultModel || t('chat.model.auto')}
							<span class="block text-xs text-muted-foreground">{t('chat.model.default')}</span>
						</span>
						{#if providerId === p.id && !model}<Check class="size-4 shrink-0" />{/if}
					</Command.Item>
					{#if list === 'loading'}
						<p class="flex items-center gap-2 px-2 py-1.5 text-[12.5px] text-muted-foreground">
							<Loader class="size-3.5 animate-spin" />{t('Loading')}…
						</p>
					{:else if list === 'error'}
						<p class="px-2 py-1.5 text-[12.5px] text-muted-foreground">{t('chat.models.error')}</p>
					{:else if list}
						{#each list.filter((m) => m !== p.defaultModel) as m (m)}
							<Command.Item value="{p.name} {m}" onSelect={() => choose(p.id, m)}>
								<ProviderIcon kind={p.kind} />
								<span class="min-w-0 flex-1 break-all">{m}</span>
								{#if providerId === p.id && model === m}<Check class="size-4 shrink-0" />{/if}
							</Command.Item>
						{/each}
					{/if}
				{/if}
			</Command.Group>
		{/each}
	</Command.List>
	<div class="flex items-center justify-between gap-3 border-t px-3 py-2 text-[12.5px]">
		<span class="text-pretty text-muted-foreground">{t('models.more')}</span>
		<a href={providersLink} class="shrink-0 font-medium underline underline-offset-2">
			{t('Settings')} → {t('AI providers')}
		</a>
	</div>
</Command.Dialog>
