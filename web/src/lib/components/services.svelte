<script lang="ts">
	import { onMount } from 'svelte';
	import { RefreshCw, Sparkles, Ellipsis, Box, Server, Network, SquareTerminal } from '@lucide/svelte';
	import { APIError, api, errorMessage, type Incident, type InventoryItem } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	import Recovery from './incident-recovery.svelte';
	import { processes, running, issue, recoveryTarget } from '../processes';

	let {
		onassist,
		compact = false,
		issuesOnly = false,
		workbench = false,
		initialUnit,
		onrepair,
		aiConnected
	}: {
		onassist: (prompt: string) => void;
		compact?: boolean;
		issuesOnly?: boolean;
		workbench?: boolean;
		initialUnit?: string;
		onrepair?: (unit: string) => void;
		aiConnected: boolean;
	} = $props();
	let services = $state<InventoryItem[]>([]);
	let incidents = $state<Incident[]>([]);
	let reviewing = $state<Pick<Incident, 'id' | 'service'>>();
	let preparingRecovery = $state(false);
	let recoveryError = $state('');

	async function startRecovery(service: InventoryItem) {
		if (preparingRecovery || reviewing) return;
		if (!workbench && onrepair) {
			onrepair(service.name);
			return;
		}
		recoveryError = '';
		preparingRecovery = true;
		try {
			reviewing = recoveryTarget(service, incidents) ?? await api<Pick<Incident, 'id' | 'service'>>(
				'/services/' + encodeURIComponent(service.name) + '/recovery-incident', 'POST'
			);
		} catch (cause) {
			recoveryError = errorMessage(cause);
		} finally {
			preparingRecovery = false;
		}
	}
	let scope = $state('');
	let error = $state('');
	let notice = $state('');
	let loading = $state(true);
	let selected = $state<InventoryItem>();
	let action = $state('');
	let logs = $state('');
	let dialogError = $state('');
	let busy = $state(false);
	let filter = $state('');
	let actionUnavailable = $state('');
	const actions = ['start', 'stop', 'restart', 'enable', 'disable'];
	const problems = $derived(services.filter(issue));
	const visible = $derived(
		compact
			? (issuesOnly ? problems : services).slice(0, 6)
			: services.filter(
					(s) =>
						(!issuesOnly || issue(s)) && (!scope ||
							scope === s.kind ||
							scope === s.status ||
							(scope === 'running' && running(s)) ||
							(scope === 'container' && ['docker', 'podman'].includes(s.kind)) ||
							(scope === 'stopped' && ['inactive', 'exited', 'dead'].includes(s.status))) &&
						[s.name, s.status, s.kind, s.pid, s.projectPath, s.stack, ...(s.ports ?? [])]
							.join(' ')
							.toLowerCase()
							.includes(filter.trim().toLowerCase())
				)
	);
	let requestID = 0;
	let loadID = 0;

	async function load() {
		const current = ++loadID;
		loading = !services.length;
		error = '';
		const [units, inventory, alerts] = await Promise.allSettled([
			api<InventoryItem[]>('/services'),
			api<InventoryItem[]>('/projects/inventory'),
			api<Incident[]>('/incidents')
		]);
		if (current !== loadID) return;
		services = processes(
			units.status === 'fulfilled' ? (units.value ?? []) : [],
			inventory.status === 'fulfilled' ? (inventory.value ?? []) : []
		);
		incidents = alerts.status === 'fulfilled' ? (alerts.value ?? []) : [];
		error = [units, inventory, alerts]
			.flatMap((result) => (result.status === 'rejected' ? [errorMessage(result.reason)] : []))
			.join(' ');
		loading = false;
	}

	onMount(() => {
		void load().then(() => {
			if (!workbench || !initialUnit || !aiConnected) return;
			const unit = services.find((entry) => entry.name === initialUnit && entry.kind === 'systemd' && entry.manageable && entry.status === 'failed');
			if (unit) void startRecovery(unit);
			else recoveryError = 'The selected service is no longer reported as a failed manageable unit.';
		});
		const timer = setInterval(() => {
			if (!document.hidden && !loading && !selected && !reviewing && !busy) void load();
		}, 30000);
		return () => clearInterval(timer);
	});

	async function select(service: InventoryItem, operation: string) {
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

{#if workbench}
	<section class="card">
		<h3>Investigate and repair process issues</h3>
		<p class="muted">Select an issue to inspect its status and available logs. For a failed managed service, choose a Codex model and reasoning effort, generate a plan from current service evidence, then approve and verify any restart.</p>
	</section>
{/if}
<section class="card processes" class:issues={issuesOnly}>
	<div class="bar head">
		<h3>
			{workbench ? 'Detected issues' : issuesOnly ? 'Process health' : 'Processes'}
			{#if problems.length}<span class="tag warn">{problems.length} {problems.length === 1 ? 'issue' : 'issues'}</span>{/if}
		</h3>
		{#if compact}<a class="link" href="#processes">
				View all {!issuesOnly && services.length ? '(' + services.length + ')' : ''}
			</a>
		{:else if !loading && !error}<span class="tag mint">{services.filter(running).length} running</span>{/if}
	</div>
	{#if !compact}
		<div class="toolbar">
			<input bind:value={filter} type="search" placeholder="Search name, port or PID…" aria-label="Search processes" />
			<select bind:value={scope} aria-label="Filter processes">
				<option value="">All processes</option>
				{#each ['running', 'failed', 'stopped', 'systemd', 'container', 'process', 'listener'] as value}<option {value}>
						{value === 'systemd' ? value : value[0].toUpperCase() + value.slice(1)}
					</option>{/each}
			</select>
			<Button onclick={load} disabled={loading} aria-label="Refresh processes"><RefreshCw size={16} /></Button>
		</div>
	{/if}
	{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
	{#if actionUnavailable}<p class="support-note">{actionUnavailable}</p>{/if}
	<State
		{loading}
		{error}
		empty={!visible.length
			? issuesOnly
				? 'No failed or stopped processes reported.'
				: 'No matching processes.'
			: undefined}
		retry={load}
	/>
	{#if visible.length}
		<div class="scroll">
			<table>
				<thead>
					<tr>
						<th>Name</th><th>Status</th>{#if !issuesOnly}<th>PID</th><th>Ports</th>{/if}<th>
							<span class="sr-only">Actions</span>
						</th>
					</tr>
				</thead>
				<tbody>
					{#each visible as service}
						{@const canRepair = service.kind === 'systemd' && service.manageable && service.status === 'failed'}
						{@const Icon =
							service.kind === 'listener'
								? Network
								: service.kind === 'systemd'
									? Server
									: service.kind === 'process'
										? SquareTerminal
										: Box}
						<tr>
							<td>
								<button class="row inspect" onclick={() => select(service, 'details')}>
									<span class={'tile ' + service.kind}><Icon size={21} /></span>
									<span>
										<b>{service.name}</b><small>
											{service.kind}{service.projectPath ? ' · ' + service.projectPath : ''}
										</small>
									</span>
								</button>
							</td>
							<td>
								<span class="status" class:bad={issue(service)} class:ok={running(service)}>
									<i class="dot"></i>{service.status}
								</span>
							</td>
							{#if !issuesOnly}<td>{service.pid || '—'}</td><td class="ports">{service.ports?.join(', ') || '—'}</td>{/if}
							<td>
								{#if canRepair}
									<Button class="fix" disabled={preparingRecovery || (workbench && !!reviewing)} onclick={() => aiConnected ? startRecovery(service) : (recoveryError = 'Connect Codex in the AI settings, then retry service recovery.')}>
										<Sparkles size={16} />Fix with AI
									</Button>
								{:else if workbench}
									<span class="muted">Inspection only</span>
								{:else if issue(service)}
									<Button onclick={() => onassist('Diagnose ' + service.name + '. Current status: ' + service.status + '. Ask for redacted logs if needed.')}>
										<Sparkles size={16} />Diagnose with AI
									</Button>
								{/if}
								<Button variant="ghost" aria-label={'Inspect ' + service.name} onclick={() => select(service, 'details')}>
									<Ellipsis size={16} />
								</Button>
							</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
</section>

{#if recoveryError}<p class="inline-error" role="alert">{recoveryError}</p>{/if}

{#if reviewing}
	{#if workbench}
		{@const incident = incidents.find((entry) => entry.id === reviewing?.id)}
		<section class="card" aria-label="Retrieved service evidence">
			<h3>Retrieved service evidence</h3>
			<p>{incident?.summary || 'The management agent reported the unit as failed.'}</p>
			<Button onclick={() => {
				const unit = services.find((entry) => entry.name === reviewing?.service && entry.kind === 'systemd');
				if (unit) void select(unit, 'logs');
			}}>Inspect service logs</Button>
			<p class="muted">Logs are available for your review. The AI diagnosis uses the agent’s structured service state.</p>
		</section>
	{/if}
	<Recovery
		inline={workbench}
		incident={reviewing}
		{aiConnected}
		diagnose
		onclose={() => (reviewing = undefined)}
		onverified={() => void load()}
	/>
{/if}

<Dialog
	open={selected !== undefined}
	title={selected ? selected.name : 'Service'}
	onclose={close}
	locked={busy && action !== 'logs'}
>
	{#if selected && action === 'logs'}
		<State loading={busy} error={dialogError} empty={!logs ? 'No log entries available.' : undefined} />
		{#if logs}<pre class="logs">{logs}</pre>{/if}
		<div class="actions">
			<Button
				onclick={() => {
					onassist('Help diagnose the service ' + selected?.name + '. Ask me for any required log excerpts.');
					close();
				}}
			>
				<Sparkles size={16} /> Troubleshoot with AI
			</Button>
		</div>
	{:else if selected && action === 'details'}
		{@const item = selected}
		<dl class="detail-list">
			<div>
				<dt>Status</dt>
				<dd>{item.status}</dd>
			</div>
			<div>
				<dt>Source</dt>
				<dd>{item.kind}</dd>
			</div>
			<div>
				<dt>Process ID</dt>
				<dd>{item.pid || '—'}</dd>
			</div>
			<div>
				<dt>Ports</dt>
				<dd>{item.ports?.join(', ') || '—'}</dd>
			</div>
			{#if item.projectPath || item.stack}<div>
					<dt>Workspace / stack</dt>
					<dd>{item.projectPath || item.stack}</dd>
				</div>{/if}
			{#if item.kind === 'systemd' && item.enabled != null}<div>
					<dt>Startup</dt>
					<dd>{item.enabled ? 'Enabled' : 'Disabled'}</dd>
				</div>{/if}
			<div>
				<dt>CPU / Memory</dt>
				<dd>Unavailable per process</dd>
			</div>
		</dl>
		{#if !item.manageable}<p class="muted">Inspection only</p>{/if}
		<div class="actions">
			{#if item.manageable}
				<Button onclick={() => select(item, 'logs')}>Logs</Button>
				<select
					aria-label={'Actions for ' + item.name}
					disabled={!!actionUnavailable}
					onchange={(event) => {
						if (event.currentTarget.value) void select(item, event.currentTarget.value);
					}}
				>
					<option value="">Actions</option>
					{#each actions as option}<option value={option}>{option[0].toUpperCase() + option.slice(1)}</option>{/each}
				</select>
			{/if}
			<Button
				onclick={() => {
					close();
					onassist(
						'Help diagnose ' +
							item.kind +
							' ' +
							item.name +
							' (status ' +
							item.status +
							', PID ' +
							(item.pid || 'unknown') +
							', ports ' +
							(item.ports?.join(', ') || 'unknown') +
							'). Suggest read-only checks.'
					);
				}}
			>
				<Sparkles size={16} />{aiConnected ? 'Ask Codex' : 'Connect Codex'}
			</Button>
		</div>
	{:else if selected}
		<form
			class="form"
			onsubmit={(event) => {
				event.preventDefault();
				void execute();
			}}
		>
			<p>{action[0].toUpperCase() + action.slice(1)} <strong>{selected.name}</strong>?</p>
			{#if dialogError}<p class="inline-error" role="alert">{dialogError}</p>{/if}
			<div class="actions">
				<Button onclick={close} disabled={busy}>Cancel</Button>
				<Button
					type="submit"
					variant={['stop', 'disable'].includes(action) ? 'danger' : 'primary'}
					disabled={busy || !!actionUnavailable}
				>
					{busy ? 'Applying…' : 'Confirm'}
				</Button>
			</div>
		</form>
	{/if}
</Dialog>
