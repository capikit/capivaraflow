<script lang="ts">
	import { Hammer, MoreHorizontal, Pencil, Plus, RotateCw, ScrollText, Square, Trash2 } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { t, relTime } from '#lib/i18n/index.svelte.js';
	import type { ImageBuild, ParamOption } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import StateDot from './StateDot.svelte';
	import ResourceSheet from './ResourceSheet.svelte';
	import BuildLogSheet from './BuildLogSheet.svelte';
	import { act, remove } from './actions.js';
	import { buildState } from './images.js';
	import { imageFromForm, imageSpecs, imageToForm, type Values } from './resources.js';

	// Images capivaraflow builds from a recipe or a Dockerfile. Applications and
	// jobs use them as local/<name>.
	let {
		builds,
		volumes,
		reload
	}: { builds: ImageBuild[]; volumes: ParamOption[]; reload: () => unknown } = $props();

	let form = $state<{ open: boolean; editing?: ImageBuild; values: Values }>({
		open: false,
		values: {}
	});
	let log = $state({ open: false, name: '' });

	function edit(b?: ImageBuild) {
		form = { open: true, editing: b, values: imageToForm(b) };
	}
	async function save(v: Values) {
		const body = imageFromForm(v, form.editing);
		const saved = form.editing
			? await api.put<ImageBuild>(wsPath(`/image-builds/${form.editing.name}`), body)
			: await api.post<ImageBuild>(wsPath('/image-builds'), body);
		await reload();
		if (saved.status === 'building') log = { open: true, name: saved.name };
	}
	function rebuild(b: ImageBuild, noCache = false) {
		act(
			`/image-builds/${b.name}/build${noCache ? '?nocache=1' : ''}`,
			t('Building {name}', { name: `local/${b.name}` }),
			async () => {
				await reload();
				log = { open: true, name: b.name };
			}
		);
	}
</script>

<section class="mb-8">
	<div class="mb-3 flex flex-wrap items-end justify-between gap-3">
		<div class="min-w-0">
			<h2 class="text-sm font-semibold">{t('Built here')}</h2>
			<p class="text-[13px] text-pretty text-muted-foreground">{t('image.builds.body')}</p>
		</div>
		{#if can('edit')}
			<Button size="sm" onclick={() => edit()}>
				<Plus data-icon="inline-start" />{t('New image')}
			</Button>
		{/if}
	</div>
	{#if builds.length}
		<Item.Group class="rounded-xl border bg-card">
			{#each builds as b, i (b.id)}
				{@const st = buildState(b)}
				{#if i > 0}<Item.Separator />{/if}
				<Item.Root class="flex-wrap">
					<Item.Media variant="icon"><Hammer /></Item.Media>
					<Item.Content class="min-w-0 basis-full sm:basis-0">
						<Item.Title class="flex-wrap">
							<span class="font-mono">local/{b.name}</span>
							<StateDot tone={st.tone} label={t(st.label)} />
						</Item.Title>
						<Item.Description class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-xs">
							<span>{b.dockerfile ? 'Dockerfile' : t('Recipe')}</span>
							{#if b.context}<span class="truncate font-mono">
									{b.context.volume}{b.context.path ? '/' + b.context.path : ''}
								</span>{/if}
							{#if b.builtAt}<span>{t('built {when}', { when: relTime(b.builtAt) })}</span>{/if}
							{#if b.steps}<span>
									{t('{steps} steps, {cached} from cache', { steps: b.steps, cached: b.cached ?? 0 })}
								</span>{/if}
						</Item.Description>
					</Item.Content>
					<Item.Actions>
						<Button variant="outline" size="sm" onclick={() => (log = { open: true, name: b.name })}>
							<ScrollText data-icon="inline-start" />{t('Log')}
						</Button>
						{#if can('edit')}
							{#if b.status === 'building'}
								<Button
									variant="outline"
									size="sm"
									onclick={() => act(`/image-builds/${b.name}/stop`, t('Stopping the build'), reload)}
								>
									<Square data-icon="inline-start" />{t('Stop')}
								</Button>
							{:else}
								<Button variant="outline" size="sm" onclick={() => rebuild(b)}>
									<RotateCw data-icon="inline-start" />{t('Build')}
								</Button>
							{/if}
							<DropdownMenu.Root>
								<DropdownMenu.Trigger>
									{#snippet child({ props })}
										<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More')}>
											<MoreHorizontal />
										</Button>
									{/snippet}
								</DropdownMenu.Trigger>
								<DropdownMenu.Content align="end">
									<DropdownMenu.Group>
										<DropdownMenu.Item onclick={() => edit(b)}>
											<Pencil />{t('Edit')}
										</DropdownMenu.Item>
										<DropdownMenu.Item disabled={b.status === 'building'} onclick={() => rebuild(b, true)}>
											<RotateCw />{t('Build without cache')}
										</DropdownMenu.Item>
									</DropdownMenu.Group>
									<DropdownMenu.Separator />
									<DropdownMenu.Item
										variant="destructive"
										onclick={() => remove(`/image-builds/${b.name}`, `local/${b.name}`, reload, t('image.delete.body'))}
									>
										<Trash2 />{t('Delete')}
									</DropdownMenu.Item>
								</DropdownMenu.Content>
							</DropdownMenu.Root>
						{/if}
					</Item.Actions>
				</Item.Root>
			{/each}
		</Item.Group>
	{:else}
		<p class="rounded-xl border border-dashed px-4 py-5 text-[13px] text-muted-foreground">
			{t('image.builds.empty')}
		</p>
	{/if}
</section>

<ResourceSheet
	bind:open={form.open}
	bind:values={form.values}
	title={form.editing ? t('Edit {name}', { name: `local/${form.editing.name}` }) : t('New image')}
	description={t('image.form.body')}
	specs={imageSpecs(volumes, !!form.editing)}
	action={form.editing ? t('Save and build') : t('Create and build')}
	onsave={save}
/>
<BuildLogSheet bind:open={log.open} name={log.name} />
