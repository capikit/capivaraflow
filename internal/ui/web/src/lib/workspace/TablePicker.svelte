<script lang="ts">
	import Tip from '#lib/components/Tip.svelte';
	import { onMount } from 'svelte';
	import { ExternalLink } from '@lucide/svelte';
	import { buttonVariants } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { api } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { DataTable } from '#lib/types.js';

	// Chooses a table of the workspace's data. A new name is allowed: steps
	// that write rows create the table on their first run.
	let {
		id,
		value,
		readonly = false,
		onchange
	}: { id?: string; value: string; readonly?: boolean; onchange: (v: string) => void } = $props();

	let tables = $state<DataTable[]>([]);
	onMount(async () => {
		tables = await api.get<DataTable[]>(wsPath('/tables')).catch(() => []);
	});
	const known = $derived(tables.some((x) => x.name === value));
	const listId = $derived(`${id ?? 'table'}-list`);
</script>

<div class="grid gap-1.5">
	<div class="flex items-center gap-1.5">
		<Input
			{id}
			class="min-w-0 flex-1 font-mono"
			list={listId}
			disabled={readonly}
			{value}
			placeholder={t('table.example')}
			autocomplete="off"
			spellcheck="false"
			onchange={(e) => onchange(e.currentTarget.value.trim())}
		/>
		<datalist id={listId}>
			{#each tables as x (x.name)}<option value={x.name}>
					{t('{n} rows', { n: x.rows })}
				</option>{/each}
		</datalist>
		{#if known}
			<Tip text={t('Open')}>
				{#snippet trigger(tip)}<a
						href="/data?table={encodeURIComponent(value)}"
						target="_blank"
						rel="noopener"
						class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
						{...tip}
						aria-label="{t('Open')} {value}"
					>
						<ExternalLink />
					</a>{/snippet}
			</Tip>
		{/if}
	</div>
	{#if value && !known}<p class="text-xs text-muted-foreground">{t('table.willCreate')}</p>{/if}
</div>
