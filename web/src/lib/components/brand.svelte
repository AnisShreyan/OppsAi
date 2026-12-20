<script lang="ts">
	let { name = 'OppsAi' }: { name?: string } = $props();
</script>

<div class="brand" title={name}>
	<svg width="31" height="38" viewBox="0 0 36 38" fill="#08bd5b" stroke="#fff" stroke-width="1.5" aria-hidden="true">
		<path d="M1 10L18 1L35 10L18 19Z" />
		<path d="M1 10L18 19V37L1 28Z" fill="#00a650" />
		<path d="M35 10L18 19V37L35 28Z" fill="#07cc67" />
	</svg>
	<span>{name}</span>
</div>
