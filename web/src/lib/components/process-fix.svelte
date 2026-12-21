<script lang="ts">
	import { onMount } from 'svelte';
	import { Check, Copy, Database, ExternalLink, LoaderCircle, Play, RefreshCw, Search, Sparkles } from '@lucide/svelte';
	import {
		api,
		errorMessage,
		formatBytes,
		formatDate,
		safeLiveURL,
		type CodexModel,
		type InventoryItem,
		type ProcessDiagnosisPlan,
		type ProcessRAGReport
	} from '../api';
	import Button from './ui/button.svelte';

	let {
		item,
		aiConnected,
		excerpt = '',
		blocked = false,
		onverified
	}: {
		item: InventoryItem;
		aiConnected: boolean;
		excerpt?: string;
		blocked?: boolean;
		onverified: () => void;
	} = $props();

	let rag = $state<ProcessRAGReport>();
	let loadingRAG = $state(false);
	let ragQuery = $state('');
	let ragError = $state('');

	let models = $state<CodexModel[]>([]);
	let loadingModels = $state(false);
	let modelsError = $state('');
	let selectedModel = $state('');
	let selectedEffort = $state('');
	const efforts = $derived(
		models.find((entry) => entry.model === selectedModel || entry.id === selectedModel)?.supportedReasoningEfforts ?? []
	);

	let goal = $state('');
	let diagnosing = $state(false);
	let plan = $state<ProcessDiagnosisPlan>();
	let expired = $state(false);
	let executing = $state(false);
	let error = $state('');
	let copied = $state('');
	let verified = $state<{
		status: string;
		service: string;
		observedStatus: string;
		verifiedAt: string;
		liveUrl?: string;
	}>();
	const safeVerifiedURL = $derived(safeLiveURL(verified?.liveUrl, plan?.projectId ?? rag?.capabilities.projectId));

	$effect(() => {
		if (!plan?.expiresAt) return;
		const ms = Math.max(0, Date.parse(plan.expiresAt) - Date.now());
		const timer = setTimeout(() => {
			expired = true;
		}, ms);
		return () => clearTimeout(timer);
	});

	function buildRAGParams(q: string) {
		const params = new URLSearchParams({
			name: item.name,
			kind: item.kind,
			status: item.status
		});
		if (item.pid) params.set('pid', String(item.pid));
		if (item.ports?.length) params.set('ports', item.ports.join(','));
		if (item.projectPath) params.set('projectPath', item.projectPath);
		if (item.manageable) params.set('manageable', 'true');
		if (q.trim()) params.set('q', q.trim());
		return params.toString();
	}

	async function loadRAG(q = ragQuery) {
		loadingRAG = true;
		ragError = '';
		try {
			rag = await api<ProcessRAGReport>('/recovery/process/rag?' + buildRAGParams(q));
		} catch (cause) {
			// Ignore when mocked routes omit the optional RAG preview endpoint.
			if (!rag) rag = undefined;
			ragError = cause instanceof Error && cause.message.includes('404') ? '' : errorMessage(cause);
		} finally {
			loadingRAG = false;
		}
	}

	async function loadModels() {
		if (!aiConnected || loadingModels) return;
		loadingModels = true;
		modelsError = '';
		try {
			const list = (await api<CodexModel[]>('/ai/models')) ?? [];
			models = list;
			const preferred = list.find((entry) => entry.isDefault) ?? list[0];
			if (preferred && !selectedModel) {
				selectedModel = preferred.model;
				selectedEffort = preferred.supportedReasoningEfforts?.some(
					(opt) => opt.reasoningEffort === preferred.defaultReasoningEffort
				)
					? (preferred.defaultReasoningEffort ?? '')
					: (preferred.supportedReasoningEfforts?.[0]?.reasoningEffort ?? '');
			}
		} catch (cause) {
			modelsError = errorMessage(cause);
		} finally {
			loadingModels = false;
		}
	}

	onMount(() => {
		void loadRAG('');
		if (aiConnected) void loadModels();
	});

	async function runDiagnosis() {
		if (!aiConnected || diagnosing || executing || blocked) return;
		diagnosing = true;
		error = '';
		plan = undefined;
		verified = undefined;
		expired = false;
		try {
			const promptText = [goal.trim(), excerpt ? 'Displayed log focus: ' + excerpt.slice(-1000) : '']
				.filter(Boolean)
				.join('\n');
			const res = await api<ProcessDiagnosisPlan>('/recovery/process/diagnose', 'POST', {
				name: item.name,
				kind: item.kind,
				status: item.status,
				...(item.pid ? { pid: item.pid } : {}),
				...(item.ports?.length ? { ports: item.ports } : {}),
				...(item.projectPath ? { projectPath: item.projectPath } : {}),
				manageable: !!item.manageable,
				...(ragQuery.trim() ? { query: ragQuery.trim() } : {}),
				...(promptText ? { prompt: promptText } : {}),
				...(selectedModel ? { model: selectedModel } : {}),
				...(selectedEffort ? { effort: selectedEffort } : {})
			});
			plan = res;
			if (res.ragChunks?.length) {
				rag = {
					searchMode: res.searchMode || 'hybrid-local',
					indexedDocs: rag?.indexedDocs ?? res.ragChunks.length,
					totalBytes: rag?.totalBytes ?? 0,
					totalChunks: rag?.totalChunks ?? res.ragChunks.length,
					truncated: false,
					query: ragQuery.trim(),
					chunks: res.ragChunks,
					capabilities: rag?.capabilities ?? {
						manageableSystemd: !!item.manageable,
						canStart: false,
						canRestart: false,
						canCatalog: false,
						canWorkerRepair: false,
						canWorkload: false,
						projectId: res.projectId
					}
				};
			}
			expired = res.expiresAt ? Date.parse(res.expiresAt) <= Date.now() : false;
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			diagnosing = false;
		}
	}

	async function approveAndRun() {
		if (!plan?.id || !plan.executable || executing || expired) return;
		const id = plan.id;
		executing = true;
		error = '';
		try {
			const res = await api<{
				status: string;
				service: string;
				observedStatus: string;
				verifiedAt: string;
				error?: string;
				liveUrl?: string;
			}>('/recovery/process/' + encodeURIComponent(id) + '/approve', 'POST', { confirmed: true });
			if (res.status !== 'verified') {
				throw new Error(res.error || 'Recovery could not be verified.');
			}
			verified = res;
			plan = undefined;
			onverified();
			void loadRAG(ragQuery);
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			executing = false;
		}
	}

	async function copyText(text: string) {
		try {
			await navigator.clipboard.writeText(text);
			copied = text;
			setTimeout(() => {
				if (copied === text) copied = '';
			}, 1500);
		} catch {
			// Ignore clipboard failures in restricted browsers.
		}
	}
</script>

<section class="card form" aria-label="Fix with AI">
	<div class="bar head">
		<h3><Sparkles size={16} /> Fix with AI</h3>
		{#if rag?.searchMode}
			<span class="tag">{rag.searchMode}</span>
		{/if}
	</div>

	<form
		class="form"
		onsubmit={(event) => {
			event.preventDefault();
			void loadRAG(ragQuery);
		}}
	>
		<div class="bar">
			<input
				type="search"
				aria-label="Search process RAG evidence"
				bind:value={ragQuery}
				disabled={loadingRAG || diagnosing || executing}
				maxlength="512"
				placeholder="Search logs, incidents, ports, config, or project code…"
			/>
			<Button type="submit" disabled={loadingRAG || diagnosing || executing} aria-label="Search RAG context">
				<Search size={15} /> {loadingRAG ? 'Indexing…' : 'Search RAG'}
			</Button>
			<Button
				onclick={() => void loadRAG(ragQuery)}
				disabled={loadingRAG || diagnosing || executing}
				aria-label="Refresh RAG evidence"
			>
				<RefreshCw size={15} />
			</Button>
		</div>
	</form>

	{#if ragError}<p class="inline-error" role="alert">{ragError}</p>{/if}
	{#if rag}
		<details>
			<summary>
				<Database size={14} /> RAG context: {rag.indexedDocs} sources ({formatBytes(rag.totalBytes)} · {rag.chunks.length} ranked chunks)
			</summary>
			{#if rag.chunks.length}
				<div class="stack">
					{#each rag.chunks as chunk (`${chunk.path}:${chunk.startLine}`)}
						<div class="panel">
							<div class="bar">
								<strong class="mono">{chunk.path}:{chunk.startLine}-{chunk.endLine}</strong>
								<span class="tag">score {chunk.score}</span>
							</div>
							<pre class="logs">{chunk.snippet}</pre>
						</div>
					{/each}
				</div>
			{:else}
				<p class="muted">No matching process passages indexed.</p>
			{/if}
		</details>
	{/if}

	{#if !aiConnected}
		<p class="muted">Connect Codex in Settings or Assistant to run AI diagnosis and fixes on {item.name}.</p>
		<a class="link" href="#codex"><Sparkles size={15} /> Connect Codex</a>
	{:else}
		{#if loadingModels}
			<div class="model-loader" role="status">
				<LoaderCircle size={16} class="animate-spin" />
				<span>Loading Codex models…</span>
			</div>
		{:else}
			<div class="model-row">
				<label>
					Codex model
					<select
						aria-label="Codex model"
						bind:value={selectedModel}
						onchange={() => {
							const active = models.find((m) => m.model === selectedModel);
							selectedEffort = active?.defaultReasoningEffort ?? active?.supportedReasoningEfforts?.[0]?.reasoningEffort ?? '';
						}}
						disabled={diagnosing || executing}
					>
						{#if !models.length}
							<option value="">Account default</option>
						{:else}
							{#each models as entry (entry.id)}
								<option value={entry.model}>{entry.displayName}{entry.isDefault ? ' (Default)' : ''}</option>
							{/each}
						{/if}
					</select>
				</label>
				<label>
					Reasoning effort
					<select
						aria-label="Reasoning effort"
						bind:value={selectedEffort}
						disabled={diagnosing || executing || !efforts.length}
					>
						<option value="">Model default</option>
						{#each efforts as opt (opt.reasoningEffort)}
							<option value={opt.reasoningEffort}>{opt.reasoningEffort} — {opt.description}</option>
						{/each}
					</select>
				</label>
			</div>
			{#if modelsError}
				<div class="bar">
					<small class="inline-error" role="alert">{modelsError}</small>
					<Button onclick={loadModels}>Retry models</Button>
				</div>
			{/if}
		{/if}

		<label>
			What should Codex diagnose or fix? (optional)
			<textarea
				rows="2"
				bind:value={goal}
				disabled={diagnosing || executing}
				maxlength="2000"
				placeholder="e.g. Find why it stopped or failed and restart or rebuild the service"
			></textarea>
		</label>

		{#if error}<p class="inline-error" role="alert">{error}</p>{/if}

		{#if verified}
			<div class="inline-notice" role="status">
				<Check size={15} />
				<span>Fix applied and verified for <strong>{verified.service}</strong> ({verified.observedStatus} at {formatDate(verified.verifiedAt)}).</span>
				{#if safeVerifiedURL}
					<a class="button button-outline" href={safeVerifiedURL} target="_blank" rel="noopener noreferrer">
						Open live site <ExternalLink size={14} />
					</a>
				{/if}
			</div>
		{/if}

		{#if plan}
			<div class="panel stack">
				<div class="bar head">
					<strong>AI Diagnosis ({plan.action})</strong>
					{#if plan.expiresAt}
						<small class="muted">Expires {new Date(plan.expiresAt).toLocaleTimeString()}</small>
					{/if}
				</div>
				<p>{plan.diagnosis}</p>
				{#if plan.risk}<p class="muted"><strong>Risk:</strong> {plan.risk}</p>{/if}

				{#if plan.commands?.length}
					<div class="stack">
						<strong>{plan.executable ? 'Command(s) to execute' : 'Recommended command(s)'}</strong>
						{#each plan.commands as cmd (cmd)}
							<div class="bar">
								<pre class="logs">{cmd}</pre>
								<Button onclick={() => void copyText(cmd)} aria-label="Copy command">
									{#if copied === cmd}<Check size={14} />{:else}<Copy size={14} />{/if}
								</Button>
							</div>
						{/each}
					</div>
				{/if}

				{#if plan.checkCommand}
					<div>
						<strong>Verification check</strong>
						<pre class="logs">{plan.checkCommand}</pre>
					</div>
				{/if}

				{#if expired}
					<p class="inline-error" role="alert">This fix approval expired. Run diagnosis again to refresh it.</p>
				{/if}

				<div class="actions">
					<Button onclick={() => (plan = undefined)} disabled={executing}>Dismiss</Button>
					{#if plan.executable && !expired}
						<Button variant="primary" onclick={approveAndRun} disabled={executing}>
							<Play size={15} /> {executing ? 'Running fix…' : 'Approve & Run Fix'}
						</Button>
					{:else if !plan.executable}
						<a class="button button-outline" href="#terminal">Open Terminal</a>
					{/if}
				</div>
			</div>
		{/if}

		<div class="actions">
			<Button variant="primary" onclick={runDiagnosis} disabled={diagnosing || executing || loadingModels || blocked}>
				<Sparkles size={15} /> {diagnosing ? 'Diagnosing with RAG…' : 'Run diagnosis'}
			</Button>
		</div>
	{/if}
</section>
