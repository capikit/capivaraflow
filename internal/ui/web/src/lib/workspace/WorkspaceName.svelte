<script lang="ts">
	// The workspace's name, for its owner to change.
	import { toast } from 'svelte-sonner';
	import { api, ApiError } from '#lib/api.js';
	import { ws, wsPath } from '#lib/session.svelte.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import type { Workspace } from '#lib/types.js';

	let name = $state(ws()?.name ?? '');
	let busy = $state(false);
	const changed = $derived(!!name.trim() && name.trim() !== ws()?.name);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		try {
			const now = await api.patch<Workspace>(wsPath(''), { name: name.trim() });
			const here = ws();
			if (here) here.name = now.name;
			name = now.name;
			toast.success(t('Saved'));
		} catch (e) {
			toast.error(e instanceof ApiError ? e.message : t('error.generic'));
		} finally {
			busy = false;
		}
	}
</script>

<form class="flex flex-wrap gap-2" onsubmit={save}>
	<Input
		class="basis-full sm:max-w-xs sm:flex-1 sm:basis-auto"
		aria-label={t('ws.name')}
		bind:value={name}
		maxlength={200}
		required
	/>
	<Button type="submit" variant="outline" class="max-sm:h-10" disabled={busy || !changed}>{t('Save')}</Button>
</form>
