<script lang="ts">
	import { untrack } from 'svelte';
	import { RefreshCw } from '@lucide/svelte';
	import { api, errorMessage, type AIStatus, type CodexBucket, type CodexWindow } from '../api';
	import Button from './ui/button.svelte';

	let { accountType, compact = false }: { accountType?: AIStatus['accountType']; compact?: boolean } = $props();
	let buckets = $state<CodexBucket[]>();
	let error = $state('');
	let loading = $state(false);

	async function load(signal?: AbortSignal) {
		if (loading) return;
		loading = true;
		error = '';
		try {
			buckets = await api<CodexBucket[]>('/ai/usage', 'GET', undefined, signal);
		} catch (cause) {
			if (!signal?.aborted) error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (accountType !== 'chatgpt') {
			buckets = undefined;
			return;
		}
		const controller = new AbortController();
		// Only the account type should trigger a reload.
		untrack(() => void load(controller.signal));
		return () => controller.abort();
	});


	function windowLabel(window: CodexWindow, index: number) {
		const minutes = window.windowDurationMins;
		if (!minutes) return index === 0 ? 'Primary window' : 'Secondary window';
		if (minutes === 10080) return 'Weekly window';
		if (minutes % 1440 === 0) return (minutes / 1440) + '-day window';
		if (minutes % 60 === 0) return (minutes / 60) + '-hour window';
		return minutes + '-minute window';
	}
</script>

<section class="codex-usage" aria-label="Codex usage limits">
	{#if accountType === 'apiKey'}
		<p class="muted">API key usage and billing are available in the OpenAI Platform dashboard.</p>
	{:else if accountType === 'chatgpt'}
		<div class="section-heading">
			{#if !compact}<h3>Codex usage limits</h3>{/if}
			<Button class="icon-button" aria-label="Refresh Codex limits" onclick={() => load()} disabled={loading}><RefreshCw size={15} /></Button>
		</div>
		{#if loading && !buckets}<p class="muted" role="status">Checking Codex limits…</p>{/if}
		{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
		{#if buckets?.length === 0 && !error}<p class="muted">Codex returned no usage windows for this account.</p>{/if}
		{#each buckets ?? [] as bucket (bucket.limitId)}
			<section class="quota-bucket">
				<strong>{bucket.limitName || (bucket.limitId === 'codex' ? 'Codex' : bucket.limitId)}</strong>
				{#each [bucket.primary, bucket.secondary] as window, index (index)}
					{#if window}
						{@const label = windowLabel(window, index)}
						<div class="quota-window">
							<div><span>{label}</span><strong>{window.usedPercent == null ? 'Usage unavailable' : window.usedPercent + '% used'}</strong></div>
							{#if window.usedPercent != null}<progress aria-label={bucket.limitId + ' ' + label} max="100" value={Math.max(0, Math.min(100, window.usedPercent))}></progress>{/if}
							{#if window.resetsAt}<small class="muted">Resets {new Date(window.resetsAt * 1000).toLocaleString()}</small>{/if}
						</div>
					{/if}
				{/each}
			</section>
		{/each}
	{/if}
</section>
