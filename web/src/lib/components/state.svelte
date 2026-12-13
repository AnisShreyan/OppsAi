<script lang="ts">
	import { AlertCircle, Inbox, LoaderCircle } from '@lucide/svelte';
	import Button from './ui/button.svelte';

	let { error, loading, empty, retry }: {
		error?: string;
		loading?: boolean;
		empty?: string;
		retry?: () => void;
	} = $props();
</script>

{#if error}
	<div class="state state-error" role="alert">
		<AlertCircle size={19} />
		<span>{error}</span>
		{#if retry}<Button onclick={retry}>Try again</Button>{/if}
	</div>
{:else if loading}
	<div class="state" role="status"><LoaderCircle size={19} class="animate-spin" /> Loading…</div>
{:else if empty}
	<div class="state"><Inbox size={19} /> {empty}</div>
{/if}
