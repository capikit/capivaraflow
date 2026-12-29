<script lang="ts">
	import * as AlertDialog from '#lib/components/ui/alert-dialog/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import * as Field from '#lib/components/ui/field/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { t } from '#lib/i18n/index.svelte.js';
	import { asking } from './ask.svelte.js';

	const c = $derived(asking.current?.kind === 'confirm' ? asking.current : null);
	const p = $derived(asking.current?.kind === 'prompt' ? asking.current : null);
	let text = $state('');
	$effect(() => {
		if (p) text = p.value;
	});

	function done(v: boolean | 'alt' | string | null) {
		const cur = asking.current;
		asking.current = null;
		cur?.resolve(v as never);
	}
</script>

<AlertDialog.Root open={!!c} onOpenChange={(o) => !o && c && done(false)}>
	<!-- Above sheets: a confirmation can be asked from inside one. -->
	<AlertDialog.Content class="z-[60]">
		<AlertDialog.Header>
			<AlertDialog.Title>{c?.title}</AlertDialog.Title>
			{#if c?.body}<AlertDialog.Description class="break-words whitespace-pre-line">{c.body}</AlertDialog.Description>{/if}
		</AlertDialog.Header>
		<AlertDialog.Footer class="max-sm:*:h-10">
			<AlertDialog.Cancel onclick={() => done(false)}>{t('Cancel')}</AlertDialog.Cancel>
			{#if c?.alt}<Button variant="outline" onclick={() => done('alt')}>{c.alt}</Button>{/if}
			<AlertDialog.Action variant={c?.destructive ? 'destructive' : 'default'} onclick={() => done(true)}>{c?.action}</AlertDialog.Action>
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>

<Dialog.Root open={!!p} onOpenChange={(o) => !o && p && done(null)}>
	<Dialog.Content class="sm:max-w-md">
		<Dialog.Header>
			<Dialog.Title>{p?.title}</Dialog.Title>
			{#if p?.body}<Dialog.Description class="break-words whitespace-pre-line">{p.body}</Dialog.Description>{/if}
		</Dialog.Header>
		<form
			onsubmit={(e) => {
				e.preventDefault();
				done(text.trim() || (p?.optional ? '' : null));
			}}
		>
			<Field.FieldGroup>
				<Field.Field>
					<Field.FieldLabel for="ask-text">{p?.label}</Field.FieldLabel>
					<Input id="ask-text" class="max-sm:h-10" bind:value={text} autocomplete="off" maxlength={p?.max} />
				</Field.Field>
				<Dialog.Footer class="max-sm:*:h-10">
					<Button variant="outline" type="button" onclick={() => done(null)}>{t('Cancel')}</Button>
					<Button type="submit" disabled={!p?.optional && !text.trim()}>{p?.action}</Button>
				</Dialog.Footer>
			</Field.FieldGroup>
		</form>
	</Dialog.Content>
</Dialog.Root>
