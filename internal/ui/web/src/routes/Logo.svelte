<script lang="ts">
	import logo from '#lib/assets/logo.png';
	import logoLight from '#lib/assets/logo-light.png';

	let { class: className = '' }: { class?: string } = $props();
</script>

<!-- The capybara mark. On the dark theme it sits on its graphite badge, which
     melts into the bar; on the light theme the badge would be a black square,
     so the same capybara is shown without it (logo-light.png is logo.png with
     the badge cut away). The icons in static/ and docs/images/logo.png are the
     badge in other sizes. -->
<img src={logo} alt="" class="hidden dark:block {className}" aria-hidden="true" />
<img src={logoLight} alt="" class="dark:hidden {className}" aria-hidden="true" />
