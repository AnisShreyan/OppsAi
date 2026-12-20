<script lang="ts">
	import { onMount } from 'svelte';
	import { RefreshCw, RotateCw, Sparkles } from '@lucide/svelte';
	import { api, errorMessage, formatDate, type Service, type Incident } from '../api';
	import { recoveryTarget } from '../processes';
	import Button from './ui/button.svelte';
	import State from './state.svelte';
	import Recovery from './incident-recovery.svelte';

	let { onassist, aiConnected }: { onassist: (prompt: string) => void; aiConnected: boolean } = $props();
	let units = $state<Service[]>([]);
	let incidents = $state<Incident[]>([]);
	let unavailable = $state(false);
	let loading = $state(true);
	let error = $state('');
	let reviewing = $state<Incident>();
	let refreshAfterReview = false;

	async function load() {
		error = '';
		loading = true;
		try {
			const [list, services] = await Promise.all([api<Incident[]>('/incidents'),api<Service[]>('/services').catch(() => undefined)]);
			incidents = list ?? [];
			units = services ?? [];
			unavailable = !services;
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	function closeReview() {
		reviewing = undefined;
		if (refreshAfterReview) {
			refreshAfterReview = false;
			void load();
		}
	}

	onMount(() => { void load(); });
</script>

<div class="toolbar">
	{#if unavailable}<p class="muted">Service management unavailable. Incidents are read-only.</p>{/if}
	<Button class="push" onclick={load} disabled={loading}><RefreshCw size={16} /> Refresh</Button>
</div>
<State {loading} {error} empty={!incidents.length ? 'No incidents have been recorded.' : undefined} retry={load} />
{#if !loading && !error}
	<div class="incident-list">
		{#each incidents as incident (incident.id)}
			<article class="panel incident">
				<div class="incident-heading">
					<div class="actions">
						<span class:severe={['critical', 'high'].includes(incident.severity)} class="status-pill">{incident.severity}</span>
						<span class="status-pill">{incident.status}</span>
					</div>
					<div class="actions">
						{#if units.some(unit => recoveryTarget(unit,[incident]))}
							<Button onclick={() => reviewing = incident}><RotateCw size={16} /> Review restart</Button>
						{:else}
							<Button onclick={() => onassist('Help diagnose incident ' + incident.title + '. Incident status: ' + incident.status + '. Suggest evidence to collect and recovery steps.')}><Sparkles size={16} /> Diagnose with AI</Button>
						{/if}
					</div>
				</div>
				<h2>{incident.title}</h2>
				<p>{incident.summary}</p>
				<dl class="incident-dates">
					<div><dt>First seen</dt><dd>{formatDate(incident.firstSeen)}</dd></div>
					<div><dt>Last seen</dt><dd>{formatDate(incident.lastSeen)}</dd></div>
				</dl>
			</article>
		{/each}
	</div>
{/if}

{#if reviewing}
	<Recovery incident={reviewing} {aiConnected} onclose={closeReview} onverified={() => refreshAfterReview = true} />
{/if}
