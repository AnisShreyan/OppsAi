<script lang="ts">
	import { onMount } from 'svelte';
	import { Check, History, RefreshCw } from '@lucide/svelte';
	import { api, errorMessage, formatDate, type Audit } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';

	let { compact = false }: { compact?: boolean } = $props();
	let entries = $state<Audit[]>([]);
	let loading = $state(true);
	let error = $state('');
	let search = $state('');
	const rows = $derived(
		entries.filter((item) =>
			[item.action, item.target, item.outcome].join(' ').toLowerCase().includes(search.trim().toLowerCase())
		)
	);
	async function load() {
		loading = true;
		error = '';
		try {
			entries = (await api<Audit[]>('/audit')) ?? [];
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}
	onMount(() => {
		void load();
	});
</script>

<section class="card">
	<div class="bar head">
		<h3>{compact ? 'Recent activity' : 'Audit log'}</h3>
		{#if compact}<a class="link" href="#activity">View all</a>
		{:else}<Button onclick={load} disabled={loading}><RefreshCw size={16} />Refresh</Button>{/if}
	</div>
	{#if !compact}<div class="toolbar">
			<input type="search" aria-label="Search activity" placeholder="Search activity…" bind:value={search} />
		</div>{/if}
	<State
		{loading}
		{error}
		retry={load}
		empty={!rows.length ? (search ? 'No matching entries.' : 'No audit entries.') : undefined}
	/>
	{#if !loading && !error && rows.length}
		{#if compact}
			{#each rows.slice(0, 3) as item}
				<a href="#activity" class="item">
					<span class="tile" class:mint={item.outcome === 'success'}>
						{#if item.outcome === 'success'}<Check size={18} />{:else}<History size={18} />{/if}
					</span>
					<div class="grow"><b>{item.action}</b><small>{item.target} · {item.outcome}</small></div>
					<small>{formatDate(item.at)}</small>
				</a>
			{/each}
		{:else}
			<div class="scroll">
				<table>
					<thead><tr><th>Action</th><th>Target</th><th>Outcome</th><th>Time</th></tr></thead>
					<tbody>
						{#each rows as item}<tr>
								<td>{item.action}</td><td>{item.target || '—'}</td><td>{item.outcome}</td><td>{formatDate(item.at)}</td>
							</tr>{/each}
					</tbody>
				</table>
			</div>
		{/if}
	{/if}
</section>
