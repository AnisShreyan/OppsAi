<script lang="ts">
	import { onMount } from 'svelte';
	import { RefreshCw, Sparkles, Ellipsis, Box, Server, Network, SquareTerminal } from '@lucide/svelte';
	import { api, errorMessage, type Incident, type InventoryItem } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import ProcessDetail from './process-detail.svelte';
	import PodmanWorkerRepair from './podman-worker-repair.svelte';

	import { processes, running, issue, processKeyFor } from '../processes';

	let {
		processKey = '',
		compact = false,
		issuesOnly = false,
		workbench = false,
		onProjectRepair,
		aiConnected
	}: {
		processKey?: string;
		compact?: boolean;
		issuesOnly?: boolean;
		workbench?: boolean;
		onProjectRepair?: (path: string, evidence: string) => void;
		aiConnected: boolean;
	} = $props();
	let services = $state<InventoryItem[]>([]);
	let incidents = $state<Incident[]>([]);
	const currentItem = $derived(services.find((item) => processKeyFor(item) === processKey));

	function openItem(item: InventoryItem) {
		window.location.hash = 'processes/' + processKeyFor(item);
	}
	let scope = $state('');
	let error = $state('');
	let loading = $state(true);
	let filter = $state('');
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
		void load();
		if (processKey) return;
		const timer = setInterval(() => {
			if (!document.hidden && !loading) void load();
		}, 30000);
		return () => clearInterval(timer);
	});

</script>

{#if processKey}
	<a class="link" href="#processes">← All processes</a>
	<State {loading} {error} empty={!loading && !currentItem ? 'This process is no longer listed.' : undefined} retry={load} />
	{#if currentItem}
		<ProcessDetail item={currentItem} {incidents} {aiConnected} {onProjectRepair} refresh={load} />
	{/if}
{:else}
{#if workbench}
	<PodmanWorkerRepair />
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
								<button class="row inspect" onclick={() => openItem(service)}>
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
									<Button class="fix" onclick={() => openItem(service)}>
										<Sparkles size={16} />Fix with AI
									</Button>
								{:else if workbench}
									<span class="muted">Inspection only</span>
								{:else if issue(service)}
									<Button onclick={() => openItem(service)}>
										<Sparkles size={16} />Diagnose with AI
									</Button>
								{/if}
								<Button variant="ghost" aria-label={'Inspect ' + service.name} onclick={() => openItem(service)}>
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
{/if}
