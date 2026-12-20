<script lang="ts">
	import { api, errorMessage, formatDate } from '../api';
	import Button from './ui/button.svelte';

	type Domain = { host?: string; status: 'unconfigured' | 'dns-unverified' | 'pending' | 'verified'; expiresAt?: string };
	let { projectId }: { projectId: string | number } = $props();
	const endpoint = $derived('/projects/' + encodeURIComponent(projectId) + '/domain');
	let host = $state('');
	let domain = $state<Domain>();
	let error = $state('');
	let busy = $state(false);

	$effect(() => { void update(endpoint, 'GET'); });

	async function update(path: string, method: 'GET' | 'PUT' | 'DELETE') {
		busy = true;
		error = '';
		try {
			const result = await api<Domain>(path, method, method === 'PUT' ? { host } : undefined);
			if (path === endpoint) {
				domain = result;
				host = result?.host ?? '';
			}
		} catch (cause) {
			if (path === endpoint) error = errorMessage(cause);
		} finally {
			if (path === endpoint) busy = false;
		}
	}

	const status = {
		unconfigured: 'No project domain configured.',
		'dns-unverified': 'DNS does not match the configured ingress.',
		pending: 'Waiting for a trusted certificate and a healthy route.',
		verified: 'HTTPS and project routing verified.'
	};
</script>

<form class="panel domain-form" onsubmit={(event) => { event.preventDefault(); void update(endpoint, 'PUT'); }}>
	<label>Hostname <input bind:value={host} placeholder="app.projects.example.com" required /></label>
	<Button type="submit" disabled={busy}>Configure HTTPS</Button>
	<Button onclick={() => update(endpoint, 'GET')} disabled={busy}>Check status</Button>
	{#if domain?.host}
		<Button onclick={() => update(endpoint, 'DELETE')} disabled={busy}>Remove domain</Button>
	{/if}
</form>
{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
{#if domain}<p role="status">{status[domain.status]}</p>{/if}
{#if domain?.status === 'verified' && domain.host}
	{#if domain.expiresAt}<p>Certificate expires {formatDate(domain.expiresAt)}</p>{/if}
	<p><a href={'https://' + domain.host} target="_blank" rel="noreferrer">{domain.host}</a></p>
{/if}

<style>
	.domain-form { display: flex; flex-wrap: wrap; align-items: end; gap: .75rem; padding: 1rem; }
	.domain-form label { display: grid; gap: .25rem; }
</style>
