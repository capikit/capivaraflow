<script lang="ts">
	import { onMount } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { Gauge } from '@lucide/svelte';
	import { api, ApiError } from '#lib/api.js';
	import { session, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import * as Popover from '#lib/components/ui/popover/index.js';

	// The workspace's quota (like a Kubernetes ResourceQuota): what its
	// applications and running jobs may use in all. Members see it when one
	// is set; instance administrators set it here.
	type Amounts = { cpus?: number; memoryMb?: number; replicas?: number };
	type View = { quota: Amounts; used: Amounts; unlimited?: string[] };

	let { refresh = 0 }: { refresh?: number } = $props();
	let v = $state<View | null>(null);
	let open = $state(false);
	// Number inputs bind numbers, or null/'' when empty.
	let form = $state<{ cpus: number | string | null; memoryMb: number | string | null; replicas: number | string | null }>({ cpus: '', memoryMb: '', replicas: '' });
	let saving = $state(false);
	const admin = $derived(!!session.user?.isAdmin);
	const set = $derived(!!v && !!(v.quota.cpus || v.quota.memoryMb || v.quota.replicas));

	async function load() {
		v = await api.get<View>(wsPath('/quota')).catch(() => null);
	}
	onMount(load);
	// The page reloads its lists every few seconds; the quota follows.
	$effect(() => {
		if (refresh) load();
	});

	function edit() {
		const q = v?.quota ?? {};
		form = { cpus: q.cpus || '', memoryMb: q.memoryMb || '', replicas: q.replicas || '' };
	}
	async function save(clear = false) {
		saving = true;
		try {
			const num = (s: number | string | null) => (s === null || String(s).trim() === '' ? 0 : Number(s) || 0);
			const body = clear ? {} : { cpus: num(form.cpus), memoryMb: Math.round(num(form.memoryMb)), replicas: Math.round(num(form.replicas)) };
			v = await api.put<View>(wsPath('/quota'), body);
			open = false;
			toast.success(t(clear ? 'quota.removed' : 'quota.saved'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			saving = false;
		}
	}

	const rows = $derived(
		v
			? [
					{ key: 'cpus', label: t('CPUs'), used: v.used.cpus ?? 0, cap: v.quota.cpus ?? 0, unit: '' },
					{ key: 'memoryMb', label: t('Memory'), used: v.used.memoryMb ?? 0, cap: v.quota.memoryMb ?? 0, unit: ' MB' },
					{ key: 'replicas', label: t('Replicas'), used: v.used.replicas ?? 0, cap: v.quota.replicas ?? 0, unit: '' }
				].filter((r) => r.cap > 0)
			: []
	);
	const fmt = (n: number) => (Number.isInteger(n) ? String(n) : n.toFixed(2).replace(/\.?0+$/, ''));
</script>

{#if v && (set || admin)}
	<section class="mt-6 flex flex-wrap items-center gap-x-6 gap-y-3 rounded-xl border bg-card px-4 py-3" aria-label={t('quota.title')}>
		<div class="flex items-center gap-2 text-sm font-medium">
			<Gauge class="size-4 text-muted-foreground" />{t('quota.title')}
		</div>
		{#if set}
			{#each rows as r (r.key)}
				{@const share = Math.min(1, r.used / r.cap)}
				<div class="min-w-32 flex-1">
					<div class="flex justify-between gap-2 text-xs">
						<span class="text-muted-foreground">{r.label}</span>
						<span class="whitespace-nowrap tabular-nums {r.used > r.cap ? 'font-medium text-destructive' : ''}">
							{t('quota.of', { used: fmt(r.used) + r.unit, cap: fmt(r.cap) + r.unit })}
						</span>
					</div>
					<div class="mt-1.5 h-1.5 rounded-full bg-muted">
						<div
							class="h-1.5 rounded-full {r.used > r.cap ? 'bg-destructive' : share >= 0.85 ? 'bg-warning' : 'bg-primary'}"
							style="width: {Math.max(share * 100, r.used ? 2 : 0)}%"
						></div>
					</div>
				</div>
			{/each}
		{:else}
			<p class="text-[13px] max-sm:order-last max-sm:basis-full sm:flex-1 text-muted-foreground">{t('quota.none')}</p>
		{/if}
		{#if admin}
			<Popover.Root bind:open onOpenChange={(o) => o && edit()}>
				<Popover.Trigger>
					{#snippet child({ props })}
						<Button {...props} variant="ghost" size="sm" class="ml-auto">{t(set ? 'quota.edit' : 'quota.set')}</Button>
					{/snippet}
				</Popover.Trigger>
				<Popover.Content align="end" class="w-80">
					<form
						class="space-y-3"
						onsubmit={(e) => {
							e.preventDefault();
							save();
						}}
					>
						<p class="text-[13px] text-pretty text-muted-foreground">{t('quota.help')}</p>
						<div class="grid grid-cols-3 gap-2">
							<div class="space-y-1.5">
								<Label for="q-cpus">{t('CPUs')}</Label>
								<Input id="q-cpus" type="number" min="0" step="any" placeholder="–" bind:value={form.cpus} />
							</div>
							<div class="space-y-1.5">
								<Label for="q-mem">{t('Memory (MB)')}</Label>
								<Input id="q-mem" type="number" min="0" step="1" placeholder="–" bind:value={form.memoryMb} />
							</div>
							<div class="space-y-1.5">
								<Label for="q-rep">{t('Replicas')}</Label>
								<Input id="q-rep" type="number" min="0" step="1" placeholder="–" bind:value={form.replicas} />
							</div>
						</div>
						<div class="flex justify-end gap-2">
							{#if set}
								<Button type="button" variant="ghost" size="sm" disabled={saving} onclick={() => save(true)}>{t('quota.remove')}</Button>
							{/if}
							<Button type="submit" size="sm" disabled={saving}>{t('Save')}</Button>
						</div>
					</form>
				</Popover.Content>
			</Popover.Root>
		{/if}
		{#if set && v.unlimited?.length}
			<p class="basis-full text-xs text-warning">{t('quota.unlimited', { names: v.unlimited.join(', ') })}</p>
		{/if}
	</section>
{/if}
