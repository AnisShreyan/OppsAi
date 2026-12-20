<script lang="ts">
	import { onMount } from 'svelte';
	import { ArrowLeft, Folder, FolderOpen, Plus, ScanSearch, Sparkles, Boxes, Radio, ArrowUpRight } from '@lucide/svelte';
	import { APIError, api, errorMessage, formatDate, type Project, type ProjectSummary, type InventoryItem, type AIStatus } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';
	import State from './state.svelte';
	import Files from './files.svelte';
	import Terminal from './terminal.svelte';
	import Deployment from './project-deployment.svelte';
	import Workload from './project-workload.svelte';
	import Domain from './project-domain.svelte';
	import Health from './project-health.svelte';
	import ProjectDraft from './project-draft.svelte';

	let { onassist, ondirty, onleave, ai }: {
		onassist: (prompt: string) => void;
		ondirty: (dirty: boolean) => void;
		onleave: () => boolean;
		ai?: AIStatus;
	} = $props();
	let projects = $state<Project[]>([]);
	let project = $state<Project>();
	let discovered = $state<ProjectSummary[]>();
	const unregistered = $derived(discovered?.filter((item) => !projects.some((project) => project.path === item.path)));
	let loading = $state(true);
	let error = $state('');
	let inventory = $state<InventoryItem[]>([]);
	let inventoryError = $state('');
	let readingInventory = $state(false);
	let drafting = $state(false);
	const sections = [
		{ id: 'registered', name: 'Registered' },
		{ id: 'runtime', name: 'Running on VPS' },
		{ id: 'workspace', name: 'Workspace discovery' }
	] as const;
	let section = $state<(typeof sections)[number]['id']>('registered');
	let filter = $state('');
	const visibleInventory = $derived(inventory.filter((item) => [
		item.name, item.kind, item.stack, item.projectPath, ...(item.ports ?? [])
	].join(' ').toLowerCase().includes(filter.trim().toLowerCase())));
	let discoveryError = $state('');
	let scanning = $state(false);
	let dialog = $state(false);
	let busy = $state(false);
	let detail = $state('overview');
	let formError = $state('');
	const methods = [
		{ id: 'empty', label: 'Create empty project' },
		{ id: 'import', label: 'Import an existing directory' },
		{ id: 'clone', label: 'Clone a Git repository' }
	] as const;
	type Method = (typeof methods)[number]['id'];
	let method = $state<Method>();
	let name = $state('');
	let path = $state('');
	const directoryPattern = /^[a-zA-Z0-9][a-zA-Z0-9._\-]{0,63}$/.source;
	let repository = $state('');
	type Capabilities = Record<Method | 'deploy' | 'domains', boolean> & { workloads?: boolean; ai?: boolean };
	let capabilities = $state<Capabilities>();
	let capabilityError = $state('');
	let checkingCapabilities = $state(true);
	const creationAvailable = $derived(methods.some(({ id }) => capabilities?.[id]));
	const aiDraftAvailable = $derived(ai ? ai.connected : capabilities?.ai === true);
	const deploymentAvailable = $derived(capabilities?.deploy === true && project?.runtime === 'static');
	const workloadAvailable = $derived(capabilities?.workloads === true && project?.runtime !== 'static' && project?.runtime !== 'compose');
	const domainsAvailable = $derived(capabilities?.domains === true && (deploymentAvailable || workloadAvailable));
	const views = $derived(['overview', 'files', 'terminal', 'health',
		...(deploymentAvailable || workloadAvailable ? ['deployment'] : []), ...(domainsAvailable ? ['domain'] : [])]);

	async function load() {
		loading = true;
		error = '';
		try {
			projects = await api<Project[]>('/projects') ?? [];
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void load();
		void loadCapabilities();
		void readInventory();
		void scan();
	});

	async function loadCapabilities() {
		checkingCapabilities = true;
		capabilityError = '';
		try {
			capabilities = await api<Capabilities>('/projects/capabilities');
		} catch (cause) {
			capabilities = undefined;
			capabilityError = errorMessage(cause);
		} finally {
			checkingCapabilities = false;
		}
	}

	async function readInventory() {
		if (readingInventory) return;
		readingInventory = true;
		inventoryError = '';
		try {
			inventory = await api<InventoryItem[]>('/projects/inventory');
		} catch (cause) {
			inventoryError = errorMessage(cause);
		} finally {
			readingInventory = false;
		}
	}

	function discover() {
		section = 'workspace';
		void scan();
		void readInventory();
	}

	function projectCreated(value: Project) {
		drafting = false;
		project = value;
		detail = 'overview';
		void load();
		void scan();
	}

	function runtimeLabel(kind: string) {
		return ({ docker: 'Docker', podman: 'Managed Podman', listener: 'TCP listener', process: 'Process', systemd: 'systemd' } as Record<string, string>)[kind] ?? kind;
	}

	async function scan() {
		if (scanning) return;
		scanning = true;
		discoveryError = '';
		try {
			discovered = await api<ProjectSummary[]>('/projects/discover') ?? [];
		} catch (cause) {
			discoveryError = errorMessage(cause);
		} finally {
			scanning = false;
		}
	}

	function add(candidate?: ProjectSummary) {
		const selected = candidate ? 'import' : methods.find(({ id }) => capabilities?.[id])?.id;
		if (!selected || !capabilities?.[selected]) return;
		name = candidate?.name ?? '';
		path = candidate?.path ?? '';
		method = selected;
		repository = '';
		formError = '';
		dialog = true;
	}

	async function create() {
		if (busy || !method || !capabilities?.[method]) return;
		const selectedMethod = method;
		if (new TextEncoder().encode(name.trim()).byteLength > 100) {
			formError = 'Project names must be at most 100 bytes.';
			return;
		}
		busy = true;
		formError = '';
		try {
			project = await api<Project>('/projects', 'POST', { name, path, method: selectedMethod, ...(selectedMethod === 'clone' ? { repository } : {}) });
			detail = 'overview';
			dialog = false;
			await load();
			if (discovered) await scan();
		} catch (cause) {
			formError = errorMessage(cause);
			if (capabilities && cause instanceof APIError && cause.status === 501) capabilities[selectedMethod] = false;
		} finally {
			busy = false;
		}
	}

	async function open(selected: Project) {
		error = '';
		loading = true;
		try {
			project = await api<Project>('/projects/' + encodeURIComponent(selected.id));
			detail = 'overview';
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}
</script>

{#if project}
	<div class="toolbar">
		<Button variant="ghost" onclick={() => { if (onleave()) project = undefined; }}><ArrowLeft size={16} /> All projects</Button>
		<Button class="push" onclick={() => onassist('Help me administer the project ' + project?.name + ' at ' + project?.path + '.')}><Sparkles size={16} /> Project assistance</Button>
	</div>
	<section>
		<h2 class="project-heading">{project.name}</h2>
		<div class="tab-strip" aria-label="Project views">
			{#each views as view (view)}
				<Button variant="ghost" aria-pressed={detail === view} onclick={() => { if (detail !== view && onleave()) detail = view; }}>{view[0].toUpperCase() + view.slice(1)}</Button>
			{/each}
		</div>
		{#if detail === 'overview'}
			<dl class="detail-list panel detail-panel">
				<div><dt>Runtime</dt><dd>{project.runtime || 'Unknown'}</dd></div>
				<div><dt>Workspace path</dt><dd class="mono">{project.path}</dd></div>
				<div><dt>Registered</dt><dd>{formatDate(project.createdAt)}</dd></div>
			</dl>
			{#if project.runtime === 'compose'}<p class="support-note">Review the Compose file and setup steps in Files. This stack needs a separate Compose runtime.</p>
			{:else if !deploymentAvailable && !workloadAvailable}<p class="support-note">Deployment is unavailable for this project on this host.</p>{/if}
		{:else if detail === 'files'}
			<Files initialPath={project.path} {onassist} {ondirty} />
		{:else if detail === 'terminal'}
			<Terminal initialPath={project.path} />
		{:else if detail === 'health'}
			{#key project.id}<Health projectId={project.id} />{/key}
		{:else if detail === 'deployment' && deploymentAvailable}
			<Deployment projectId={project.id} />
		{:else if detail === 'deployment' && workloadAvailable}
			{#key project.id}<Workload projectId={project.id} />{/key}
		{:else if detail === 'domain' && domainsAvailable}
			{#key project.id}<Domain projectId={project.id} />{/key}
		{/if}
	</section>
{:else}
	<div class="project-banner">
		<div class="project-banner-copy">
			<span class="project-banner-icon"><Boxes size={23} /></span>
			<div><h2>VPS workspace</h2><p>Register projects, review active workloads, and deploy releases.</p></div>
		</div>
		<div class="actions">
			{#if aiDraftAvailable}
				<Button onclick={() => drafting = true}><Sparkles size={16} /> Create with AI</Button>
			{:else}
				<Button onclick={() => onassist('')}><Sparkles size={16} /> Connect AI</Button>
			{/if}
			<Button variant="primary" onclick={() => add()} disabled={!creationAvailable}><Plus size={17} /> Add project</Button>
		</div>
	</div>
	<div class="project-navigation">
		<div class="tab-strip" aria-label="Project sections">
			{#each sections as item (item.id)}
				<Button variant="ghost" aria-pressed={section === item.id} onclick={() => section = item.id}>
					{item.name}
					{#if item.id === 'registered' && !loading && !error}<span class="tab-count">{projects.length}</span>{/if}
					{#if item.id === 'runtime' && !readingInventory && !inventoryError}<span class="tab-count">{inventory.length}</span>{/if}
				</Button>
			{/each}
		</div>
		<Button onclick={discover} disabled={scanning}><ScanSearch size={17} /> Discover projects</Button>
	</div>
	{#if checkingCapabilities}
		<p class="support-note" role="status">Checking project capabilities…</p>
	{:else if capabilityError}
		<State error={capabilityError} retry={loadCapabilities} />
	{:else if !creationAvailable}
		<p class="support-note">Project registration is unavailable on this host.</p>
	{/if}
	{#if section === 'registered'}
		<State {loading} {error} empty={!projects.length ? 'No projects registered.' : undefined} retry={load} />
		{#if !loading && !error && projects.length}
			<ul class="project-grid">
				{#each projects as item (item.id)}
					{@const running = inventory.filter((workload) => workload.projectPath === item.path)}
					<li class="panel project-card">
						<div class="project-card-header">
							<span class="project-card-icon"><Folder size={19} /></span>
							<Button variant="ghost" class="icon-button" aria-label={'Open ' + item.name} onclick={() => open(item)}><ArrowUpRight size={18} /></Button>
						</div>
						<h3><button type="button" onclick={() => open(item)}>{item.name}</button></h3>
						<p class="mono muted">{item.path}</p>
						<div class="project-card-footer">
							<span class="connection">{item.runtime || 'Unknown runtime'}</span>
							{#if !inventoryError && running.length}<span class="connection connected"><i></i>{running.length} active</span>{/if}
							<span class="muted">{formatDate(item.createdAt)}</span>
						</div>
					</li>
				{/each}
			</ul>
		{/if}
	{:else if section === 'runtime'}
		<section class="runtime-section" aria-label="Running on VPS">
			<div class="section-heading">
				<div><h2>Detected workloads</h2><p class="muted">Docker and managed Podman containers, active systemd units, workspace processes, and visible TCP listeners.</p></div>
				<Button onclick={readInventory} disabled={readingInventory}><Radio size={16} /> Refresh inventory</Button>
			</div>
			{#if inventory.length}<input class="inventory-search" aria-label="Filter workloads" placeholder="Filter by name, project or port" bind:value={filter} />{/if}
			<State loading={readingInventory} error={inventoryError} empty={!visibleInventory.length ? (filter ? 'No workloads match the filter.' : 'No active workloads detected.') : undefined} />
			{#if !readingInventory && !inventoryError && visibleInventory.length}
				<div class="table-panel">
					<table>
						<thead><tr><th>Workload</th><th>Type / state</th><th>Project</th><th>Ports</th></tr></thead>
						<tbody>
							{#each visibleInventory as item}
								{@const registered = projects.find((entry) => entry.path === item.projectPath)}
								<tr>
									<td><strong>{item.name}</strong>{#if item.pid && item.kind !== 'process'}<div class="muted">PID {item.pid}</div>{/if}</td>
									<td>{runtimeLabel(item.kind)} <span class="muted">· {item.status}</span></td>
									<td>
										{#if registered}<button type="button" class="project-text-link" onclick={() => open(registered)}>{registered.name}</button>
										{:else}{item.projectPath || item.stack || '—'}{/if}
									</td>
									<td class="mono">{item.ports?.join(', ') || '—'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		</section>
	{:else}
		<section aria-labelledby="discovery-heading">
			<div class="section-heading"><div><h2 id="discovery-heading">Discovered projects</h2><p class="muted">Import existing folders from the configured workspace.</p></div></div>
			<State loading={scanning} error={discoveryError} empty={!unregistered?.length ? 'No unregistered projects were found.' : undefined} retry={scan} />
			{#if !scanning && !discoveryError && unregistered?.length}
				<ul class="panel discovery-list">
					{#each unregistered as item (item.path)}
						<li>
							<FolderOpen size={19} />
							<div><strong>{item.name}</strong><div class="mono muted">{item.path} · {item.runtime}</div></div>
							<Button class="push" onclick={() => add(item)} disabled={capabilities?.import !== true}>Import</Button>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/if}
{/if}

{#if drafting}<ProjectDraft open={drafting} onclose={() => drafting = false} oncreated={projectCreated} />{/if}

<Dialog open={dialog} title="Add project" onclose={() => { dialog = false; }} locked={busy}>
	<form class="form" onsubmit={(event) => { event.preventDefault(); void create(); }}>
		<label>Method
			<select bind:value={method}>
				{#each methods as { id, label } (id)}
					<option value={id} disabled={capabilities?.[id] !== true}>{label}</option>
				{/each}
			</select>
		</label>
		<label>Project name <input bind:value={name} required maxlength="100" /></label>
		<label>Project directory
			<input bind:value={path} required maxlength="64" pattern={directoryPattern} placeholder="my-project" />
		</label>
		{#if method === 'clone'}<label>HTTPS repository <input bind:value={repository} type="url" required placeholder="https://github.com/…" /></label>{/if}
		{#if formError}<p class="inline-error" role="alert">{formError}</p>{/if}
		<div class="actions">
			<Button onclick={() => dialog = false} disabled={busy}>Cancel</Button>
			<Button type="submit" variant="primary" disabled={busy || !method || capabilities?.[method] !== true}>{busy ? 'Adding…' : 'Add project'}</Button>
		</div>
	</form>
</Dialog>
