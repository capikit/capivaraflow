<script lang="ts">
	import { Folder, File as FileIcon, Upload, Download, Trash2, RefreshCw } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import { api } from '#lib/api.js';
	import { can, wsPath } from '#lib/session.svelte.js';
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import type { VolumeEntry } from '#lib/types.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Breadcrumb from '#lib/components/ui/breadcrumb/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import * as Item from '#lib/components/ui/item/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Skeleton } from '#lib/components/ui/skeleton/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { fail, remove } from './actions.js';

	// The files of a volume: browse its folders, download, and for editors
	// upload (button or drop) and delete. Through /volumes/{vol}/files.
	let {
		open = $bindable(false),
		volume,
		changed
	}: { open?: boolean; volume: string; changed?: () => unknown } = $props();

	let dir = $state('');
	let entries = $state<VolumeEntry[] | null>(null);
	let busy = $state(0);
	let dragging = $state(false);
	let picker: HTMLInputElement | undefined = $state();

	const base = $derived(`/volumes/${encodeURIComponent(volume)}/files`);
	const join = (name: string) => (dir ? `${dir}/${name}` : name);
	const q = (p: string) => `?path=${encodeURIComponent(p)}`;
	const crumbs = $derived(dir ? dir.split('/') : []);

	async function load() {
		try {
			entries = await api.get<VolumeEntry[]>(wsPath(base + q(dir)));
		} catch (e) {
			entries = [];
			fail(e);
		}
	}
	$effect(() => {
		if (!open || !volume) return;
		void dir;
		entries = null;
		load();
	});
	$effect(() => {
		if (!open) dir = '';
	});

	function go(to: string) {
		dir = to;
	}

	async function upload(files: FileList | File[] | null | undefined) {
		const list = Array.from(files ?? []);
		if (!list.length) return;
		for (const f of list) {
			busy++;
			try {
				const res = await fetch('/api/v1' + wsPath(base + '/content' + q(join(f.name))), {
					method: 'PUT',
					credentials: 'same-origin',
					headers: { 'X-Requested-With': 'capivaraflow', 'Content-Type': 'application/octet-stream' },
					body: f
				});
				if (!res.ok) {
					const data = await res.json().catch(() => ({}));
					throw new Error(data?.error?.message ?? res.statusText);
				}
				toast.success(t('infra.files.uploaded', { name: f.name }));
			} catch (e: any) {
				toast.error(`${f.name}: ${e.message}`);
			} finally {
				busy--;
			}
		}
		await load();
		await changed?.();
	}

	function del(e: VolumeEntry) {
		const path = base + q(join(e.name)) + (e.dir ? '&recursive=true' : '');
		remove(path, e.name, async () => {
			await load();
			await changed?.();
		}, t(e.dir ? 'infra.files.deleteFolder.body' : 'infra.files.delete.body'));
	}

	const href = (e: VolumeEntry) => '/api/v1' + wsPath(base + '/content' + q(join(e.name)));

	function size(n: number) {
		if (n < 1024) return `${n} B`;
		if (n < 1 << 20) return `${(n / 1024).toFixed(1)} KB`;
		if (n < 1 << 30) return `${(n / (1 << 20)).toFixed(1)} MB`;
		return `${(n / (1 << 30)).toFixed(2)} GB`;
	}
	const when = (iso: string) =>
		new Date(iso).toLocaleString(i18n.locale, { dateStyle: 'short', timeStyle: 'short' });
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex h-[85dvh] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl max-sm:h-dvh max-sm:max-h-dvh max-sm:max-w-none max-sm:rounded-none">
		<Dialog.Header class="border-b p-4 pr-12">
			<Dialog.Title>{t('Files')}: {volume}</Dialog.Title>
			<Dialog.Description>{t(can('edit') ? 'infra.files.body.edit' : 'infra.files.body')}</Dialog.Description>
		</Dialog.Header>
		<div class="flex items-center gap-2 border-b px-4 py-2">
			<Breadcrumb.Root class="min-w-0 flex-1">
				<Breadcrumb.List class="flex-nowrap overflow-hidden">
					<Breadcrumb.Item>
						{#if crumbs.length}
							<Breadcrumb.Link href="#" onclick={(e) => { e.preventDefault(); go(''); }}>{volume}</Breadcrumb.Link>
						{:else}
							<Breadcrumb.Page>{volume}</Breadcrumb.Page>
						{/if}
					</Breadcrumb.Item>
					{#each crumbs as c, i (i)}
						<Breadcrumb.Separator />
						<Breadcrumb.Item class="min-w-0">
							{#if i < crumbs.length - 1}
								<Breadcrumb.Link class="truncate" href="#" onclick={(e) => { e.preventDefault(); go(crumbs.slice(0, i + 1).join('/')); }}>{c}</Breadcrumb.Link>
							{:else}
								<Breadcrumb.Page class="truncate">{c}</Breadcrumb.Page>
							{/if}
						</Breadcrumb.Item>
					{/each}
				</Breadcrumb.List>
			</Breadcrumb.Root>
			<Tip text={t('Refresh')}>
				{#snippet trigger(tip)}
					<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Refresh')} onclick={load}><RefreshCw /></Button>
				{/snippet}
			</Tip>
			{#if can('edit')}
				<input
					bind:this={picker}
					type="file"
					multiple
					class="hidden"
					onchange={(e) => {
						upload(e.currentTarget.files);
						e.currentTarget.value = '';
					}}
				/>
				<Button size="sm" onclick={() => picker?.click()} disabled={busy > 0}>
					{#if busy > 0}<Spinner />{:else}<Upload />{/if}{t('Upload')}
				</Button>
			{/if}
		</div>
		<div
			class="min-h-0 flex-1 overflow-auto p-4 data-[drag=true]:bg-primary/5"
			data-drag={dragging}
			role="region"
			aria-label={t('Files')}
			ondragover={(e) => {
				if (!can('edit')) return;
				e.preventDefault();
				dragging = true;
			}}
			ondragleave={() => (dragging = false)}
			ondrop={(e) => {
				if (!can('edit')) return;
				e.preventDefault();
				dragging = false;
				upload(e.dataTransfer?.files);
			}}
		>
			{#if entries === null}
				<Skeleton class="h-24 rounded-xl" />
			{:else if !entries.length}
				<Empty.Root class="border border-dashed">
					<Empty.Header>
						<Empty.Media variant="icon"><Folder /></Empty.Media>
						<Empty.Title>{t('infra.files.empty.title')}</Empty.Title>
						<Empty.Description>{t(can('edit') ? 'infra.files.empty.edit' : 'infra.files.empty.body')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<Item.Group class="rounded-xl border bg-card">
					{#each entries as e, i (e.name)}
						{#if i > 0}<Item.Separator />{/if}
						<Item.Root size="sm">
							<Item.Media variant="icon">{#if e.dir}<Folder />{:else}<FileIcon />{/if}</Item.Media>
							<Item.Content class="min-w-0">
								<Item.Title class="w-full min-w-0">
									{#if e.dir}
										<button type="button" class="truncate text-left hover:underline" onclick={() => go(join(e.name))}>{e.name}</button>
									{:else}
										<span class="truncate">{e.name}</span>
									{/if}
								</Item.Title>
								<Item.Description class="text-xs tabular-nums">
									{e.dir ? t('Folder') : size(e.size)} · {when(e.modTime)}
								</Item.Description>
							</Item.Content>
							<Item.Actions>
								{#if !e.dir}
									<Tip text={t('Download')}>
										{#snippet trigger(tip)}
											<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Download')} href={href(e)} download={e.name}>
												<Download />
											</Button>
										{/snippet}
									</Tip>
								{/if}
								{#if can('edit')}
									<Tip text={t('Delete')}>
										{#snippet trigger(tip)}
											<Button {...tip} variant="ghost" size="icon-sm" aria-label={t('Delete')} onclick={() => del(e)}>
												<Trash2 />
											</Button>
										{/snippet}
									</Tip>
								{/if}
							</Item.Actions>
						</Item.Root>
					{/each}
				</Item.Group>
			{/if}
		</div>
	</Dialog.Content>
</Dialog.Root>
