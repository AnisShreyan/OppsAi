<script lang="ts">
	import { onMount } from 'svelte';
	import { ArrowLeft, Folder, FolderOpen, Plus, ScanSearch, Sparkles } from '@lucide/svelte';
	import { api, errorMessage, formatDate, type Project, type ProjectSummary } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';
	import State from './state.svelte';
	import Files from './files.svelte';
	import Terminal from './terminal.svelte';
	import Deployment from './project-deployment.svelte';
	import Health from './project-health.svelte';

	let { onassist }: { onassist: (prompt: string) => void } = $props();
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
	let method = $state('empty');
	let name = $state('');
	let path = $state('');
	const directoryPattern = /^[a-zA-Z0-9][a-zA-Z0-9._\-]{0,63}$/.source;
	let repository = $state('');
	type Capabilities = { clone: boolean; deploy: boolean };
	let capabilities = $state<Capabilities>();
	const deploymentAvailable = $derived(capabilities?.deploy === true && project?.runtime === 'static');
	const views = $derived(deploymentAvailable ? ['overview', 'files', 'terminal', 'health', 'deployment'] : ['overview', 'files', 'terminal', 'health']);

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
		void api<Capabilities>('/projects/capabilities').then((result) => { capabilities = result; }).catch(() => {});
	});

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
		name = candidate?.name ?? '';
		path = candidate?.path ?? '';
		method = candidate ? 'import' : 'empty';
		repository = '';
		formError = '';
		dialog = true;
	}

	async function create() {
		busy = true;
		formError = '';
		try {
			project = await api<Project>('/projects', 'POST', { name, path, method, ...(method === 'clone' ? { repository } : {}) });
			detail = 'overview';
			dialog = false;
			await load();
			if (discovered) await scan();
		} catch (cause) {
			formError = errorMessage(cause);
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
		<Button variant="ghost" onclick={() => project = undefined}><ArrowLeft size={16} /> All projects</Button>
		<Button class="push" onclick={() => onassist('Help me administer the project ' + project?.name + ' at ' + project?.path + '.')}><Sparkles size={16} /> Project assistance</Button>
	</div>
	<section>
		<h2 class="project-heading">{project.name}</h2>
		<div class="tab-strip" aria-label="Project views">
			{#each views as view (view)}
				<Button variant="ghost" aria-pressed={detail === view} onclick={() => detail = view}>{view[0].toUpperCase() + view.slice(1)}</Button>
			{/each}
		</div>
		{#if detail === 'overview'}
			<dl class="detail-list panel detail-panel">
				<div><dt>Runtime</dt><dd>{project.runtime || 'Unknown'}</dd></div>
				<div><dt>Workspace path</dt><dd class="mono">{project.path}</dd></div>
				<div><dt>Registered</dt><dd>{formatDate(project.createdAt)}</dd></div>
			</dl>
			{#if !deploymentAvailable}<p class="support-note">Snapshot deployment is available only for static projects on configured hosts.</p>{/if}
			<p class="support-note">Environment variables, custom domains and SSL controls are unavailable in this build.</p>
		{:else if detail === 'files'}
			<Files initialPath={project.path} {onassist} />
		{:else if detail === 'terminal'}
			<Terminal initialPath={project.path} />
		{:else if detail === 'health'}
			{#key project.id}<Health projectId={project.id} />{/key}
		{:else if detail === 'deployment' && deploymentAvailable}
			<Deployment projectId={project.id} />
		{/if}
	</section>
{:else}
	<div class="toolbar">
		<Button onclick={scan} disabled={scanning || loading}><ScanSearch size={17} /> Discover projects</Button>
		<Button class="push" onclick={() => onassist('Help me plan a new project on this VPS. Ask for the intended runtime and requirements.')}><Sparkles size={16} /> Plan with AI</Button>
		<Button variant="primary" onclick={() => add()}><Plus size={17} /> Add project</Button>
	</div>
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
							<Button class="push" onclick={() => add(item)}>Import</Button>
						</li>
					{/each}
				</ul>
			{/if}
		</section>
	{/if}
{/if}

<Dialog open={dialog} title="Add project" onclose={() => { if (!busy) dialog = false; }}>
	<form class="form" onsubmit={(event) => { event.preventDefault(); void create(); }}>
		<label>Method
			<select bind:value={method}>
				<option value="empty">Create empty project</option>
				<option value="import">Import an existing directory</option>
				<option value="clone" disabled={!capabilities?.clone}>Clone a Git repository</option>
			</select>
		</label>
		{#if !capabilities?.clone}<p class="support-note">Git clone is unavailable. Create a project, then upload files from its Files tab.</p>{/if}
		<label>Project name <input bind:value={name} required maxlength="120" /></label>
		<label>Project directory
			<input bind:value={path} required maxlength="64" pattern={directoryPattern} placeholder="my-project" />
		</label>
		{#if method === 'clone'}<label>HTTPS repository <input bind:value={repository} type="url" required placeholder="https://github.com/…" /></label>{/if}
		{#if formError}<p class="inline-error" role="alert">{formError}</p>{/if}
		<div class="actions">
			<Button onclick={() => dialog = false} disabled={busy}>Cancel</Button>
			<Button type="submit" variant="primary" disabled={busy}>{busy ? 'Adding…' : 'Add project'}</Button>
		</div>
	</form>
</Dialog>
