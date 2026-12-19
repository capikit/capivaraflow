<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import InfraPage from '#lib/infra/InfraPage.svelte';
	import { OVERVIEW } from '#lib/infra/sections.js';

	// The Infrastructure page's overview; an older ?tab= link goes to the
	// list it named, at /infra/<kind>.
	onMount(() => {
		const tab = page.url.searchParams.get('tab');
		if (tab && /^[a-z]+$/.test(tab)) goto(`/infra/${tab}`, { replaceState: true });
	});
</script>

<InfraPage tab={OVERVIEW} />
