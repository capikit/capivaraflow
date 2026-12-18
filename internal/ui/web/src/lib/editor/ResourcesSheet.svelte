<script lang="ts">
	import { AppWindow, ChevronRight, Database, Server } from '@lucide/svelte';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';

	// What a workflow is tied to: the tables and infrastructure its steps
	// use, the apps that call it and what its assistant created, each a link
	// to where it lives (GET .../workflows/{id}/resources).

	type Linked = {
		kind: string;
		name: string;
		id?: string;
		exists: boolean;
		state?: string;
		rows?: number;
		via: string[];
		steps?: string[];
	};
	type Resources = { tables: Linked[]; apps: Linked[]; infra: Linked[] };

	let { open = $bindable(false), workflowId }: { open?: boolean; workflowId: string } = $props();
	let res = $state<Resources | null>(null);
	let failed = $state(false);

	// Read again at each opening: the assistant may have added something.
	$effect(() => {
		if (!open) return;
		failed = false;
		api
			.get<Resources>(wsPath(`/workflows/${workflowId}/resources`))
			.then((r) => (res = r))
			.catch(() => (failed = true));
	});

	const infraTab: Record<string, string> = {
		application: 'services',
		route: 'routes',
		job: 'jobs',
		image: 'images'
	};
	function href(it: Linked): string {
		if (it.kind === 'table') return `/data?table=${encodeURIComponent(it.name)}`;
		if (it.kind === 'app') return `/apps/${it.id}/edit`;
		return `/infra?tab=${infraTab[it.kind] ?? 'services'}`;
	}
	function detail(it: Linked): string {
		const parts: string[] = [];
		if (it.kind !== 'table' && it.kind !== 'app') parts.push(t('res.kind.' + it.kind));
		if (it.rows !== undefined) parts.push(t('res.rows', { n: it.rows }));
		else if (it.state) parts.push(it.state);
		return parts.join(' · ');
	}
	const groups = $derived(
		res
			? [
					{ key: 'tables', title: t('Data'), icon: Database, items: res.tables },
					{ key: 'apps', title: t('Apps'), icon: AppWindow, items: res.apps },
					{ key: 'infra', title: t('Infrastructure'), icon: Server, items: res.infra }
				].filter((g) => g.items.length)
			: []
	);
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex flex-col gap-0 data-[side=right]:w-full sm:max-w-md">
		<Sheet.Header class="border-b">
			<Sheet.Title>{t('Resources')}</Sheet.Title>
			<Sheet.Description>{t('res.body')}</Sheet.Description>
		</Sheet.Header>
		<div class="min-h-0 flex-1 overflow-y-auto p-4">
			{#if failed}
				<p class="text-sm text-destructive">{t('error.generic')}</p>
			{:else if !res}
				<div class="grid gap-2"><Skeleton class="h-14" /><Skeleton class="h-14" /></div>
			{:else if !groups.length}
				<Empty.Root>
					<Empty.Header>
						<Empty.Media variant="icon"><Database /></Empty.Media>
						<Empty.Title>{t('res.empty')}</Empty.Title>
						<Empty.Description>{t('res.empty.d')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<div class="grid gap-5">
					{#each groups as g (g.key)}
						<section aria-label={g.title}>
							<h3 class="mb-2 flex items-center gap-2 text-sm font-medium">
								<g.icon class="size-4 text-muted-foreground" />{g.title}
								<span class="text-muted-foreground tabular-nums">{g.items.length}</span>
							</h3>
							<ul class="grid gap-2">
								{#each g.items as it (it.kind + it.name)}
									<li>
										<a
											href={href(it)}
											class="group flex min-h-12 items-center gap-3 rounded-lg border px-3 py-2.5 transition-colors hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
										>
											<span class="min-w-0 flex-1">
												<span class="flex flex-wrap items-center gap-x-2 gap-y-1">
													<span class="truncate font-medium">{it.name}</span>
													{#if !it.exists}
														<Badge variant="destructive">{t('res.missing')}</Badge>
													{/if}
												</span>
												{#if detail(it)}
													<span class="block text-xs text-muted-foreground">{detail(it)}</span>
												{/if}
												<span class="mt-0.5 block text-xs text-muted-foreground">
													{#each it.via as v, i (v)}{#if i}{' · '}{/if}{v === 'steps'
															? t('res.via.steps', { steps: (it.steps ?? []).join(', ') })
															: t('res.via.' + v)}{/each}
												</span>
											</span>
											<ChevronRight
												class="size-4 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5"
											/>
										</a>
									</li>
								{/each}
							</ul>
						</section>
					{/each}
				</div>
			{/if}
		</div>
	</Sheet.Content>
</Sheet.Root>
