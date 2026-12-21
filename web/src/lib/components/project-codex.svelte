<script lang="ts">
	import { untrack } from 'svelte';
	import { Check, Cpu, Database, ExternalLink, FileCode, GitPullRequest, LoaderCircle, RefreshCw, Search, Sparkles } from '@lucide/svelte';
	import {
		api,
		errorMessage,
		formatBytes,
		safeLiveURL,
		type AIStatus,
		type BuildFile,
		type CodexModel,
		type Project,
		type ProjectApplyResponse,
		type ProjectBuildResponse,
		type RAGChunk,
		type RAGResult
	} from '../api';
	import Button from './ui/button.svelte';
	import State from './state.svelte';
	import CodexUsage from './codex-usage.svelte';

	let {
		project,
		initialPrompt = '',
		ai,
		onassist,
		onapplied
	}: {
		project: Project;
		initialPrompt?: string;
		ai?: AIStatus;
		onassist: (prompt: string) => void;
		onapplied: (runtime: string, liveUrl?: string, deployError?: string, deploymentQueued?: boolean) => void;
	} = $props();

	let rag = $state<RAGResult>();
	let ragQuery = $state('');
	let loadingRAG = $state(false);
	let ragError = $state('');

	let models = $state<CodexModel[]>([]);
	let loadingModels = $state(false);
	let modelsError = $state('');
	let selectedModel = $state('');
	let selectedEffort = $state('');

	let prompt = $state(untrack(() => initialPrompt));
	const searchQuery = $derived(ragQuery.trim() || prompt.trim());
	const searchTooLong = $derived(new TextEncoder().encode(searchQuery).length > 512);
	const overrideTooLong = $derived(!!ragQuery.trim() && searchTooLong);
	let building = $state(false);
	let buildError = $state('');
	let proposal = $state<ProjectBuildResponse>();
	let selectedPaths = $state<Record<string, boolean>>({});
	let applying = $state(false);
	let applyNotice = $state('');
	let applyError = $state('');
	let appliedLiveUrl = $state('');
	let deployError = $state('');
	let usageVersion = $state(0);
	const safeAppliedLiveUrl = $derived(safeLiveURL(appliedLiveUrl, project.id));

	const activeModel = $derived(
		models.find((item) => item.model === selectedModel || item.id === selectedModel)
	);
	const efforts = $derived(activeModel?.supportedReasoningEfforts ?? []);
	const chosenFiles = $derived(
		(proposal?.files ?? []).filter((item) => selectedPaths[item.path] !== false)
	);

	async function loadRAG(query = searchQuery) {
		if (loadingRAG || new TextEncoder().encode(query).length > 512) return;
		loadingRAG = true;
		ragError = '';
		try {
			const qs = query.trim() ? '?q=' + encodeURIComponent(query.trim()) : '';
			rag = await api<RAGResult>('/projects/' + encodeURIComponent(project.id) + '/rag' + qs);
		} catch (cause) {
			ragError = errorMessage(cause);
		} finally {
			loadingRAG = false;
		}
	}

	async function loadModels() {
		if (loadingModels || !ai?.connected) return;
		loadingModels = true;
		modelsError = '';
		try {
			const list = (await api<CodexModel[]>('/ai/models')) ?? [];
			models = list;
			if (!selectedModel && list.length > 0) {
				const def = list.find((item) => item.isDefault) ?? list[0];
				selectedModel = def.model;
				selectedEffort = def.defaultReasoningEffort ?? '';
			}
		} catch (cause) {
			modelsError = errorMessage(cause);
		} finally {
			loadingModels = false;
		}
	}

	let loadedProjectId: string | number | undefined;
	$effect(() => {
		const id = project.id;
		if (id === loadedProjectId) return;
		loadedProjectId = id;
		untrack(() => {
			proposal = undefined;
			applyNotice = '';
			applyError = '';
			buildError = '';
			if (id) void loadRAG('');
		});
	});

	$effect(() => {
		if (ai?.connected) {
			untrack(() => void loadModels());
		} else {
			models = [];
			selectedModel = '';
			selectedEffort = '';
		}
	});

	function selectModel(value: string) {
		selectedModel = value;
		const match = models.find((item) => item.model === value || item.id === value);
		selectedEffort = match?.defaultReasoningEffort ?? '';
	}

	async function runBuild() {
		if (building || applying || !ai?.connected || !prompt.trim() || overrideTooLong) return;
		building = true;
		buildError = '';
		applyNotice = '';
		applyError = '';
		try {
			const result = await api<ProjectBuildResponse>(
				'/projects/' + encodeURIComponent(project.id) + '/build',
				'POST',
				{
					prompt: prompt.trim(),
					...(selectedModel ? { model: selectedModel } : {}),
					...(selectedEffort ? { effort: selectedEffort } : {}),
					...(ragQuery.trim() ? { query: ragQuery.trim() } : {})
				}
			);
			proposal = result;
			const checks: Record<string, boolean> = {};
			for (const file of result.files) checks[file.path] = true;
			selectedPaths = checks;
			usageVersion++;
		} catch (cause) {
			buildError = errorMessage(cause);
		} finally {
			building = false;
		}
	}

	async function applyChanges() {
		if (applying || building || !chosenFiles.length) return;
		applying = true;
		applyError = '';
		applyNotice = '';
		appliedLiveUrl = '';
		deployError = '';
		try {
			const payload: BuildFile[] = chosenFiles.map(({ path, action, content }) => ({ path, action, content }));
			const result = await api<ProjectApplyResponse>(
				'/projects/' + encodeURIComponent(project.id) + '/build/apply',
				'POST',
				{ files: payload }
			);
			appliedLiveUrl = result.liveUrl ?? '';
			deployError = result.deployError ?? '';
			applyNotice = `Applied ${result.applied} file change${result.applied === 1 ? '' : 's'} (runtime: ${result.runtime}).`;
			if (result.deploymentQueued) applyNotice += ' Deployment queued. Watch its status to confirm recovery.';
			proposal = undefined;
			onapplied(result.runtime, result.liveUrl, result.deployError, result.deploymentQueued);
			await loadRAG(searchTooLong ? '' : searchQuery);
		} catch (cause) {
			applyError = errorMessage(cause);
		} finally {
			applying = false;
		}
	}
</script>

{#snippet sources(chunks: RAGChunk[])}
	<div class="rag-chunks">
		{#each chunks as chunk (chunk.path + ':' + chunk.startLine)}
			<details class="rag-chunk">
				<summary>
					<FileCode size={15} />
					<span class="mono">{chunk.path}</span>
					<small class="muted">L{chunk.startLine}–{chunk.endLine} · score {chunk.score}</small>
				</summary>
				<pre class="project-source mono">{chunk.snippet}</pre>
			</details>
		{/each}
	</div>
{/snippet}

<div class="stack codex-workbench">
	<header class="card codex-intro">
		<div class="codex-mark"><Sparkles size={23} /></div>
		<div>
			<h3>{initialPrompt ? 'Fix with AI' : 'Build with Codex'}</h3>
			<p class="muted">{initialPrompt
				? 'Choose a model and reasoning effort, then generate a repair from the failure report. Applying the repair saves the selected changes and queues deployment when supported.'
				: 'Retrieve relevant project files, generate a grounded proposal, and choose what to apply.'}</p>
		</div>
	</header>

	<div class="layout codex-layout">
		<div class="stack">

			<section class="card build-card" aria-labelledby="build-heading">
				<h3 id="build-heading"><Sparkles size={17} /> Build request</h3>
				{#if !ai?.connected}
					<p class="muted">{ai?.reason || 'Connect Codex to generate or update files in this project.'}</p>
					<div class="actions">
						<Button variant="primary" onclick={() => onassist('')}><Sparkles size={16} /> Connect Codex</Button>
					</div>
				{:else}
					<form
						class="form"
						onsubmit={(event) => {
							event.preventDefault();
							void runBuild();
						}}
					>
						{#if loadingModels}
							<div class="model-loader" role="status">
								<LoaderCircle size={16} class="animate-spin" />
								<span>Loading Codex models…</span>
							</div>
						{:else}
							<div class="model-row">
								<label>
									Model
									<select
										aria-label="Codex model"
										value={selectedModel}
										onchange={(event) => selectModel(event.currentTarget.value)}
										disabled={building}
									>
										{#if !models.length}
											<option value="">Default Codex model</option>
										{:else}
											{#each models as item (item.id)}
												<option value={item.model}>
													{item.displayName}{item.isDefault ? ' (Default)' : ''}
												</option>
											{/each}
										{/if}
									</select>
									{#if activeModel?.description}
										<small class="muted">{activeModel.description}</small>
									{/if}
								</label>
								{#if efforts.length}
									{@const effortDescription = efforts.find((item) => item.reasoningEffort === selectedEffort)?.description}
									<label>
										Reasoning effort
										<select aria-label="Reasoning effort" bind:value={selectedEffort} disabled={building}>
											{#each efforts as opt (opt.reasoningEffort)}
												<option value={opt.reasoningEffort}>{opt.reasoningEffort[0].toUpperCase() + opt.reasoningEffort.slice(1)}</option>
											{/each}
										</select>
										{#if effortDescription}
											<small class="muted">{effortDescription}</small>
										{/if}
									</label>
								{/if}
							</div>
							{#if modelsError}
								<div class="bar">
									<small class="inline-error" role="alert">{modelsError}</small>
									<Button onclick={loadModels}>Retry models</Button>
								</div>
							{/if}
						{/if}
						<label>
							What should Codex build or modify?
							<textarea
								bind:value={prompt}
								rows="4"
								required
								maxlength="8000"
								disabled={building || applying || loadingModels}
								placeholder="Add a health check endpoint and a Dockerfile…"
							></textarea>
						</label>
						{#if buildError}<p class="inline-error" role="alert">{buildError}</p>{/if}
						{#if applyNotice}
							<div class="inline-notice" role="status">
								<span>{applyNotice}</span>
								{#if safeAppliedLiveUrl}
									<a class="button button-outline" href={safeAppliedLiveUrl} target="_blank" rel="noopener noreferrer">
										Open live site <ExternalLink size={14} />
									</a>
								{/if}
							</div>
						{/if}
						{#if deployError}<p class="inline-error" role="alert">Auto-deploy failed: {deployError}</p>{/if}
						<div class="actions">
							<Button type="submit" variant="primary" disabled={building || applying || loadingModels || !prompt.trim() || overrideTooLong}>
								<Sparkles size={16} /> {building ? 'Building proposal…' : initialPrompt ? 'Generate repair proposal' : 'Generate changes'}
							</Button>
						</div>
					</form>
				{/if}
			</section>

			{#if proposal}
				<section class="card" aria-labelledby="proposal-heading">
					<div class="bar head">
						<div>
							<h3 id="proposal-heading"><GitPullRequest size={16} /> Proposed changes ({proposal.files.length})</h3>
							<p>{proposal.summary}</p>
						</div>
					</div>
					<div class="codex-provenance">
						<h4>Sources sent to Codex ({proposal.context.length})</h4>
						{#if proposal.searchMode === 'keyword-fallback'}
							<small class="muted">The embedding service was unavailable. This build used keyword search.</small>
						{/if}
						{#if proposal.context.length}
							{@render sources(proposal.context)}
						{:else}
							<small class="muted">This build had no workspace excerpts.</small>
						{/if}
					</div>
					<div class="build-files">
						{#each proposal.files as file (file.path)}
							<div class="build-file">
								<label class="build-file-head">
									<input type="checkbox" bind:checked={selectedPaths[file.path]} disabled={applying || building} />
									<span class="mono">{file.path}</span>
									<span class="tag" class:mint={file.status === 'create'}>
										{file.status ?? file.action}
									</span>
								</label>
								{#if file.currentContent}
									<details class="rag-chunk">
										<summary>Current content</summary>
										<pre class="project-source mono">{file.currentContent}</pre>
									</details>
								{/if}
								{#if file.action !== 'delete'}
									<textarea
										class="project-source mono"
										rows="8"
										readonly
										aria-label={'Proposed ' + file.path}
										value={file.content}
									></textarea>
								{/if}
							</div>
						{/each}
					</div>
					{#if applyError}<p class="inline-error" role="alert">{applyError}</p>{/if}
					<div class="actions">
						<Button onclick={() => (proposal = undefined)} disabled={applying || building}>Discard</Button>
						<Button variant="primary" onclick={applyChanges} disabled={applying || building || loadingRAG || !chosenFiles.length}>
							<Check size={16} /> {applying ? 'Applying…' : initialPrompt ? 'Apply repair' : `Apply ${chosenFiles.length} file${chosenFiles.length === 1 ? '' : 's'}`}
						</Button>
					</div>
				</section>
			{/if}
		</div>

		<div class="stack">
			<section class="card codex-context" aria-labelledby="rag-heading">
				<div class="bar head">
					<h3 id="rag-heading"><Database size={16} /> Workspace retrieval</h3>
					<Button onclick={() => loadRAG('')} disabled={loadingRAG || applying} aria-label="Refresh RAG index">
						<RefreshCw size={15} /> Refresh index
					</Button>
				</div>
				{#if rag}
					<p class="muted codex-index">
						{rag.indexedFiles} file{rag.indexedFiles === 1 ? '' : 's'} indexed · {formatBytes(rag.totalBytes)} · {rag.totalChunks} chunks
					</p>
					{#if rag.truncated}<small class="muted">The index reached a workspace scan limit.</small>{/if}
				{/if}
				<form class="form codex-search" onsubmit={(event) => { event.preventDefault(); void loadRAG(); }}>
					<label>
						Retrieval query (optional)
						<input type="search" aria-label="Search project RAG context" placeholder="Defaults to your build request" bind:value={ragQuery} disabled={building || applying} />
					</label>
					<small class="muted">{#if rag?.searchMode === 'keyword-fallback'}
							Embedding service unavailable. Showing keyword results.
						{:else if rag?.searchMode === 'hybrid-model'}
							Hybrid search combines keyword matches with model embeddings.
						{:else if rag?.searchMode === 'hybrid-local'}
							Hybrid search combines keywords with associations learned from project files.
						{:else}
							Search project paths and text.
						{/if}</small>
					{#if searchTooLong}
						<small class="inline-error">{overrideTooLong ? 'Shorten the retrieval query to 512 bytes.' : 'Enter a shorter retrieval query to preview this request.'}</small>
					{/if}
					<Button type="submit" disabled={loadingRAG || applying || searchTooLong}><Search size={15} /> Retrieve</Button>
				</form>
				<State
					loading={loadingRAG}
					error={ragError}
					empty={rag && !rag.chunks.length ? (rag.totalChunks ? 'No matching excerpts. Try a different query.' : 'No workspace excerpts available. You can still generate initial files.') : undefined}
					retry={() => loadRAG(rag?.query ?? '')}
				/>
				{#if rag?.chunks.length}
					<div class="codex-preview">
						<h4>{rag.query ? 'Search preview' : 'Workspace overview'} · {rag.chunks.length} excerpts</h4>
						{#if rag.query}<small class="muted">Query “{rag.query}”</small>{/if}
						{#if searchQuery && rag.query !== searchQuery}
							<small class="muted">Retrieve to preview the current query.</small>
						{/if}
						{@render sources(rag.chunks)}
					</div>
				{/if}
			</section>
			{#key usageVersion}<CodexUsage accountType={ai?.connected ? ai.accountType : undefined} />{/key}
			{#if proposal?.usage}
				<section class="card" aria-label="Last build token usage">
					<div class="bar head">
						<h3><Cpu size={15} /> Last build tokens</h3>
					</div>
					<dl class="detail-list">
						<div><dt>Input tokens</dt><dd>{proposal.usage.inputTokens.toLocaleString()}</dd></div>
						<div><dt>Cached input</dt><dd>{proposal.usage.cachedInputTokens.toLocaleString()}</dd></div>
						<div><dt>Output tokens</dt><dd>{proposal.usage.outputTokens.toLocaleString()}</dd></div>
						<div><dt>Total tokens</dt><dd>{proposal.usage.totalTokens.toLocaleString()}</dd></div>
						{#if proposal.usage.modelContextWindow}
							<div><dt>Context window</dt><dd>{proposal.usage.modelContextWindow.toLocaleString()}</dd></div>
						{/if}
					</dl>
				</section>
			{/if}
		</div>
	</div>
</div>
