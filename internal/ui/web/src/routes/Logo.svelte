<script lang="ts">
	import logo from '#lib/assets/logo.png';

	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- The capybara standing in the water, on a night-blue badge. The icons in
     static/ and docs/images/logo.png are the same picture in other sizes. -->
<img src={logo} alt="" class={className} aria-hidden="true" />
