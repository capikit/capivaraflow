<script lang="ts">
	import { Plus, X } from '@lucide/svelte';
	import { stringify } from 'yaml';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import OptionSelect from '#lib/components/OptionSelect.svelte';
	import { matching, rowsOf, targetsOf, toOf, type PathRow } from './target.js';
	import type { Choices } from './templates.js';

	// What a domain leads to, picked from the workspace's containers and
	// apps: one for everything, or one for each path.
	let { value, id, choices, onchange }: { value: unknown; id: string; choices: Choices; onchange: (v: unknown) => void } = $props();

	let rows = $state<PathRow[]>([]);
	let onlyFile = $state(false);
	let seen: unknown = Symbol();
	$effect(() => {
		if (value === seen) return;
		seen = value;
		const r = rowsOf(value);
		onlyFile = r === null;
		rows = r ?? [];
	});

	const targets = $derived(targetsOf(choices.containers.map((c) => c.name), choices.apps.map((a) => a.slug)));
	const appName = (slug: string) => choices.apps.find((a) => a.slug === slug)?.name ?? slug;
	const options = $derived([
		{ value: '', label: t('infra.to.none') },
		// The panel takes all of its domain, not a path of it.
		...(choices.panel && rows.length < 2 ? [{ value: 'panel', label: t('infra.to.panel') }] : []),
		...targets.map((o) => ({
			value: o.value,
			label: o.kind === 'app' ? appName(o.name) : o.name,
			group: o.kind === 'app' ? t('Apps') : t('kind.container.plural')
		}))
	]);
	// What it leads to now stays a choice, even when it is gone or is not
	// one of these (a service, capivaraflow's own pages).
	const withCurrent = (to: string) =>
		!to || options.some((o) => o.value === matching(to, targets)) ? options : [...options, { value: to, label: to, group: t('infra.group.other') }];

	function set(next: PathRow[]) {
		rows = next;
		seen = toOf(next);
		onchange(seen);
	}
</script>

{#if onlyFile}
	<pre class="rounded-md border bg-muted/30 p-3 font-mono text-xs whitespace-pre-wrap">{stringify(value)}</pre>
	<p class="text-xs text-muted-foreground">{t('infra.to.file')}</p>
{:else}
	<div class="flex flex-col gap-2">
		{#each rows as r, i (i)}
			<div class={['grid items-center gap-2', rows.length > 1 && 'grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]']}>
				{#if rows.length > 1}
					<Input
						class="font-mono text-xs"
						aria-label={t('infra.to.path', { n: i + 1 })}
						placeholder="/api"
						value={r.path}
						oninput={(e) => set(rows.map((x, j) => (j === i ? { ...x, path: (e.currentTarget as HTMLInputElement).value } : x)))}
					/>
				{/if}
				<OptionSelect
					id={i === 0 ? id : undefined}
					aria-label={rows.length > 1 ? t('infra.to.target', { n: i + 1 }) : undefined}
					value={matching(r.to, targets)}
					options={withCurrent(r.to)}
					onValueChange={(v) => set(rows.map((x, j) => (j === i ? { ...x, to: v } : x)))}
				/>
				{#if rows.length > 1}
					<Button variant="ghost" size="icon-sm" aria-label={t('Remove')} onclick={() => set(rows.length === 2 ? [{ path: '/', to: rows[1 - i].to }] : rows.filter((_, j) => j !== i))}>
						<X />
					</Button>
				{/if}
			</div>
		{/each}
		<Button variant="outline" size="sm" class="self-start" onclick={() => (rows = [...rows, { path: '', to: '' }])}>
			<Plus />{t('infra.to.add')}
		</Button>
	</div>
{/if}
