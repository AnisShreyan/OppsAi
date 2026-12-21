<script lang="ts">
	import { onMount } from 'svelte';
	import { RefreshCw, Sparkles } from '@lucide/svelte';
	import { api, errorMessage, type Incident, type InventoryItem } from '../api';
	import { issue, recoveryTarget, running } from '../processes';
	import Button from './ui/button.svelte';
	import Recovery from './incident-recovery.svelte';
	import PodmanWorkerRepair from './podman-worker-repair.svelte';

	let { item, incidents, aiConnected, onProjectRepair, refresh }: {
		item: InventoryItem;
		incidents: Incident[];
		aiConnected: boolean;
		onProjectRepair?: (path: string, evidence: string) => void;
		refresh: () => Promise<void>;
	} = $props();

	const showWorkerRepair = $derived(item.kind === 'systemd' &&
		(item.name === 'podman-restart.service' || item.name === 'oppsai-deploy-ready.service'));
	const canRepair = $derived(item.manageable && item.kind === 'systemd' && item.status === 'failed');
	const related = $derived(incidents.filter((entry) => item.kind === 'systemd' && entry.service === item.name));
	let logs = $state('');
	let query = $state('');
	let logError = $state('');
	let pending = $state(false);
	let error = $state('');
	let notice = $state('');
	let action = $state('');
	let reviewing = $state(false);
	let loadingLogs = $state(false);
	const matching = $derived(logs.split('\n').filter((line) => line && line.toLowerCase().includes(query.trim().toLowerCase())));
	const excerpt = $derived(matching.slice(-60).join('\n').slice(-12000));

	async function loadLogs() {
		logError = '';
		logs = '';
		if (!item.manageable) return;
		loadingLogs = true;
		try {
			logs = (await api<{ logs: string }>('/services/' + encodeURIComponent(item.name) + '/logs')).logs;
		} catch (cause) {
			logError = errorMessage(cause);
		} finally {
			loadingLogs = false;
		}
	}

	onMount(() => { void loadLogs(); });

	async function reload() {
		await refresh();
		await loadLogs();
	}

	async function execute() {
		if (!action || pending || !item.manageable || reviewing) return;
		pending = true;
		error = '';
		notice = '';
		try {
			await api('/services/' + encodeURIComponent(item.name) + '/actions', 'POST', { action });
			notice = 'Service operation completed.';
			action = '';
			await reload();
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			pending = false;
		}
	}
</script>

<div class="bar hero">
	<div><h1>{item.name}</h1><small>{item.kind} · {item.projectPath || item.stack || 'VPS'}</small></div>
	<Button disabled={loadingLogs || pending || reviewing} onclick={reload}><RefreshCw size={16} />Refresh</Button>
</div>
{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
<div class="layout">
	<div class="stack">
		<section class="card">
			<div class="bar head">
				<h3>Process details</h3>
				<span class="status" class:bad={issue(item)} class:ok={running(item)}>{item.status}</span>
			</div>
			<dl class="detail-list">
				<div><dt>Process ID</dt><dd>{item.pid || '—'}</dd></div>
				<div><dt>Ports</dt><dd>{item.ports?.join(', ') || '—'}</dd></div>
				{#if item.kind === 'systemd' && item.enabled != null}
					<div><dt>Startup</dt><dd>{item.enabled ? 'Enabled' : 'Disabled'}</dd></div>
				{/if}
			</dl>
			{#if item.manageable}
				<div class="actions">
					<select aria-label={'Actions for ' + item.name} bind:value={action} disabled={pending || reviewing}>
						<option value="">Service actions</option>
						{#each ['start', 'stop', 'restart', 'enable', 'disable'] as option}
							<option value={option}>{option[0].toUpperCase() + option.slice(1)}</option>
						{/each}
					</select>
					{#if action}
						<Button onclick={() => (action = '')} disabled={pending}>Cancel</Button>
						<Button variant="danger" onclick={execute} disabled={pending}>Confirm {action}</Button>
					{/if}
				</div>
			{:else if showWorkerRepair}
				<p class="muted">This system unit is for inspection. Use the worker repair below to check OppsAi’s dedicated rootless Podman API.</p>
			{:else}<p class="muted">Inspection only</p>{/if}
		</section>
		{#if showWorkerRepair}
			<PodmanWorkerRepair />
		{/if}
		<section class="card form">
			<h3>Retrieved service evidence</h3>
			{#each related.slice(0, 5) as entry}
				<div><strong>{entry.title} · {entry.status}</strong><p>{entry.summary}</p></div>
			{:else}<p class="muted">No related incidents recorded.</p>{/each}
			{#if item.manageable}
				<label>Search service logs
					<input type="search" bind:value={query} disabled={reviewing || pending} maxlength="128" placeholder="Filter by error, file or port…" />
				</label>
				{#if loadingLogs}<p role="status">Reading service logs…</p>{:else if logError}<p role="alert">{logError}</p>
				{:else if excerpt}
					<small>{matching.length} matching lines · Showing the latest excerpt</small>
					<pre class="logs">{excerpt}</pre>
				{:else}<p class="muted">{query ? 'No matching entries.' : 'No journal entries available.'}</p>{/if}
			{/if}
		</section>
	</div>
	<div class="stack">
		{#if aiConnected && item.projectPath && onProjectRepair}
			<section class="card form">
				<h3>Repair project files</h3>
				<p>Use this process’s status and the selected log excerpt to propose a code or configuration change. Review the changes before applying them.</p>
				<Button variant="primary" disabled={loadingLogs || pending || reviewing} onclick={() => {
					if (item.projectPath) onProjectRepair?.(item.projectPath, JSON.stringify({
						process: item.name, status: item.status, journal: excerpt.slice(-800)
					}));
				}}><Sparkles size={16} />Repair project with AI</Button>
			</section>
		{/if}
		{#if aiConnected && item.kind === 'systemd' && !item.manageable && !showWorkerRepair}
			<section class="card form">
				<h3>Automatic repair unavailable</h3>
				<p>OppsAi has inspection access to this unit. Running an approved catalog repair requires an explicitly managed service and a matching catalog entry.</p>
			</section>
		{/if}
		{#if aiConnected && (!showWorkerRepair || item.manageable)}
			<Recovery inline diagnose
				incident={recoveryTarget(item, incidents) ?? { id: '', service: item.name }}
				{aiConnected} advisoryItem={canRepair ? undefined : item}
				logQuery={query.trim()} {excerpt} blocked={pending || !!action || loadingLogs}
				onreview={() => (reviewing = true)}
				onclose={() => (window.location.hash = 'processes')}
				onverified={() => void reload()} />
		{:else if !showWorkerRepair || item.manageable}
			<section class="card form">
				<h3>Diagnose with Codex</h3>
				<a class="link" href="#codex"><Sparkles size={16} /> Connect Codex</a>
			</section>
		{/if}
	</div>
</div>
