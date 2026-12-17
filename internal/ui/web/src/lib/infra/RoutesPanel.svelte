<script lang="ts">
	import {
		FolderInput,
		ExternalLink,
		Lock,
		LockOpen,
		MoreHorizontal,
		Pencil,
		Plus,
		Route as RouteIcon,
		Trash2,
		TriangleAlert
	} from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can, ws } from '#lib/session.svelte.js';
	import { i18n, relTime, t } from '#lib/i18n/index.svelte.js';
	import type { CertStatus, ParamOption, Route } from '#lib/types.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as ContextMenu from '#lib/components/ui/context-menu/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import ResourceSheet from './ResourceSheet.svelte';
	import MoveDialog from '#lib/workspace/MoveDialog.svelte';
	import ProjectHeading from '#lib/workspace/ProjectHeading.svelte';
	import { byProject, newProjectId } from '#lib/workspace/scope.svelte.js';
	import { remove } from './actions.js';
	import { routeFromForm, routeSpecs, routeToForm, type Values } from './resources.js';

	// Routes: which domain and path reach which application or app.
	let {
		routes,
		projects,
		services,
		apps,
		reload
	}: {
		routes: Route[] | null;
		projects: ParamOption[];
		services: ParamOption[];
		apps: ParamOption[];
		reload: () => unknown;
	} = $props();

	let form = $state<{ open: boolean; editing?: Route; values: Values }>({
		open: false,
		values: {}
	});
	function edit(r?: Route) {
		form = { open: true, editing: r, values: routeToForm(r, newProjectId()) };
	}
	// The routes of the project chosen for the panel, by project.
	const groups = $derived(byProject(routes ?? [], (x) => x.projectId));
	let moving = $state<Route | null>(null);
	let moveOpen = $state(false);
	async function save(v: Values) {
		const body = routeFromForm(v, form.editing);
		if (form.editing) await api.put(wsPath(`/routes/${form.editing.id}`), body);
		else await api.post(wsPath('/routes'), body);
		await reload();
	}
	const address = (r: Route) =>
		`${r.tlsStatus?.state === 'issued' || r.tlsStatus?.state === 'manual' ? 'https:' : location.protocol}//${r.host}` +
		(r.path === '/' ? '/' : r.path);
	// The route's HTTPS certificate: a short label and the detail for the tooltip.
	const tlsLabel: Record<CertStatus['state'], string> = {
		off: 'HTTP only',
		manual: "capivaraflow's certificate",
		disabled: 'Automatic HTTPS is off',
		pending: 'Certificate pending',
		issued: 'Certificate issued',
		error: 'Certificate error'
	};
	function tlsDetail(s: CertStatus): string {
		if (s.error) {
			const retry = s.nextTry ? ' ' + t('Next try {when}.', { when: relTime(s.nextTry) }) : '';
			return s.error + retry;
		}
		if (s.notAfter) {
			const by = s.issuer ? t('Issued by {issuer}.', { issuer: s.issuer }) + ' ' : '';
			return by + t('Expires {when}.', { when: new Date(s.notAfter).toLocaleDateString(i18n.locale) });
		}
		return t(`route.tls.${s.state}`);
	}
	const target = (r: Route) =>
		r.panel
			? t("capivaraflow's panel")
			: r.app
			? t('App {name}', { name: apps.find((a) => a.value === r.app)?.label ?? r.app })
			: `${r.service} : ${r.port}`;
</script>

{#if can('edit') && routes?.length}
	<div class="mb-4 flex justify-end">
		<Button size="sm" onclick={() => edit()}>
			<Plus data-icon="inline-start" />{t('New route')}
		</Button>
	</div>
{/if}

{#if routes === null}
	<Skeleton class="h-40 rounded-xl" />
{:else if !routes.length}
	<Empty.Root class="border border-dashed">
		<Empty.Header>
			<Empty.Media variant="icon"><RouteIcon /></Empty.Media>
			<Empty.Title>{t('infra.routes.empty.title')}</Empty.Title>
			<Empty.Description>{t('infra.routes.empty.body')}</Empty.Description>
		</Empty.Header>
		{#if can('edit')}
			<Empty.Content>
				<Button size="sm" onclick={() => edit()}>
					<Plus data-icon="inline-start" />{t('New route')}
				</Button>
			</Empty.Content>
		{/if}
	</Empty.Root>
{:else}
	{#each groups as g, gi (g.key)}
	<ProjectHeading group={g} first={gi === 0} />
	{#if g.items.length}
	<Item.Group class="rounded-xl border bg-card">
		{#each g.items as r, i (r.id)}
			{#if i > 0}<Item.Separator />{/if}
			{#snippet menu(Menu: typeof DropdownMenu | typeof ContextMenu)}
								<Menu.Item onclick={() => edit(r)}><Pencil />{t('Edit')}</Menu.Item>
								<Menu.Item onclick={() => ((moving = r), (moveOpen = true))}><FolderInput />{t('Move to…')}</Menu.Item>
								<Menu.Separator />
								<Menu.Item
									variant="destructive"
									onclick={() => remove(`/routes/${r.id}`, r.name, reload)}
								>
									<Trash2 />{t('Delete')}
								</Menu.Item>
			{/snippet}
			<ContextMenu.Root><ContextMenu.Trigger>{#snippet child({ props })}
			<Item.Root {...props}>
				<Item.Content class="min-w-0">
					<Item.Title>{r.name}</Item.Title>
					<Item.Description class="flex flex-wrap items-center gap-x-2 font-mono text-xs">
						<span class="truncate">{r.host}{r.path === '/' ? '' : r.path}</span>
						<span aria-hidden="true">→</span>
						<span class="truncate">{target(r)}</span>
						{#if r.tlsStatus}
							{@const s = r.tlsStatus}
							<Tip text={tlsDetail(s)}>
								{#snippet trigger(tip)}
									<Badge
										{...tip}
										variant={s.state === 'error'
											? 'destructive'
											: s.state === 'issued' || s.state === 'manual'
												? 'secondary'
												: 'outline'}
										class="font-sans text-[10px]"
									>
										{#if s.state === 'issued' || s.state === 'manual'}
											<Lock data-icon="inline-start" />
										{:else if s.state === 'error'}
											<TriangleAlert data-icon="inline-start" />
										{:else if s.state === 'off' || s.state === 'disabled'}
											<LockOpen data-icon="inline-start" />
										{/if}
										{t(tlsLabel[s.state])}
									</Badge>
								{/snippet}
							</Tip>
						{/if}
					</Item.Description>
				</Item.Content>
				<Item.Actions>
					<Tip text={t('Open')}>
						{#snippet trigger(tip)}
							<a
								{...tip}
								class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
								href={address(r)}
								target="_blank"
								rel="noopener"
								aria-label={t('Open')}
							>
								<ExternalLink />
							</a>
						{/snippet}
					</Tip>
					{#if can('edit')}
						<DropdownMenu.Root>
							<DropdownMenu.Trigger>
								{#snippet child({ props })}
									<Button {...props} variant="ghost" size="icon-sm" aria-label={t('More')}>
										<MoreHorizontal />
									</Button>
								{/snippet}
							</DropdownMenu.Trigger>
							<DropdownMenu.Content align="end">{@render menu(DropdownMenu)}</DropdownMenu.Content>
						</DropdownMenu.Root>
					{/if}
				</Item.Actions>
			</Item.Root>
			{/snippet}</ContextMenu.Trigger>
			{#if can('edit')}<ContextMenu.Content>{@render menu(ContextMenu)}</ContextMenu.Content>{/if}
			</ContextMenu.Root>
		{/each}
	</Item.Group>
	{/if}
	{/each}
	<p class="mt-3 text-xs text-pretty text-muted-foreground">{t('infra.routes.note')}</p>
{/if}

<ResourceSheet
	bind:open={form.open}
	bind:values={form.values}
	title={form.editing ? t('Edit {name}', { name: form.editing.name }) : t('New route')}
	description={t('infra.route.form.body')}
	specs={routeSpecs(projects, services, apps, !!form.editing, !!ws()?.system)}
	action={form.editing ? t('Save') : t('Create')}
	onsave={save}
/>

<MoveDialog bind:open={moveOpen} item={moving} path={moving ? `/routes/${moving.id}` : ''} projectOnly onmoved={reload} />
