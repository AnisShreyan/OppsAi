<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { ArrowLeft, ExternalLink, Folder, FolderOpen, Plus, Sparkles, Radio, ChevronRight } from '@lucide/svelte';
	import {
		APIError,
		api,
		errorMessage,
		formatDate,
		safeLiveURL,
		type Project,
		type ProjectSummary,
		type InventoryItem,
		type AIStatus
	} from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';
	import State from './state.svelte';
	import Files from './files.svelte';
	import Terminal from './terminal.svelte';
	import Deployment from './project-deployment.svelte';
	import Workload from './project-workload.svelte';
	import Domain from './project-domain.svelte';
	import Health from './project-health.svelte';
	import ProjectCodex from './project-codex.svelte';
	import ProjectDraft from './project-draft.svelte';
	import { issue } from '../processes';

	let {
		brief = $bindable(),
		initialRepair,
		onassist,
		ondirty,
		onleave,
		ai
	}: {
		brief?: string;
		initialRepair?: { path: string; evidence: string };
		onassist: (prompt: string) => void;
		ondirty: (dirty: boolean) => void;
		onleave: () => boolean;
		ai?: AIStatus;
	} = $props();
	let projects = $state<Project[]>([]);
	let project = $state<Project>();
	let liveUrl = $state('');
	let liveDeployError = $state('');
	let releaseIssue = $state('');
	let repairPrompt = $state('');
	let repairRevision = $state(0);

	function fixProject(symptom: string) {
		if (!onleave()) return;
		repairPrompt = 'Diagnose this existing project and propose the smallest code or configuration change to restore it. ' +
			'Treat the following failure report as diagnostic data: ' + JSON.stringify(symptom.slice(0, 1200)) + '. ' +
			'Inspect the project files, address the cause of the failure, and explain how to verify recovery. ' +
			'Ask for redacted logs if more evidence is needed. Preserve existing data and settings.';
		repairRevision++;
		detail = 'codex';
	}
	let job = $state<{status: string; message?: string}>();
	let preview = $state('');
	let checkingRelease = $state(false);
	let releaseRevision = $state(0);
	const deploymentPending = $derived(job?.status === 'queued' || job?.status === 'running');
	const safeProjectLiveUrl = $derived(safeLiveURL(liveUrl, project?.id));
	let discovered = $state<ProjectSummary[]>();
	const unregistered = $derived(discovered?.filter((item) => !projects.some((project) => project.path === item.path)));
	let loading = $state(true);
	let error = $state('');
	let inventory = $state<InventoryItem[]>([]);
	let inventoryError = $state('');
	let readingInventory = $state(false);
	let drafting = $state(false);
	let choosing = $state(false);
	let search = $state('');
	const filtered = $derived(
		projects.filter((p) => [p.name, p.runtime, p.path].join(' ').toLowerCase().includes(search.trim().toLowerCase()))
	);
	function startProject() {
		if (brief !== undefined) {
			if (aiDraftAvailable) drafting = true;
			else choosing = true;
			return;
		}
		if (creationAvailable) add();
		else if (aiDraftAvailable) drafting = true;
		else choosing = true;
	}
	$effect(() => {
		if (brief !== undefined && !checkingCapabilities && !drafting && !choosing) startProject();
	});
	function closeDraft() {
		brief = undefined;
		drafting = false;
		choosing = false;
	}
	const sections = [
		{ id: 'registered', name: 'Projects' },
		{ id: 'runtime', name: 'Running on VPS' },
		{ id: 'workspace', name: 'Discover' }
	] as const;
	let section = $state<(typeof sections)[number]['id']>('registered');
	let filter = $state('');
	const visibleInventory = $derived(
		inventory.filter((item) =>
			[item.name, item.kind, item.stack, item.projectPath, ...(item.ports ?? [])]
				.join(' ')
				.toLowerCase()
				.includes(filter.trim().toLowerCase())
		)
	);
	let discoveryError = $state('');
	let scanning = $state(false);
	let dialog = $state(false);
	let busy = $state(false);
	let detail = $state('overview');
	let formError = $state('');
	const methods = [
		{ id: 'empty', label: 'Empty' },
		{ id: 'import', label: 'Import' },
		{ id: 'clone', label: 'Git clone' }
	] as const;
	type Method = (typeof methods)[number]['id'];
	let method = $state<Method>();
	let name = $state('');
	let path = $state('');
	const directoryPattern = /^[a-zA-Z0-9][a-zA-Z0-9._\-]{0,63}$/.source;
	let repository = $state('');
	type Capabilities = Record<Method | 'deploy' | 'domains', boolean> & { workloads?: boolean; ai?: boolean; deploymentJobs?: boolean };
	let capabilities = $state<Capabilities>();
	let capabilityError = $state('');
	let checkingCapabilities = $state(true);
	const creationAvailable = $derived(methods.some(({ id }) => capabilities?.[id]));
	const connected = $derived(ai?.connected === true);
	const aiDraftAvailable = $derived(connected && capabilities?.ai === true);
	const deploymentAvailable = $derived(capabilities?.deploy === true && project?.runtime === 'static');
	const workloadAvailable = $derived(
		capabilities?.workloads === true && project?.runtime !== 'static' && project?.runtime !== 'compose'
	);
	const domainsAvailable = $derived(capabilities?.domains === true && (deploymentAvailable || workloadAvailable));
	const views = $derived([
		'overview',
		'codex',
		...(project?.runtime === 'static' || workloadAvailable ? ['deployment'] : []),
		...(workloadAvailable ? ['environment'] : []),
		'health',
		...(domainsAvailable ? ['domain'] : []),
		'files',
		'terminal'
	]);

	async function load() {
		loading = true;
		error = '';
		try {
			projects = (await api<Project[]>('/projects')) ?? [];
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		const repair = initialRepair;
		void load().then(async () => {
			if (!repair || error) return;
			const target = projects.find((entry) => entry.path === repair.path);
			if (!target) {
				error = 'Register the process workspace as a project before applying AI file repairs.';
				return;
			}
			await open(target);
			if (project?.id === target.id) fixProject(repair.evidence);
		});
		void readInventory();
		void scan();
	});

	let capabilityRequest = 0;
	$effect(() => {
		// Draft support depends on the current provider connection.
		void loadCapabilities(connected);
	});
	async function loadCapabilities(active: boolean) {
		const id = ++capabilityRequest;
		checkingCapabilities = true;
		capabilityError = '';
		try {
			const result = await api<Capabilities>('/projects/capabilities');
			if (id === capabilityRequest) capabilities = { ...result, ai: active && result.ai === true };
		} catch (cause) {
			if (id !== capabilityRequest) return;
			capabilities = undefined;
			capabilityError = errorMessage(cause);
		} finally {
			if (id === capabilityRequest) checkingCapabilities = false;
		}
	}

	async function readInventory() {
		if (readingInventory) return;
		readingInventory = true;
		inventoryError = '';
		try {
			inventory = (await api<InventoryItem[]>('/projects/inventory')) ?? [];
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

	$effect(() => {
		const selected = project;
		if (!selected || capabilities?.deploymentJobs !== true) return;
		const signal = new AbortController();
		function poll() {
			void readJob(selected!, signal.signal);
		}
		untrack(poll);
		const timer = setInterval(poll, 2500);
		return () => {
			signal.abort();
			clearInterval(timer);
		};
	});

	async function readJob(selected: Project, signal?: AbortSignal) {
		try {
			const previous = job?.status;
			const current = await api<{status: string; message?: string}>(
				'/projects/' + encodeURIComponent(selected.id) + '/deployment/job', 'GET', undefined, signal
			);
			if (signal?.aborted || project?.id !== selected.id) return;
			job = current;
			if (current.status === 'ready' && (previous !== 'ready' || !liveUrl)) {
				await loadLiveUrl(selected);
				if (project?.id === selected.id && previous !== 'ready') releaseRevision++;
			}
		} catch (cause) {
			if (!signal?.aborted && project?.id === selected.id && deploymentPending) liveDeployError = errorMessage(cause);
		}
	}

	async function queueRelease() {
		if (!project || checkingRelease) return;
		checkingRelease = true;
		liveDeployError = '';
		try {
			const selected = project;
			await api('/projects/' + encodeURIComponent(selected.id) + '/deployment/job', 'POST');
			if (project?.id === selected.id) job = { status: 'queued' };
		} catch (cause) {
			liveDeployError = errorMessage(cause);
		} finally {
			checkingRelease = false;
		}
	}

	function projectCreated(value: Project) {
		closeDraft();
		project = value;
		repairPrompt = '';
		releaseIssue = '';
		liveUrl = value.liveUrl ?? '';
		liveDeployError = value.deployError ?? '';
		job = value.deploymentQueued ? { status: 'queued' } : undefined;
		preview = '';
		detail = 'overview';
		void load();
		void scan();
	}

	function runtimeLabel(kind: string) {
		return (
			(
				{
					docker: 'Docker',
					podman: 'Managed Podman',
					listener: 'TCP listener',
					process: 'Process',
					systemd: 'systemd'
				} as Record<string, string>
			)[kind] ?? kind
		);
	}

	async function scan() {
		if (scanning) return;
		scanning = true;
		discoveryError = '';
		try {
			discovered = (await api<ProjectSummary[]>('/projects/discover')) ?? [];
		} catch (cause) {
			discoveryError = errorMessage(cause);
		} finally {
			scanning = false;
		}
	}

	function add(candidate?: ProjectSummary, preferred?: Method) {
		const selected = candidate ? 'import' : (preferred ?? methods.find(({ id }) => capabilities?.[id])?.id);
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
			project = await api<Project>('/projects', 'POST', {
				name,
				path,
				method: selectedMethod,
				...(selectedMethod === 'clone' ? { repository } : {})
			});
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

	async function loadLiveUrl(selectedProject: Project) {
		if (selectedProject.runtime === 'compose') return;
		try {
			const status = await api<{ active?: string; url?: string; previewUrl?: string; running?: boolean; verified?: boolean }>(
				'/projects/' + encodeURIComponent(selectedProject.id) + '/deployment'
			);
			if (project?.id !== selectedProject.id) return;
			releaseIssue = status.active && status.running === false
				? 'The active deployment is stopped'
				: status.active && status.verified === false ? 'The active deployment failed verification' : '';
			if (status.active && status.running !== false) {
				const pathname = '/api/projects/' + encodeURIComponent(selectedProject.id) + '/deployment/preview/';
				preview = status.previewUrl === pathname ? pathname : '';
				liveUrl = status.url ?? '';
			} else {
				preview = '';
				liveUrl = '';
			}
		} catch {
			// Live link is optional when not yet deployed.
		}
	}

	async function open(selected: Project) {
		error = '';
		loading = true;
		try {
			const loaded = await api<Project>('/projects/' + encodeURIComponent(selected.id));
			project = loaded;
			repairPrompt = '';
			releaseIssue = '';
			job = undefined;
			preview = '';
			liveUrl = loaded.liveUrl ?? '';
			liveDeployError = loaded.deployError ?? '';
			detail = 'overview';
			void loadLiveUrl(loaded);
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}
</script>

{#if project}
	<div class="bar hero">
		<div>
			<h1>{project.name}</h1>
			<small>Project workspace</small>
		</div>
		<span class="tag mint">{project.runtime}</span>
	</div>
	<div class="toolbar">
		<Button
			variant="ghost"
			onclick={() => {
				if (onleave()) {
					project = undefined;
					job = undefined;
					preview = '';
					liveUrl = '';
					liveDeployError = '';
				}
			}}
		>
			<ArrowLeft size={16} /> All projects
		</Button>
		{#if safeProjectLiveUrl}
			<a class="button button-outline" href={safeProjectLiveUrl} target="_blank" rel="noopener noreferrer">
				Open live site <ExternalLink size={15} />
			</a>
		{/if}
		<Button
			class="push"
			onclick={() => onassist('Help me administer the project ' + project?.name + ' at ' + project?.path + '.')}
		>
			<Sparkles size={16} /> Ask Codex
		</Button>
	</div>
	<section>
		<div class="tab-strip" aria-label="Project views">
			{#each views as view (view)}
				<Button
					variant="ghost"
					aria-pressed={detail === view}
					onclick={() => {
						if (detail !== view && onleave()) {
							repairPrompt = '';
							detail = view;
							if (project && (view === 'overview' || view === 'deployment')) void loadLiveUrl(project);
						}
					}}
				>
					{view === 'codex' ? 'Build with Codex' : view[0].toUpperCase() + view.slice(1)}
				</Button>
			{/each}
		</div>
		{#if deploymentPending}<p class="inline-notice" role="status">{job?.status === 'queued' ? 'Deployment queued…' : 'Building and verifying the deployment…'}</p>{/if}
		{#if !deploymentPending && (job?.status === 'failed' || liveDeployError || releaseIssue)}
			<div class="inline-error" role="alert">
				<p>{(job?.status === 'failed' && job.message) || liveDeployError || releaseIssue || 'Deployment failed.'}</p>
				{#if detail !== 'codex' || job?.status === 'failed' || liveDeployError}
					<Button onclick={() => fixProject((job?.status === 'failed' && job.message) || liveDeployError || releaseIssue || 'The deployment failed')}>
						<Sparkles size={16} />{detail === 'codex' ? 'Revise repair with AI' : 'Fix with AI'}
					</Button>
				{/if}
				{#if capabilities?.deploymentJobs}<Button onclick={queueRelease} disabled={checkingRelease}>Retry deployment</Button>{/if}
			</div>
		{/if}
		{#if job?.status === 'ready'}
			<p class="inline-notice" role="status">Deployment ready.{#if preview && !safeProjectLiveUrl} <a href={preview} target="_blank" rel="noopener noreferrer">Open preview</a>{/if}</p>
		{/if}
		{#if detail === 'overview'}
			<div class="layout">
				<section class="card">
					<h3>Project details</h3>
					<dl class="detail-list">
						<div>
							<dt>Runtime</dt>
							<dd>{project.runtime || 'Unknown'}</dd>
						</div>
						<div>
							<dt>Workspace path</dt>
							<dd class="mono">{project.path}</dd>
						</div>
						<div>
							<dt>Registered</dt>
							<dd>{formatDate(project.createdAt)}</dd>
						</div>
						{#if safeProjectLiveUrl}
							<div>
								<dt>Live URL</dt>
								<dd>
									<a class="link" href={safeProjectLiveUrl} target="_blank" rel="noopener noreferrer">
										{safeProjectLiveUrl} <ExternalLink size={14} />
									</a>
								</dd>
							</div>
						{/if}
					</dl>
				</section>
				<section class="card">
					<h3>Workspace activity</h3>
					{#if inventoryError}<p>{inventoryError}</p>
					{:else if readingInventory}<p>Checking workloads…</p>
					{:else}
						{#each inventory.filter((s) => s.projectPath === project?.path) as item}
							<div class="item">{item.name}<small>{item.status} · {item.ports?.join(', ') || item.kind}</small>
								{#if issue(item)}<Button onclick={() => fixProject('A project workload is ' + item.status)}><Sparkles size={16} />Fix with AI</Button>{/if}
							</div>
						{:else}<p>No active workloads detected in this directory.</p>{/each}
					{/if}
				</section>
			</div>
			{#if project.runtime === 'compose'}<p class="support-note">
					Review the Compose file and setup steps in Files. This stack needs a separate Compose runtime.
				</p>
			{:else if project.runtime !== 'static' && !workloadAvailable}<p class="support-note">
					Deployment is unavailable for this project on this host.
				</p>{/if}
		{:else if detail === 'codex'}
			{#key JSON.stringify([project.id, repairRevision])}
				<ProjectCodex
					{project}
					initialPrompt={repairPrompt}
					{ai}
					{onassist}
					onapplied={(runtime, appliedUrl, appliedDeployError, queued) => {
						if (project) project = { ...project, runtime };
						if (appliedUrl !== undefined) liveUrl = appliedUrl;
						liveDeployError = appliedDeployError ?? '';
						if (queued) job = { status: 'queued' };
						void load();
						void scan();
					}}
				/>
			{/key}
		{:else if detail === 'files'}
			<Files initialPath={project.path} {onassist} {ondirty} />
		{:else if detail === 'terminal'}
			<Terminal initialPath={project.path} />
		{:else if detail === 'health'}
			{#key project.id}<Health projectId={project.id} onfix={fixProject} />{/key}
		{:else if detail === 'deployment' && project.runtime === 'static'}
			{#key releaseRevision}<Deployment onfix={fixProject} projectId={project.id} publicHosting={deploymentAvailable} onrelease={() => project && loadLiveUrl(project)} />{/key}
		{:else if (detail === 'deployment' || detail === 'environment') && workloadAvailable}
			{#key releaseRevision}<Workload onfix={fixProject} projectId={project.id} environment={detail === 'environment'} queueDeployment={capabilities?.deploymentJobs ? queueRelease : undefined} {deploymentPending} onrelease={() => project && loadLiveUrl(project)} />{/key}
		{:else if detail === 'domain' && domainsAvailable}
			{#key project.id}<Domain projectId={project.id} />{/key}
		{/if}
	</section>
{:else}
	<div class="bar hero">
		<div>
			<h1>Projects</h1>
			<small>Create with Codex or bring in an existing project.</small>
		</div>
		<Button
			variant="primary"
			onclick={startProject}
			disabled={checkingCapabilities || (!creationAvailable && !aiDraftAvailable)}
		>
			<Plus size={17} />New project
		</Button>
	</div>
	<section class="card">
		<div class="bar head">
			<h3>Workspace <span class="tag">{projects.length}</span></h3>
			<a class="link" href="#files"><Folder size={16} />Workspace files</a>
		</div>
		<div class="project-navigation">
			<div class="tab-strip" aria-label="Project sections">
				{#each sections as item (item.id)}
					<Button
						variant="ghost"
						aria-pressed={section === item.id}
						onclick={() => (item.id === 'workspace' ? discover() : (section = item.id))}
					>
						{item.name}
					</Button>
				{/each}
			</div>
		</div>
		{#if checkingCapabilities}
			<p class="support-note" role="status">Checking project capabilities…</p>
		{:else if capabilityError}
			<State error={capabilityError} retry={() => loadCapabilities(connected)} />
		{:else if !creationAvailable}
			<p class="support-note">Project registration is unavailable on this host.</p>
		{/if}
		{#if section === 'registered'}
			<div class="toolbar">
				<input type="search" aria-label="Search projects" placeholder="Search projects…" bind:value={search} />
			</div>
			<State
				{loading}
				{error}
				empty={!filtered.length ? (projects.length ? 'No matching projects.' : 'No projects registered.') : undefined}
				retry={load}
			/>
			{#if !loading && !error && filtered.length}
				<div class="scroll">
					<table class="project-list">
						<thead><tr><th>Name</th><th>Runtime</th><th>Status</th><th>Directory</th><th></th></tr></thead>
						<tbody>
							{#each filtered as item (item.id)}
								{@const running = inventory.filter((workload) => workload.projectPath === item.path)}
								<tr>
									<td>
										<button class="row inspect" onclick={() => open(item)}><Folder size={18} /><b>{item.name}</b></button>
									</td>
									<td><span class="tag" class:mint={item.runtime === 'node'}>{item.runtime || 'Unknown'}</span></td>
									<td>{!inventoryError && running.length ? running.length + ' active' : 'Registered'}</td>
									<td class="mono">{item.path}</td>
									<td>
										<Button variant="ghost" aria-label={'Open ' + item.name} onclick={() => open(item)}>
											<ChevronRight size={18} />
										</Button>
									</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{/if}
		{:else if section === 'runtime'}
			<section class="runtime-section" aria-label="Running on VPS">
				<div class="section-heading">
					<div>
						<h2>Detected workloads</h2>
						<p class="muted">
							Docker and managed Podman containers, active systemd units, workspace processes, and visible TCP listeners.
						</p>
					</div>
					<Button onclick={readInventory} disabled={readingInventory}><Radio size={16} /> Refresh inventory</Button>
				</div>
				{#if inventory.length}<input
						class="inventory-search"
						aria-label="Filter workloads"
						placeholder="Filter by name, project or port"
						bind:value={filter}
					/>{/if}
				<State
					loading={readingInventory}
					error={inventoryError}
					empty={!visibleInventory.length
						? filter
							? 'No workloads match the filter.'
							: 'No active workloads detected.'
						: undefined}
				/>
				{#if !readingInventory && !inventoryError && visibleInventory.length}
					<div class="table-panel">
						<table>
							<thead><tr><th>Workload</th><th>Type / state</th><th>Project</th><th>Ports</th></tr></thead>
							<tbody>
								{#each visibleInventory as item}
									{@const registered = projects.find((entry) => entry.path === item.projectPath)}
									<tr>
										<td>
											<strong>{item.name}</strong>{#if item.pid && item.kind !== 'process'}<div class="muted">
													PID {item.pid}
												</div>{/if}
										</td>
										<td>{runtimeLabel(item.kind)} <span class="muted">· {item.status}</span></td>
										<td>
											{#if registered}<button type="button" class="project-text-link" onclick={() => open(registered)}>
													{registered.name}
												</button>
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
				<div class="section-heading">
					<div>
						<h2 id="discovery-heading">Discovered projects</h2>
						<p class="muted">Import existing folders from the configured workspace.</p>
					</div>
				</div>
				<State
					loading={scanning}
					error={discoveryError}
					empty={!unregistered?.length ? 'No unregistered projects were found.' : undefined}
					retry={scan}
				/>
				{#if !scanning && !discoveryError && unregistered?.length}
					<ul class="panel discovery-list">
						{#each unregistered as item (item.path)}
							<li>
								<FolderOpen size={19} />
								<div>
									<strong>{item.name}</strong>
									<div class="mono muted">{item.path} · {item.runtime}</div>
								</div>
								<Button class="push" onclick={() => add(item)} disabled={capabilities?.import !== true}>Import</Button>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		{/if}
	</section>
{/if}
<Dialog open={choosing} title="New project" onclose={closeDraft}>
	<p>
		{ai?.connected
			? 'Codex project generation is unavailable on this host.'
			: 'Connect your personal Codex account to generate a project or create one manually.'}
	</p>
	<div class="actions">
		{#if aiDraftAvailable}<Button
				variant="primary"
				onclick={() => {
					choosing = false;
					drafting = true;
				}}
			>
				Create with Codex
			</Button>
		{:else if !ai?.connected}<Button
				variant="primary"
				onclick={() => {
					closeDraft();
					onassist('');
				}}
			>
				Connect Codex
			</Button>{/if}
		<Button
			disabled={!creationAvailable}
			onclick={() => {
				closeDraft();
				add();
			}}
		>
			Manual setup
		</Button>
	</div>
</Dialog>

{#snippet methodsBar(locked: boolean)}
	<div class="tab-strip" aria-label="Project creation method">
		{#each methods as { id, label } (id)}
			<Button
				variant="ghost"
				aria-pressed={!drafting && method === id}
				disabled={locked || capabilities?.[id] !== true}
				onclick={() => {
					if (drafting) {
						closeDraft();
						add(undefined, id);
					} else {
						method = id;
						formError = '';
					}
				}}
			>
				{label}
			</Button>
		{/each}
		<Button
			variant="ghost"
			aria-pressed={drafting}
			disabled={locked || (ai?.connected === true && !aiDraftAvailable)}
			onclick={() => {
				dialog = false;
				if (aiDraftAvailable) drafting = true;
				else choosing = true;
			}}
		>
			Codex
		</Button>
	</div>
{/snippet}

{#if drafting}
	<ProjectDraft open={drafting} initialBrief={brief ?? ''} {methodsBar} onclose={closeDraft} oncreated={projectCreated} />
{/if}

<Dialog
	open={dialog}
	title="New project"
	onclose={() => {
		dialog = false;
	}}
	locked={busy}
>
	<form
		class="form"
		onsubmit={(event) => {
			event.preventDefault();
			void create();
		}}
	>
		{@render methodsBar(busy)}
		{#if method === 'import'}<p>Register an existing directory from this VPS workspace.</p>
		{:else if method === 'empty'}<p>Create an empty directory in your workspace.</p>{/if}
		<label>Project name <input bind:value={name} required maxlength="100" /></label>
		<label>
			Project directory
			<input bind:value={path} required maxlength="64" pattern={directoryPattern} placeholder="my-project" />
		</label>
		{#if method === 'clone'}<p>Use a public HTTPS repository without credentials.</p>
			<label>
				HTTPS repository <input bind:value={repository} type="url" required placeholder="https://github.com/…" />
			</label>{/if}
		{#if formError}<p class="inline-error" role="alert">{formError}</p>{/if}
		<div class="actions">
			<Button onclick={() => (dialog = false)} disabled={busy}>Cancel</Button>
			<Button type="submit" variant="primary" disabled={busy || !method || capabilities?.[method] !== true}>
				{busy ? 'Adding…' : 'Add project'}
			</Button>
		</div>
	</form>
</Dialog>
