<script lang="ts">
	import { onMount } from 'svelte';
	import { RefreshCw, Sparkles } from '@lucide/svelte';
	import { APIError, api, errorMessage, type Service } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let { onassist }: { onassist: (prompt: string) => void } = $props();
	let services = $state<Service[]>([]);
	let error = $state('');
	let notice = $state('');
	let loading = $state(true);
	let selected = $state<Service>();
	let action = $state('');
	let logs = $state('');
	let dialogError = $state('');
	let busy = $state(false);
	let filter = $state('');
	let actionUnavailable = $state('');
	const actions = ['start', 'stop', 'restart', 'enable', 'disable'];
	const visible = $derived(services.filter((service) =>
		[service.name, service.kind, service.status].some((value) => (value ?? '').toLowerCase().includes(filter.trim().toLowerCase()))
	));
	let requestID = 0;

	async function load() {
		loading = true;
		error = '';
		try {
			services = await api<Service[]>('/services') ?? [];
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	onMount(() => { void load(); });

	async function select(service: Service, operation: string) {
		selected = service;
		action = operation;
		logs = '';
		dialogError = '';
		if (operation !== 'logs') return;
		const id = ++requestID;
		busy = true;
		try {
			const result = await api<{ logs: string }>('/services/' + encodeURIComponent(service.name) + '/logs');
			if (id === requestID) logs = result.logs;
		} catch (cause) {
			if (id === requestID) dialogError = errorMessage(cause);
		} finally {
			if (id === requestID) busy = false;
		}
	}

	function close() {
		if (action !== 'logs' && busy) return;
		requestID++;
		busy = false;
		selected = undefined;
	}

	async function execute() {
		if (busy || actionUnavailable || !selected?.manageable || !actions.includes(action)) return;
		dialogError = '';
		notice = '';
		busy = true;
		try {
			await api('/services/' + encodeURIComponent(selected.name) + '/actions', 'POST', { action });
			notice = 'Service operation completed.';
			selected = undefined;
			await load();
		} catch (cause) {
			dialogError = errorMessage(cause);
			if (cause instanceof APIError && cause.status === 501) actionUnavailable = dialogError;
		} finally {
			busy = false;
		}
	}
</script>

<div class="toolbar">
	<input bind:value={filter} type="search" placeholder="Filter services" aria-label="Filter services" />
	<Button class="push" onclick={load} disabled={loading}><RefreshCw size={16} /> Refresh</Button>
</div>
{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
{#if actionUnavailable}<p class="support-note" role="status">{actionUnavailable}</p>{/if}
<State {loading} {error} empty={!visible.length ? (filter ? 'No services match your filter.' : 'No services found.') : undefined} retry={load} />
{#if !loading && !error && visible.length}
	<div class="table-panel">
		<table>
			<thead><tr><th>Service</th><th>Status</th><th>PID</th><th>Manager</th><th>Startup</th><th><span class="sr-only">Actions</span></th></tr></thead>
			<tbody>
				{#each visible as service (service.kind + ':' + service.name)}
					<tr>
						<td><strong>{service.name}</strong></td>
						<td><span class:positive={['running', 'active'].includes(service.status)} class="status-pill">{service.status}</span></td>
						<td class="mono">{service.pid || '—'}</td>
						<td>{service.kind}</td>
						<td>{service.kind !== 'systemd' || service.enabled == null ? '—' : service.enabled ? 'Enabled' : 'Disabled'}</td>
						<td>
							<div class="actions nowrap">
								<Button variant="ghost" aria-label={'Troubleshoot ' + service.name + ' with AI'} title="Troubleshoot with AI"
									onclick={() => onassist('Help diagnose the ' + service.kind + ' service ' + service.name + ' (status ' + service.status + '). Suggest read-only checks and possible recovery steps.')}>
									<Sparkles size={16} />
								</Button>
								{#if service.kind === 'systemd' && service.manageable}
									<Button onclick={() => select(service, 'logs')}>Logs</Button>
								{/if}
								{#if service.manageable}
									<select aria-label={'Actions for ' + service.name} disabled={!!actionUnavailable} onchange={(event) => {
										const input = event.currentTarget;
										if (input.value) void select(service, input.value);
										input.value = '';
									}}>
										<option value="">Actions</option>
										{#each actions as option (option)}
											<option value={option}>{option[0].toUpperCase() + option.slice(1)}</option>
										{/each}
									</select>
								{/if}
							</div>
						</td>
					</tr>
				{/each}
			</tbody>
		</table>
	</div>
{/if}

<Dialog open={selected !== undefined} title={selected ? selected.name : 'Service'} onclose={close} locked={busy && action !== 'logs'}>
	{#if selected && action === 'logs'}
		<State loading={busy} error={dialogError} empty={!logs ? 'No log entries available.' : undefined} />
		{#if logs}<pre class="logs">{logs}</pre>{/if}
		<div class="actions"><Button onclick={() => { onassist('Help diagnose the service ' + selected?.name + '. Ask me for any required log excerpts.'); close(); }}><Sparkles size={16} /> Troubleshoot with AI</Button></div>
	{:else if selected}
		<form class="form" onsubmit={(event) => { event.preventDefault(); void execute(); }}>
			<p>{action[0].toUpperCase() + action.slice(1)} <strong>{selected.name}</strong>?</p>
			{#if dialogError}<p class="inline-error" role="alert">{dialogError}</p>{/if}
			<div class="actions">
				<Button onclick={close} disabled={busy}>Cancel</Button>
				<Button type="submit" variant={['stop', 'disable'].includes(action) ? 'danger' : 'primary'} disabled={busy || !!actionUnavailable}>{busy ? 'Applying…' : 'Confirm'}</Button>
			</div>
		</form>
	{/if}
</Dialog>
