<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import CodeField from '#lib/editor/CodeField.svelte';
	import {
		kindPath,
		parseOne,
		patchOf,
		show,
		template,
		toYAML,
		type Change,
		type Kind,
		type Outcome,
		type Resource
	} from './kinds.js';

	// Create or edit a resource as its file: write, see what would change,
	// then save. The same file capi apply and export use.
	let {
		open = $bindable(false),
		kind,
		resource = null,
		saved
	}: { open?: boolean; kind: Kind; resource?: Resource | null; saved: () => unknown } = $props();

	let text = $state('');
	let changes = $state<Change[] | null>(null);
	let note = $state('');
	let error = $state('');
	let busy = $state(false);

	$effect(() => {
		if (!open) return;
		text = resource ? toYAML(resource, kind) : template(kind);
		changes = null;
		error = '';
	});

	function body(): { path: string; method: 'POST' | 'PATCH'; data: unknown } {
		const obj = parseOne(text);
		if (resource) {
			return { path: kindPath(kind.name, resource.name), method: 'PATCH', data: patchOf(resource, obj) };
		}
		return { path: kindPath(kind.name), method: 'POST', data: { ...obj, kind: kind.name } };
	}

	async function send(dry: boolean): Promise<Outcome | null> {
		error = '';
		let req;
		try {
			req = body();
		} catch {
			error = t('infra.yaml.invalid');
			return null;
		}
		const path = wsPath(req.path + (dry ? '?dryRun=1' : ''));
		try {
			return req.method === 'POST' ? await api.post<Outcome>(path, req.data) : await api.patch<Outcome>(path, req.data);
		} catch (e) {
			error = e instanceof ApiError ? e.message : t('error.generic');
			return null;
		}
	}

	async function review() {
		busy = true;
		const out = await send(true);
		busy = false;
		if (!out) return;
		changes = out.changes ?? [];
		note = out.action === 'created' ? t('infra.changes.create', { name: out.name }) : '';
	}

	async function save() {
		busy = true;
		const out = await send(false);
		busy = false;
		if (!out) return;
		toast.success(t(`infra.outcome.${out.action}`, { name: out.name }));
		open = false;
		await saved();
	}
</script>

<Dialog.Root bind:open>
	<Dialog.Content class="flex max-h-[92dvh] flex-col gap-4 sm:max-w-3xl">
		<Dialog.Header>
			<Dialog.Title>
				{resource
					? t('infra.edit.title', { kind: t(`kind.${kind.name}`), name: resource.name })
					: t('infra.new', { kind: t(`kind.${kind.name}`) })}
			</Dialog.Title>
			<Dialog.Description>{t('infra.yaml.body')}</Dialog.Description>
		</Dialog.Header>

		{#if changes === null}
			<CodeField
				class="min-h-72 flex-1"
				value={text}
				language="yaml"
				title={kind.name + '.yaml'}
				onchange={(v) => (text = v)}
			/>
		{:else if !changes.length}
			<p class="rounded-md border px-3 py-6 text-center text-sm text-muted-foreground">{note || t('infra.changes.none')}</p>
		{:else}
			<div class="min-h-0 flex-1 overflow-auto rounded-md border">
				<table class="w-full text-left text-[13px]">
					<thead class="list-head">
						<tr><th class="px-3 py-2">{t('Field')}</th><th class="px-3 py-2">{t('Now')}</th><th class="px-3 py-2">{t('After')}</th></tr>
					</thead>
					<tbody>
						{#each changes as c (c.field)}
							<tr class="border-t align-top">
								<td class="px-3 py-2 font-mono text-xs">{c.field}</td>
								<td class="px-3 py-2"><pre class="text-xs whitespace-pre-wrap text-muted-foreground">{show(c.before)}</pre></td>
								<td class="px-3 py-2"><pre class="text-xs whitespace-pre-wrap">{show(c.after)}</pre></td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		{#if error}
			<Alert.Root variant="destructive"><Alert.Description>{error}</Alert.Description></Alert.Root>
		{/if}

		<Dialog.Footer class="gap-2">
			{#if changes === null}
				<Button variant="outline" onclick={() => (open = false)}>{t('Cancel')}</Button>
				<Button disabled={busy} onclick={review}>{t('infra.review')}</Button>
			{:else}
				<Button variant="outline" onclick={() => (changes = null)}>{t('Back')}</Button>
				<Button disabled={busy || (!!resource && !changes.length)} onclick={save}>
					{resource ? t('Save') : t('Create')}
				</Button>
			{/if}
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
