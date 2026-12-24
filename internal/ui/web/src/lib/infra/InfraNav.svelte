<script lang="ts">
	import { goto } from '$app/navigation';
	import { cn } from '#lib/utils.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Select from '#lib/components/ui/select/index.js';
	import { LayoutDashboard } from '@lucide/svelte';
	import { OVERVIEW, grouped, iconOf } from './sections.js';

	// The menu of the Infrastructure page: a column of grouped links on a
	// wide screen, one grouped list to pick from on a phone.
	let { kinds, current }: { kinds: string[]; current: string } = $props();

	const groups = $derived(grouped(kinds));
	const label = (k: string) =>
		k === OVERVIEW ? t('infra.overview') : k === 'containers' ? t('infra.running') : t(`kind.${k}.plural`);
	const href = (k: string) => (k === OVERVIEW ? '/infra' : `/infra/${k}`);
	const icon = (k: string) => (k === OVERVIEW ? LayoutDashboard : iconOf(k));
	const CurrentIcon = $derived(icon(current));
	const item = (k: string) =>
		cn(
			'flex items-center gap-2.5 rounded-md px-2.5 py-1.5 text-sm transition-colors',
			k === current
				? 'bg-muted font-medium text-foreground'
				: 'text-muted-foreground hover:bg-muted/60 hover:text-foreground'
		);
</script>

<nav class="hidden md:block" aria-label={t('Infrastructure')}>
	<div class="sticky top-4 flex flex-col gap-5">
		<a href={href(OVERVIEW)} aria-current={current === OVERVIEW ? 'page' : undefined} class={item(OVERVIEW)}>
			<LayoutDashboard class="size-4 shrink-0" />
			{label(OVERVIEW)}
		</a>
		{#each groups as g (g.key)}
			<div>
				<p class="mb-1.5 px-2.5 text-xs font-medium text-muted-foreground">{t(g.label)}</p>
				<ul class="flex flex-col gap-0.5">
					{#each g.items as k (k)}
						{@const Icon = iconOf(k)}
						<li>
							<a
								href={href(k)}
								aria-current={k === current ? 'page' : undefined}
								data-kind={k}
								class={item(k)}
							>
								<Icon class="size-4 shrink-0" />
								{label(k)}
							</a>
						</li>
					{/each}
				</ul>
			</div>
		{/each}
	</div>
</nav>

<div class="md:hidden">
	<Select.Root type="single" value={current} onValueChange={(v) => v && goto(href(v))}>
		<Select.Trigger class="w-full" aria-label={t('infra.pick')}>
			<span class="flex items-center gap-2">
				<CurrentIcon class="size-4" />
				{label(current)}
			</span>
		</Select.Trigger>
		<Select.Content>
			<Select.Item value={OVERVIEW} label={label(OVERVIEW)}>
				<LayoutDashboard class="size-4" />
				{label(OVERVIEW)}
			</Select.Item>
			{#each groups as g (g.key)}
				<Select.Group>
					<Select.GroupHeading>{t(g.label)}</Select.GroupHeading>
					{#each g.items as k (k)}
						{@const Icon = iconOf(k)}
						<Select.Item value={k} label={label(k)}>
							<Icon class="size-4" />
							{label(k)}
						</Select.Item>
					{/each}
				</Select.Group>
			{/each}
		</Select.Content>
	</Select.Root>
</div>
