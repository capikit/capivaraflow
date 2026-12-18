<script lang="ts">
	import { CircleAlert } from '@lucide/svelte';
	import { ApiError } from '#lib/api.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import type { ParamSpec } from '#lib/types.js';
	import * as Sheet from '#lib/components/ui/sheet/index.js';
	import * as Alert from '#lib/components/ui/alert/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Spinner } from '#lib/components/ui/spinner/index.js';
	import SpecForm from '#lib/components/SpecForm.svelte';
	import type { Values } from './resources.js';

	// A side sheet with the form of one infrastructure resource. onsave
	// throws to keep the sheet open; the error is shown above the buttons.
	let {
		open = $bindable(false),
		title,
		description,
		specs,
		values = $bindable({}),
		action,
		onsave
	}: {
		open?: boolean;
		title: string;
		description: string;
		specs: ParamSpec[];
		values?: Values;
		action: string;
		onsave: (v: Values) => Promise<void>;
	} = $props();

	let busy = $state(false);
	let error = $state('');
	$effect(() => {
		if (open) error = '';
	});

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = '';
		try {
			await onsave(values);
			open = false;
		} catch (err) {
			error = err instanceof ApiError ? err.message : t('error.generic');
		} finally {
			busy = false;
		}
	}
</script>

<Sheet.Root bind:open>
	<Sheet.Content side="right" class="flex data-[side=right]:w-full flex-col gap-0 sm:max-w-lg">
		<Sheet.Header class="border-b">
			<Sheet.Title>{title}</Sheet.Title>
			<Sheet.Description>{description}</Sheet.Description>
		</Sheet.Header>
		<form class="flex min-h-0 flex-1 flex-col" onsubmit={submit}>
			<div class="min-h-0 flex-1 overflow-y-auto p-4">
				<SpecForm {specs} {values} onchange={(v) => (values = v)} />
			</div>
			<div class="flex flex-col gap-3 border-t p-4">
				{#if error}
					<Alert.Root variant="destructive">
						<CircleAlert />
						<Alert.Description>{error}</Alert.Description>
					</Alert.Root>
				{/if}
				<div class="flex justify-end gap-2">
					<Button type="button" variant="outline" onclick={() => (open = false)}>
						{t('Cancel')}
					</Button>
					<Button type="submit" disabled={busy}>
						{#if busy}<Spinner />{/if}{action}
					</Button>
				</div>
			</div>
		</form>
	</Sheet.Content>
</Sheet.Root>
