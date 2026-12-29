<script lang="ts">
	import { providersLink } from '#lib/settings-links.js';
	import { goto } from '$app/navigation';
	import { toast } from 'svelte-sonner';
	import {
		Workflow,
		Database,
		LayoutDashboard,
		Server,
		Sparkles,
		Clock,
		Globe,
		Send,
		ArrowRight,
		ArrowLeft,
		Check,
		Plus,
		Plug,
		Compass,
		MessagesSquare,
		X
	} from '@lucide/svelte';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath, can } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { Workflow as WorkflowT } from '#lib/types.js';
	import { welcome, closeWelcome } from './welcome.svelte.js';
	import { dock } from '#lib/assistant/dock.svelte.js';

	// A short tour of what capivaraflow is: its layers, the assistant, and where to
	// begin. Each step carries its layer's wire colour, as the rail does.
	type Step = { id: string; color: string; title: string; body: string; points?: string[]; note?: string };
	const steps: Step[] = [
		{ id: 'hello', color: 'var(--foreground)', title: 'welcome.hello.title', body: 'welcome.hello.body', note: 'welcome.hello.note' },
		{
			id: 'flow',
			color: 'var(--layer-flow)',
			title: 'welcome.flow.title',
			body: 'welcome.flow.body',
			points: ['welcome.flow.p1', 'welcome.flow.p2', 'welcome.flow.p3']
		},
		{
			id: 'apps',
			color: 'var(--layer-apps)',
			title: 'welcome.apps.title',
			body: 'welcome.apps.body',
			points: ['welcome.apps.p1', 'welcome.apps.p2', 'welcome.apps.p3']
		},
		{ id: 'infra', color: 'var(--layer-infra)', title: 'welcome.infra.title', body: 'welcome.infra.body', note: 'welcome.infra.note' },
		{ id: 'agent', color: 'var(--agent)', title: 'welcome.agent.title', body: 'welcome.agent.body' },
		{
			id: 'dock',
			color: 'var(--agent)',
			title: 'welcome.dock.title',
			body: 'welcome.dock.body',
			points: ['welcome.dock.p1', 'welcome.dock.p2', 'welcome.dock.p3']
		},
		{ id: 'start', color: 'var(--foreground)', title: 'welcome.start.title', body: 'welcome.start.body' }
	];

	const layers = [
		{ layer: 'flow', Icon: Workflow, name: 'Automations', desc: 'nav.flow.d' },
		{ layer: 'data', Icon: Database, name: 'Data', desc: 'nav.data.d' },
		{ layer: 'apps', Icon: LayoutDashboard, name: 'Apps', desc: 'nav.apps.d' },
		{ layer: 'infra', Icon: Server, name: 'Infrastructure', desc: 'nav.infra.d' }
	];

	let at = $state(0);
	let creating = $state(false);
	let nextButton = $state<HTMLElement | null>(null);
	const step = $derived(steps[at]);
	const last = $derived(at === steps.length - 1);
	const firstName = $derived((session.user?.name ?? '').trim().split(/\s+/)[0] ?? '');
	const hasProvider = $derived(session.providers.length > 0);

	$effect(() => {
		// Every opening starts from the beginning.
		if (welcome.open) at = 0;
	});
	// While the step about it shows, the real button in the corner lights up.
	$effect(() => {
		dock.spotlight = welcome.open && step.id === 'dock';
	});

	const next = () => (at = Math.min(steps.length - 1, at + 1));
	const back = () => (at = Math.max(0, at - 1));

	function keys(e: KeyboardEvent) {
		const el = e.target as HTMLElement | null;
		if (el && ['INPUT', 'TEXTAREA', 'BUTTON', 'A'].includes(el.tagName) && e.key === 'Enter') return;
		if (e.key === 'ArrowRight') next();
		else if (e.key === 'ArrowLeft') back();
	}

	function go(href: string) {
		closeWelcome();
		goto(href);
	}

	async function firstAutomation() {
		creating = true;
		try {
			const wf = await api.post<WorkflowT>(wsPath('/workflows'), { name: t('Untitled workflow') });
			closeWelcome();
			goto(`/workflow/${wf.id}`);
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			creating = false;
		}
	}
</script>

{#snippet node(Icon: any, kind: string, name: string, color: string)}
	<div class="w-full rounded-md border bg-card px-2.5 py-2 shadow-xs" style:border-top="2px solid {color}">
		<div class="flex items-center gap-1.5 text-[10px] text-muted-foreground"><Icon class="size-3" />{t(kind)}</div>
		<div class="mt-0.5 truncate text-xs font-medium">{t(name)}</div>
	</div>
{/snippet}

{#snippet wire(color: string)}
	<div class="mx-auto h-4 w-px" style:background={color}></div>
{/snippet}

{#snippet picture()}
	{#if step.id === 'hello'}
		<ul class="grid w-full gap-2">
			{#each layers as { layer, Icon, name, desc } (layer)}
				<li class="relative flex items-start gap-2.5 overflow-hidden rounded-md border bg-card py-2 pr-3 pl-4">
					<span class="absolute inset-y-0 left-0 w-[3px]" style:background="var(--layer-{layer})"></span>
					<Icon class="mt-0.5 size-4 shrink-0" style="color: var(--layer-{layer})" />
					<span class="min-w-0">
						<span class="block text-xs font-medium">{t(name)}</span>
						<span class="block text-[11px] leading-snug text-muted-foreground">{t(desc)}</span>
					</span>
				</li>
			{/each}
		</ul>
	{:else if step.id === 'flow'}
		<div class="mx-auto w-full max-w-52">
			{@render node(Clock, 'welcome.pic.trigger', 'welcome.pic.morning', 'var(--layer-flow)')}
			{@render wire('var(--layer-flow)')}
			{@render node(Globe, 'welcome.pic.step', 'welcome.pic.sales', 'var(--layer-flow)')}
			{@render wire('var(--layer-flow)')}
			{@render node(Send, 'welcome.pic.step', 'welcome.pic.tell', 'var(--layer-flow)')}
		</div>
	{:else if step.id === 'apps'}
		<div class="grid w-full gap-2">
			<div class="rounded-md border bg-card" style:border-top="2px solid var(--layer-data)">
				<div class="flex items-center gap-1.5 border-b px-2.5 py-1.5 text-[10px] text-muted-foreground">
					<Database class="size-3" />{t('welcome.pic.table')}
				</div>
				{#each [['welcome.pic.row1', '1.240'], ['welcome.pic.row2', '980'], ['welcome.pic.row3', '1.515']] as [day, v] (day)}
					<div class="flex justify-between border-b px-2.5 py-1 text-[11px] last:border-0">
						<span>{t(day)}</span><span class="tabular-nums">{v}</span>
					</div>
				{/each}
			</div>
			{@render wire('var(--layer-apps)')}
			<div class="rounded-md border bg-card p-2.5" style:border-top="2px solid var(--layer-apps)">
				<div class="flex items-center gap-1.5 text-[10px] text-muted-foreground"><LayoutDashboard class="size-3" />{t('welcome.pic.app')}</div>
				<div class="mt-2 flex items-end justify-between gap-3">
					<div>
						<div class="text-[10px] text-muted-foreground">{t('welcome.pic.week')}</div>
						<div class="font-display text-xl leading-none font-semibold tabular-nums">3.735</div>
					</div>
					<div class="flex h-9 items-end gap-1" aria-hidden="true">
						{#each [62, 49, 76] as h (h)}
							<span class="w-3 rounded-t-sm" style:height="{h}%" style:background="var(--layer-apps)"></span>
						{/each}
					</div>
				</div>
			</div>
		</div>
	{:else if step.id === 'infra'}
		<div class="mx-auto w-full max-w-52">
			{@render node(Globe, 'welcome.pic.route', 'welcome.pic.address', 'var(--layer-infra)')}
			{@render wire('var(--layer-infra)')}
			{@render node(Server, 'welcome.pic.application', 'welcome.pic.site', 'var(--layer-infra)')}
			<div class="mt-2 grid grid-cols-2 gap-2">
				{@render node(Clock, 'welcome.pic.job', 'welcome.pic.backup', 'var(--layer-infra)')}
				{@render node(Database, 'welcome.pic.volume', 'welcome.pic.files', 'var(--layer-infra)')}
			</div>
		</div>
	{:else if step.id === 'agent'}
		<div class="grid w-full gap-2 text-xs">
			<p class="ml-6 rounded-lg rounded-br-sm bg-primary px-3 py-2 text-primary-foreground">{t('welcome.pic.ask')}</p>
			<div class="mr-6 rounded-lg rounded-bl-sm border bg-card px-3 py-2">
				<div class="mb-1 flex items-center gap-1.5 text-[10px] text-agent-foreground"><Sparkles class="size-3" />{t('Assistant')}</div>
				<ul class="grid gap-1">
					{#each ['welcome.pic.did1', 'welcome.pic.did2', 'welcome.pic.did3'] as d (d)}
						<li class="flex items-start gap-1.5"><Check class="mt-0.5 size-3 shrink-0 text-agent" />{t(d)}</li>
					{/each}
				</ul>
			</div>
		</div>
	{:else if step.id === 'dock'}
		<!-- A screen with the assistant's panel open over it. -->
		<div class="relative h-56 w-full overflow-hidden rounded-md border bg-card">
			<div class="flex h-6 items-center gap-1 border-b px-2">
				{#each [0, 1, 2] as i (i)}<span class="size-1.5 rounded-full bg-border"></span>{/each}
			</div>
			<div class="grid gap-1.5 p-2.5" aria-hidden="true">
				<div class="h-2 w-2/3 rounded-sm bg-muted"></div>
				<div class="h-2 w-1/2 rounded-sm bg-muted"></div>
				<div class="mt-1 grid grid-cols-3 gap-1.5">
					{#each [0, 1, 2] as i (i)}<div class="h-8 rounded-sm bg-muted/70"></div>{/each}
				</div>
			</div>
			<!-- the panel it opens, over the screen, with the rooms a switch away -->
			<div class="absolute inset-y-0 right-0 grid w-44 grid-rows-[auto_1fr] border-l bg-popover shadow-xl">
				<div class="flex items-center gap-1 border-b p-1.5 text-[10px]">
					<span class="flex items-center gap-1 rounded-sm bg-accent px-1.5 py-1 font-medium"
						><Sparkles class="size-3 text-agent" />{t('Assistant')}</span
					>
					<span class="flex items-center gap-1 px-1.5 py-1 text-muted-foreground"
						><MessagesSquare class="size-3" />{t('Rooms')}</span
					>
					<X class="ml-auto size-3 text-muted-foreground" />
				</div>
				<div class="grid content-start gap-1.5 p-2" aria-hidden="true">
					<div class="ml-auto h-4 w-3/4 rounded-md bg-primary/70"></div>
					<div class="h-2 w-full rounded-sm bg-muted"></div>
					<div class="h-2 w-5/6 rounded-sm bg-muted"></div>
				</div>
			</div>
		</div>
	{:else}
		<div class="grid w-full place-items-center gap-3 text-center">
			<span class="grid size-12 place-items-center rounded-full border bg-card"><Compass class="size-5" /></span>
			<p class="max-w-48 text-xs text-muted-foreground">{t('welcome.start.again')}</p>
		</div>
	{/if}
{/snippet}

<svelte:window onkeydown={welcome.open ? keys : undefined} />

<Dialog.Root bind:open={() => welcome.open, (v) => (v ? (welcome.open = true) : closeWelcome())}>
	<Dialog.Content
		class="flex max-h-[calc(100dvh-2rem)] flex-col gap-0 overflow-hidden p-0 sm:max-w-3xl"
		onOpenAutoFocus={(e) => {
			// Start on "Next", not on "Skip".
			e.preventDefault();
			nextButton?.focus();
		}}
	>
		<div class="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)] overflow-x-hidden overflow-y-auto md:grid-cols-[17rem_minmax(0,1fr)]">
			<!-- What the step is about, drawn with the product's own pieces. -->
			<div class="flex min-w-0 items-center border-b bg-muted/40 p-5 pr-12 md:border-r md:border-b-0 md:p-6" aria-hidden="true">
				{#key step.id}
					<div class="w-full motion-safe:animate-in motion-safe:duration-300 motion-safe:fade-in-0">{@render picture()}</div>
				{/key}
			</div>
			<div class="flex min-w-0 flex-col p-5 md:min-h-[26rem] md:p-7">
				<p class="mb-3 flex items-center gap-2 text-xs text-muted-foreground">
					<span class="size-2 rounded-full" style:background={step.color}></span>
					{t('welcome.count', { n: at + 1, total: steps.length })}
				</p>
				<Dialog.Title class="font-display text-2xl leading-tight font-semibold tracking-tight text-balance">
					{t(step.title, { name: firstName })}
				</Dialog.Title>
				<Dialog.Description class="mt-3 max-w-prose text-sm leading-relaxed text-foreground/80">
					{t(step.body)}
				</Dialog.Description>
				{#if step.points}
					<ul class="mt-4 grid gap-1.5 text-sm">
						{#each step.points as p (p)}
							<li class="flex items-start gap-2">
								<span class="mt-2 h-px w-3 shrink-0" style:background={step.color}></span>{t(p)}
							</li>
						{/each}
					</ul>
				{/if}
				{#if step.id === 'agent'}
					<p class="mt-4 flex items-start gap-2 rounded-md border px-3 py-2 text-sm">
						{#if hasProvider}
							<Check class="mt-0.5 size-4 shrink-0 text-agent" />{t('welcome.agent.ready')}
						{:else}
							<Plug class="mt-0.5 size-4 shrink-0 text-muted-foreground" />
							<span>
								{t(can('workspace') ? 'welcome.agent.missing' : 'welcome.agent.missing.member')}
							</span>
						{/if}
					</p>
				{/if}
				{#if step.note}<p class="mt-4 text-sm text-muted-foreground">{t(step.note)}</p>{/if}
				{#if last}
					<div class="mt-5 grid gap-2">
						{#if !hasProvider && can('workspace')}
							<Button class="justify-start" onclick={() => go(providersLink)}>
								<Plug data-icon="inline-start" />{t('Connect an AI provider')}
							</Button>
						{/if}
						{#if can('edit')}
							<Button
								class="justify-start"
								variant={!hasProvider && can('workspace') ? 'outline' : 'default'}
								disabled={creating}
								onclick={firstAutomation}
							>
								<Plus data-icon="inline-start" />{t('Create my first automation')}
							</Button>
						{/if}
						<Button class="justify-start" variant="outline" onclick={closeWelcome}>
							<Compass data-icon="inline-start" />{t('Look around first')}
						</Button>
					</div>
				{/if}
			</div>
		</div>
		<!-- The wire: one station per step, filled up to here. -->
		<div class="flex min-w-0 shrink-0 items-center gap-2 border-t px-3 py-3 sm:gap-3 md:px-6">
			{#if !last}
				<Button variant="ghost" size="sm" class="shrink-0 px-2 text-muted-foreground" onclick={closeWelcome}>
					<span class="sm:hidden">{t('Skip')}</span><span class="max-sm:hidden">{t('Skip the tour')}</span>
				</Button>
			{/if}
			<ol class="mx-auto flex min-w-0 items-center" aria-label={t('Steps of the tour')}>
				{#each steps as s, i (s.id)}
					{#if i > 0}
						<li aria-hidden="true" class="h-px w-1.5 transition-colors duration-300 sm:w-6" style:background={i <= at ? s.color : 'var(--border)'}></li>
					{/if}
					<li>
						<button
							type="button"
							class="grid size-5 place-items-center rounded-full pointer-coarse:h-10 outline-none focus-visible:ring-2 focus-visible:ring-ring"
							aria-label={t(s.title, { name: firstName })}
							aria-current={i === at ? 'step' : undefined}
							onclick={() => (at = i)}
						>
							<span
								class="rounded-full transition-all duration-300 motion-reduce:transition-none {i === at ? 'size-3' : 'size-2'}"
								style:background={i <= at ? s.color : 'var(--border)'}
							></span>
						</button>
					</li>
				{/each}
			</ol>
			<div class="flex shrink-0 gap-2">
				{#if at > 0}
					<Button variant="outline" size="sm" aria-label={t('Back')} onclick={back}>
						<ArrowLeft /><span class="max-sm:hidden">{t('Back')}</span>
					</Button>
				{/if}
				{#if !last}
					<Button size="sm" bind:ref={nextButton} onclick={next}>{t('Next')}<ArrowRight data-icon="inline-end" /></Button>
				{/if}
			</div>
		</div>
	</Dialog.Content>
</Dialog.Root>
