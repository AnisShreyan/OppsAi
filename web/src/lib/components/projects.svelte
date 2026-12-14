<script lang="ts">
	import { onMount } from 'svelte';
	import { ArrowLeft, Folder, FolderOpen, Plus, ScanSearch, Sparkles } from '@lucide/svelte';
	import { APIError, api, errorMessage, formatDate, type Project, type ProjectSummary } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';
	import State from './state.svelte';
	import Files from './files.svelte';
	import Terminal from './terminal.svelte';
	import Deployment from './project-deployment.svelte';
	import Workload from './project-workload.svelte';
	import Domain from './project-domain.svelte';
	import Health from './project-health.svelte';

	let { onassist, ondirty, onleave }: {
		onassist: (prompt: string) => void;
		ondirty: (dirty: boolean) => void;
		onleave: () => boolean;
	} = $props();
	let projects = $state<Project[]>([]);
	let project = $state<Project>();
	let discovered = $state<ProjectSummary[]>();
	const unregistered = $derived(discovered?.filter((item) => !projects.some((project) => project.path === item.path)));
	let loading = $state(true);
	let error = $state('');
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
	type Capabilities = Record<Method | 'deploy' | 'domains', boolean> & { workloads?: boolean };
	let capabilities = $state<Capabilities>();
	let capabilityError = $state('');
	let checkingCapabilities = $state(true);
	const creationAvailable = $derived(methods.some(({ id }) => capabilities?.[id]));
	const deploymentAvailable = $derived(capabilities?.deploy === true && project?.runtime === 'static');
	const workloadAvailable = $derived(capabilities?.workloads === true && project?.runtime !== 'static');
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

	async function scan() {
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
			{#if !deploymentAvailable && !workloadAvailable}<p class="support-note">Deployment is unavailable for this project on this host.</p>{/if}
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
	<div class="toolbar">
		<Button onclick={scan} disabled={scanning || loading}><ScanSearch size={17} /> Discover projects</Button>
		<Button class="push" onclick={() => onassist('Help me plan a new project on this VPS. Ask for the intended runtime and requirements.')}><Sparkles size={16} /> Plan with AI</Button>
		<Button variant="primary" onclick={() => add()} disabled={!creationAvailable}><Plus size={17} /> Add project</Button>
	</div>
	{#if checkingCapabilities}
		<p class="support-note" role="status">Checking project capabilities…</p>
	{:else if capabilityError}
		<State error={capabilityError} retry={loadCapabilities} />
	{:else if !creationAvailable}
		<p class="support-note">Project registration is unavailable on this host.</p>
	{/if}
	<State {loading} {error} empty={!projects.length ? 'No projects registered.' : undefined} retry={load} />
	{#if !loading && !error && projects.length}
		<div class="table-panel">
			<table>
				<thead><tr><th>Project</th><th>Runtime</th><th>Workspace path</th><th>Registered</th></tr></thead>
				<tbody>
					{#each projects as item (item.id)}
						<tr>
							<td><Button variant="ghost" class="table-link" onclick={() => open(item)}><Folder size={17} />{item.name}</Button></td>
							<td>{item.runtime || 'Unknown'}</td>
							<td class="mono">{item.path}</td>
							<td>{formatDate(item.createdAt)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{/if}
	{#if scanning || discoveryError || discovered}
		<section class="section" aria-labelledby="discovery-heading">
			<div class="section-heading"><h2 id="discovery-heading">Discovered projects</h2></div>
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
