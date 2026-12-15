<script lang="ts">
	import { Images, Upload, Trash2, Check } from '@lucide/svelte';
	import { toast } from 'svelte-sonner';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import Tip from '#lib/components/Tip.svelte';
	import { api } from '#lib/api.js';
	import { wsPath, can } from '#lib/session.svelte.js';
	import { confirmAction } from '#lib/ask/ask.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { cn } from '#lib/utils.js';

	// A picture's address: typed or pasted, or chosen from the workspace's
	// library, where pictures are uploaded.
	let {
		id,
		value,
		onchange,
		placeholder = 'https://…',
		class: cls = ''
	}: { id?: string; value: string; onchange: (v: string) => void; placeholder?: string; class?: string } = $props();

	type Media = { id: string; name: string; type: string; size: number; url: string; createdAt: string };

	let open = $state(false);
	let items = $state<Media[] | null>(null);
	let busy = $state(0);
	let over = $state(false);
	let picker: HTMLInputElement | undefined = $state();

	async function load() {
		try {
			items = await api.get<Media[]>(wsPath('/media'));
		} catch (e: any) {
			toast.error(e.message);
			items = [];
		}
	}
	$effect(() => {
		if (open && items === null) load();
	});

	async function upload(files: FileList | File[] | null | undefined) {
		const list = Array.from(files ?? []);
		if (!list.length) return;
		let last: Media | undefined;
		for (const f of list) {
			busy++;
			try {
				const body = new FormData();
				body.append('file', f);
				const res = await fetch('/api/v1' + wsPath('/media'), {
					method: 'POST',
					credentials: 'same-origin',
					headers: { 'X-Requested-With': 'capivaraflow' },
					body
				});
				const data = await res.json().catch(() => ({}));
				if (!res.ok) throw new Error(data?.error?.message ?? res.statusText);
				last = data as Media;
				items = [last, ...(items ?? [])];
			} catch (e: any) {
				toast.error(`${f.name}: ${e.message}`);
			} finally {
				busy--;
			}
		}
		// One picture sent is the one wanted.
		if (last && list.length === 1) choose(last);
	}

	function choose(m: Media) {
		onchange(m.url);
		open = false;
	}

	async function remove(m: Media) {
		const ok = await confirmAction({
			title: t('Delete this picture?'),
			body: t('media.delete.body'),
			action: t('Delete'),
			destructive: true
		});
		if (!ok) return;
		try {
			await api.del(wsPath('/media/' + m.id));
			items = (items ?? []).filter((x) => x.id !== m.id);
			if (value === m.url) onchange('');
		} catch (e: any) {
			toast.error(e.message);
		}
	}

	const kb = (n: number) => (n >= 1 << 20 ? (n / (1 << 20)).toFixed(1) + ' MB' : Math.max(1, Math.round(n / 1024)) + ' KB');
</script>

<div class={cn('flex min-w-0 items-center gap-1.5', cls)}>
	{#if value}
		<img src={value} alt="" class="size-8 shrink-0 rounded-md border object-cover" />
	{/if}
	<Input {id} class="h-8 min-w-0 flex-1 text-xs" {placeholder} {value} onchange={(e) => onchange(e.currentTarget.value.trim())} />
	<Tip text={t('Choose or upload a picture')}>{#snippet trigger(tip)}
		<Button {...tip} variant="outline" size="icon-sm" aria-label={t('Choose or upload a picture')} onclick={() => (open = true)}>
			<Images />
		</Button>
	{/snippet}</Tip>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[85dvh] flex-col sm:max-w-2xl">
		<Dialog.Header>
			<Dialog.Title>{t('Pictures')}</Dialog.Title>
			<Dialog.Description>{t('media.help')}</Dialog.Description>
		</Dialog.Header>
		<input
			bind:this={picker}
			type="file"
			accept="image/png,image/jpeg,image/gif,image/webp"
			multiple
			class="hidden"
			onchange={(e) => {
				upload(e.currentTarget.files);
				e.currentTarget.value = '';
			}}
		/>
		<div
			role="region"
			aria-label={t('Pictures')}
			class={cn('min-h-40 flex-1 overflow-y-auto rounded-lg border border-dashed p-2 transition-colors', over && 'border-primary bg-primary/5')}
			ondragover={(e) => {
				if (!can('edit')) return;
				e.preventDefault();
				over = true;
			}}
			ondragleave={() => (over = false)}
			ondrop={(e) => {
				if (!can('edit')) return;
				e.preventDefault();
				over = false;
				upload(e.dataTransfer?.files);
			}}
		>
			{#if items === null}
				<div class="grid h-32 place-items-center"><Spinner /></div>
			{:else if !items.length}
				<Empty.Root class="border-0 py-6">
					<Empty.Header>
						<Empty.Media variant="icon"><Images /></Empty.Media>
						<Empty.Title>{t('No pictures yet')}</Empty.Title>
						<Empty.Description>{t('media.empty')}</Empty.Description>
					</Empty.Header>
				</Empty.Root>
			{:else}
				<ul class="grid grid-cols-2 gap-2 sm:grid-cols-4">
					{#each items as m (m.id)}
						<li class="group relative">
							<button
								type="button"
								class={cn(
									'block w-full overflow-hidden rounded-md border bg-muted/40 text-left outline-none focus-visible:ring-2 focus-visible:ring-ring',
									value === m.url && 'ring-2 ring-primary'
								)}
								onclick={() => choose(m)}
							>
								<img src={m.url} alt={m.name} loading="lazy" class="aspect-square w-full object-cover" />
								<span class="block truncate px-2 pt-1.5 text-xs">{m.name}</span>
								<span class="block px-2 pb-1.5 text-[11px] text-muted-foreground">{kb(m.size)}</span>
							</button>
							{#if value === m.url}
								<span class="absolute top-1.5 left-1.5 grid size-5 place-items-center rounded-full bg-primary text-primary-foreground">
									<Check class="size-3" />
								</span>
							{/if}
							{#if can('edit')}
								<Tip text={t('Delete')}>{#snippet trigger(tip)}
									<Button {...tip}
										variant="secondary"
										size="icon-sm"
										class="absolute top-1.5 right-1.5 opacity-0 group-focus-within:opacity-100 group-hover:opacity-100 max-sm:opacity-100"
										aria-label={t('Delete')}
										onclick={() => remove(m)}
									>
										<Trash2 />
									</Button>
								{/snippet}</Tip>
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
		</div>
		<Dialog.Footer class="items-center sm:justify-between">
			<p class="text-xs text-muted-foreground">{t('media.limits')}</p>
			{#if can('edit')}
				<Button onclick={() => picker?.click()} disabled={busy > 0}>
					{#if busy > 0}<Spinner data-icon="inline-start" />{:else}<Upload data-icon="inline-start" />{/if}
					{t('Upload pictures')}
				</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
