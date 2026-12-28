<script lang="ts">
	// Deleting the whole workspace (its owner): the dialog says what is in it,
	// or what has to be done first, and wants the name typed.
	import { Trash2 } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { ws, wsPath } from '#lib/session.svelte.js';
	import { t, n } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import { leaveBehind, type Contents } from './workspaces.js';

	let open = $state(false);
	let holds = $state<Contents | null>(null);
	let typed = $state('');
	let busy = $state(false);
	const name = $derived(ws()?.name ?? '');

	const kinds = $derived(
		Object.entries(holds?.infra ?? {})
			.map(([kind, count]) => `${t('kind.' + kind)}: ${n(count)}`)
			.join(' · ')
	);
	/** What has to be done before the server deletes it. */
	const first = $derived.by(() => {
		if (!holds) return [];
		const out: { text: string; href?: string; label?: string }[] = [];
		if (kinds) out.push({ text: t('ws.delete.first.infra', { kinds }), href: '/infra', label: t('Infrastructure') });
		if (holds.runs) out.push({ text: t('ws.delete.first.runs', { n: n(holds.runs) }), href: '/executions', label: t('History') });
		if (holds.answers) out.push({ text: t('ws.delete.first.answers') });
		if (holds.manifests) out.push({ text: t('ws.delete.first.manifests', { n: n(holds.manifests) }) });
		return out;
	});
	const inside = $derived.by(() => {
		if (!holds) return [];
		const c = holds;
		const rows: [string, number, string?][] = [
			['Workflows', c.workflows, c.active ? t('ws.delete.on', { n: n(c.active) }) : ''],
			['Tables', c.tables, t(c.rows === 1 ? '1 row' : '{n} rows', { n: n(c.rows) })],
			['Apps', c.apps],
			['Connections', c.connections],
			['AI providers', c.providers],
			['Rooms', c.rooms],
			['Pictures', c.pictures]
		];
		return rows.filter(([, count]) => count > 0);
	});

	async function look() {
		holds = null;
		try {
			holds = (await api.get<{ contents: Contents }>(wsPath(''))).contents;
		} catch (e) {
			open = false;
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		}
	}
	function ask() {
		typed = '';
		open = true;
		void look();
	}
	async function remove(e: SubmitEvent) {
		e.preventDefault();
		const here = ws();
		if (!here || typed.trim() !== here.name) return;
		busy = true;
		try {
			await api.del(wsPath(`?name=${encodeURIComponent(here.name)}`));
			open = false;
			await leaveBehind(here.id);
			toast.success(t('ws.deleted', { name: here.name }));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
			void look(); // something started in it meanwhile
		} finally {
			busy = false;
		}
	}
</script>

<Button variant="destructive" class="max-sm:h-10" onclick={ask}><Trash2 data-icon="inline-start" />{t('ws.delete')}</Button>

<Dialog.Root bind:open>
	<Dialog.Content class="max-h-[90dvh] overflow-y-auto sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title class="leading-snug">{t('ws.delete.title', { name })}</Dialog.Title>
			<Dialog.Description>{t(first.length ? 'ws.delete.first' : 'ws.delete.body')}</Dialog.Description>
		</Dialog.Header>
		{#if !holds}
			<Skeleton class="h-40 rounded-lg" />
		{:else if first.length}
			<ul class="divide-y rounded-lg border">
				{#each first as f (f.text)}
					<li class="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5 text-sm">
						<span class="min-w-0 flex-1 basis-48">{f.text}</span>
						{#if f.href}<Button variant="outline" size="sm" class="max-sm:h-10" href={f.href}>{f.label}</Button>{/if}
					</li>
				{/each}
			</ul>
			<Dialog.Footer class="max-sm:*:h-10">
				<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button onclick={look}>{t('ws.delete.again')}</Button>
			</Dialog.Footer>
		{:else}
			<dl class="divide-y rounded-lg border text-sm">
				{#each inside as [label, count, more] (label)}
					<div class="flex justify-between gap-3 px-3 py-1.5">
						<dt class="text-muted-foreground">{t(label)}</dt>
						<dd class="text-right tabular-nums">
							{n(count)}{#if more}<span class="ml-1 text-muted-foreground">({more})</span>{/if}
						</dd>
					</div>
				{:else}
					<div class="px-3 py-1.5 text-muted-foreground">{t('ws.delete.empty')}</div>
				{/each}
			</dl>
			{#if holds.members > 1}
				<p class="text-sm text-muted-foreground">{t('ws.delete.members', { n: n(holds.members - 1) })}</p>
			{/if}
			<form onsubmit={remove}>
				<Field.FieldGroup>
					<Field.Field>
						<Field.FieldLabel for="ws-delete-name">{t('ws.delete.type', { name })}</Field.FieldLabel>
						<Input id="ws-delete-name" bind:value={typed} autocomplete="off" />
					</Field.Field>
					<Dialog.Footer class="max-sm:*:h-10">
						<Button variant="outline" type="button" onclick={() => (open = false)}>{t('Cancel')}</Button>
						<Button variant="destructive" type="submit" disabled={busy || typed.trim() !== name}>
							{#if busy}<Spinner data-icon="inline-start" />{/if}{t('ws.delete.action')}
						</Button>
					</Dialog.Footer>
				</Field.FieldGroup>
			</form>
		{/if}
	</Dialog.Content>
</Dialog.Root>
