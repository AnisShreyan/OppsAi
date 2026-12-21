<script lang="ts">
	import { Sparkles } from '@lucide/svelte';
	import { onMount } from 'svelte';
	import { APIError, api, errorMessage, formatDate } from '../api';
	import Button from './ui/button.svelte';
	import State from './state.svelte';

	type Health = {
		enabled: boolean;
		status: 'disabled' | 'pending' | 'up' | 'down';
		port?: number;
		path?: string;
		httpStatus?: number;
		checkedAt?: string;
	};

	let { projectId, onfix }: { projectId: number | string; onfix: (symptom: string) => void } = $props();
	const endpoint = $derived('/projects/' + encodeURIComponent(projectId) + '/health');
	let health = $state<Health>();
	let port = $state<number | undefined>();
	let path = $state('/healthz');
	let error = $state('');
	let loading = $state(true);
	let saving = $state(false);
	let writeUnavailable = $state('');

	const labels = { disabled: 'Disabled', pending: 'Awaiting first check', up: 'Healthy', down: 'Check failed' };

	async function load() {
		loading = true;
		error = '';
		try {
			health = await api<Health>(endpoint);
			port = health.port;
			path = health.path ?? '/healthz';
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	async function save() {
		if (saving || loading || writeUnavailable) return;
		saving = true;
		error = '';
		try {
			health = await api<Health>(endpoint, 'PUT', { port, path });
		} catch (cause) {
			error = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) writeUnavailable = error;
		} finally {
			saving = false;
		}
	}

	async function disable() {
		if (saving || loading || writeUnavailable) return;
		saving = true;
		error = '';
		try {
			await api(endpoint, 'DELETE');
			await load();
		} catch (cause) {
			error = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) writeUnavailable = error;
		} finally {
			saving = false;
		}
	}

	onMount(() => { void load(); });
</script>

<section class="panel info-panel" aria-label="HTTP health check">
	<h2>HTTP health check</h2>
	{#if health}
		<p>Checks the project's HTTP endpoint on 127.0.0.1 every 30 seconds. Two consecutive failures open an incident.</p>
		<dl class="detail-list">
			<div><dt>Status</dt><dd>{labels[health.status]}{health.httpStatus ? ' · HTTP ' + health.httpStatus : ''}</dd></div>
			{#if health.checkedAt}<div><dt>Last checked</dt><dd>{formatDate(health.checkedAt)}</dd></div>{/if}
		</dl>
		{#if health.status === 'down'}
			<Button onclick={() => onfix('The project HTTP health check failed' + (health?.httpStatus ? ' with HTTP ' + health.httpStatus : ''))}><Sparkles size={16} />Fix with AI</Button>
		{/if}
		<form class="form" onsubmit={(event) => { event.preventDefault(); void save(); }}>
			<label>Local port <input type="number" bind:value={port} min="1024" max="65535" required /></label>
			<label>HTTP path <input bind:value={path} maxlength="240" required /></label>
			{#if error || writeUnavailable}<p class="inline-error" role="alert">{error || writeUnavailable}</p>{/if}
			<div class="actions">
				<Button type="submit" variant="primary" disabled={saving || loading || !!writeUnavailable || (health.enabled && health.port === port && health.path === path)}>Save check</Button>
				<Button onclick={load} disabled={saving || loading}>Refresh status</Button>
				{#if health.enabled}<Button onclick={disable} disabled={saving || loading || !!writeUnavailable}>Disable check</Button>{/if}
			</div>
		</form>
	{:else}
		<State {loading} {error} retry={load} />
	{/if}
</section>
