<script lang="ts">
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import InfraPage from '#lib/infra/InfraPage.svelte';
	import { OVERVIEW } from '#lib/infra/sections.js';

	// One list of the Infrastructure page: /infra/deployment, /infra/route…
	// (the overview has /infra itself).
	const tab = $derived(page.params.kind ?? '');
	$effect(() => {
		if (tab === OVERVIEW) goto('/infra', { replaceState: true });
	});
</script>

<InfraPage {tab} />
