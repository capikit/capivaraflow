<script lang="ts">
	// A label where a conversation's day changes, like a messaging app:
	// Today, Yesterday, a weekday within the last week, else the date.
	import { t, i18n } from '#lib/i18n/index.svelte.js';
	import { dayLabel } from '#lib/i18n/chatTime.js';

	let { at }: { at: string } = $props();
</script>

<div class="my-1 flex justify-center" role="separator">
	<span class="rounded-md bg-muted px-2.5 py-0.5 text-[11.5px] font-medium text-muted-foreground">
		{dayLabel(at, i18n.locale, t('Today'), t('Yesterday'))}
	</span>
</div>
