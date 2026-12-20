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
		if (loading && !signal) return;
		loading = true;
		error = '';
		try {
			const result = await api<CodexBucket[]>('/ai/usage', 'GET', undefined, signal);
			if (!signal?.aborted) buckets = result;
		} catch (cause) {
			if (!signal?.aborted) error = errorMessage(cause);
		} finally {
			if (!signal?.aborted) loading = false;
		}
	}

	$effect(() => {
		if (accountType !== 'chatgpt') {
			buckets = undefined;
			loading = false;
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
		if (minutes % 1440 === 0) return minutes / 1440 + '-day window';
		if (minutes % 60 === 0) return minutes / 60 + '-hour window';
		return minutes + '-minute window';
	}
</script>

<section class="card usageCard" aria-label="Codex usage limits">
	<div class="bar head">
		<h3>Codex usage</h3>
		<div class="actions">
			{#if accountType === 'chatgpt'}<Button
					class="icon-button"
					aria-label="Refresh Codex limits"
					onclick={() => load()}
					disabled={loading}
				>
					<RefreshCw size={15} />
				</Button>{/if}
			{#if compact}<a class="link" href="#codex">Details</a>{/if}
		</div>
	</div>
	{#if !accountType}<p>Connect a personal Codex account to view usage limits.</p>
	{:else if accountType === 'apiKey'}
		<p class="muted">Account limits are unavailable for API key connections.</p>
	{:else if accountType === 'chatgpt'}
		{#if loading && !buckets}<p class="muted" role="status">Checking Codex limits…</p>{/if}
		{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
		{#if buckets?.length === 0 && !error}<p class="muted">Codex returned no usage windows for this account.</p>{/if}
		{#each buckets ?? [] as bucket (bucket.limitId)}
			<section class="quota-bucket">
				{#if bucket.limitId !== 'codex' || buckets?.length !== 1}<strong>
						{bucket.limitName || (bucket.limitId === 'codex' ? 'Codex' : bucket.limitId)}
					</strong>{/if}
				{#if !bucket.primary && !bucket.secondary}<p>Usage unavailable</p>{/if}
				{#each [bucket.primary, bucket.secondary] as window, index (index)}
					{#if window}
						{@const label = windowLabel(window, index)}
						{@const used = window.usedPercent}
						{@const valid = used != null && used >= 0 && used <= 100}
						{@const remaining = valid ? Number((100 - used).toFixed(2)) : null}
						<div class="quota-window" class:secondary={index === 1}>
							<div>
								<span>{label}</span>
								<strong>{!valid ? 'Usage unavailable' : used + '% used'}</strong>
							</div>
							{#if valid}
								<progress aria-label={bucket.limitId + ' ' + label} max="100" value={used}></progress>
							{/if}
							{#if valid || window.resetsAt}
								<small class="muted">
									{valid ? remaining + '% left' : ''}{valid && window.resetsAt ? ' · ' : ''}{window.resetsAt
										? 'Resets ' + new Date(window.resetsAt * 1000).toLocaleString()
										: ''}
								</small>
							{/if}
						</div>
					{/if}
				{/each}
			</section>
		{/each}
	{/if}
	{#if compact && accountType}<div class="tokens bar"><span>Tokens today</span><small>Unavailable</small></div>{/if}
</section>
