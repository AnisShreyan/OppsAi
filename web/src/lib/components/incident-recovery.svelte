<script lang="ts">
	import { onMount } from 'svelte';
	import { APIError, api, errorMessage, formatDate, type Incident, type CodexModel } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let { diagnose = false, inline = false, incident, aiConnected, onclose, onverified }: { diagnose?: boolean; inline?: boolean; incident: Pick<Incident, 'id' | 'service'>; aiConnected: boolean; onclose: () => void; onverified: () => void } = $props();

	type Plan = {
		id: string;
		incidentId: string;
		service: string;
		action: 'restart';
		observedStatus: 'failed';
		evidence: string | string[];
		risk: string;
		expiresAt: string;
	};
	type Verified = { status: 'verified'; service: string; observedStatus: string; verifiedAt: string };
	type Failure = { message: string; status?: string; observed?: string };
	let plan = $state<Plan>();
	let verified = $state<Verified>();
	let diagnosis = $state('');
	let failure = $state<Failure>();
	let loading = $state(false);
	let choosingModel = $state(false);
	let models = $state<CodexModel[]>([]);
	let loadingModels = $state(false);
	let modelError = $state('');
	let model = $state('');
	let effort = $state('');
	const efforts = $derived(models.find((entry) => entry.model === model)?.supportedReasoningEfforts ?? []);

	async function chooseModel() {
		choosingModel = true;
		loadingModels = true;
		modelError = '';
		try {
			models = await api<CodexModel[]>('/ai/models') ?? [];
		} catch (cause) {
			modelError = errorMessage(cause);
		} finally {
			loadingModels = false;
		}
	}
	let diagnosing = $state(false);
	let approving = $state(false);
	let expired = $state(false);
	let evidence = $derived(Array.isArray(plan?.evidence) ? plan.evidence.slice(0, 20).join('\n').slice(0, 4000) : plan?.evidence?.slice(0, 4000));
	const endpoint = () => '/incidents/' + encodeURIComponent(incident.id) + '/recovery';

	onMount(() => { if (diagnose && aiConnected) void chooseModel(); else void review(); });

	$effect(() => {
		if (!plan) return;
		const timer = setTimeout(() => { expired = true; }, Math.max(0, Date.parse(plan.expiresAt) - Date.now()));
		return () => clearTimeout(timer);
	});

	function showFailure(cause: unknown): Failure {
		const details = cause instanceof APIError ? cause.details : undefined;
		return {
			message: errorMessage(cause).slice(0, 800),
			status: typeof details?.status === 'string' ? details.status.slice(0, 80) : undefined,
			observed: typeof details?.observedStatus === 'string' ? details.observedStatus.slice(0, 80) : undefined
		};
	}

	async function review(withDiagnosis = false) {
		choosingModel = false;
		loading = true;
		diagnosing = withDiagnosis;
		failure = undefined;
		plan = undefined;
		diagnosis = '';
		expired = false;
		try {
			const received = await api<Omit<Plan, 'action'> & { action: 'restart' | 'observe'; diagnosis?: string }>(
				endpoint(), 'POST', withDiagnosis ? { diagnose: true, ...(model ? { model } : {}), ...(effort ? { effort } : {}) } : {}
			);
			if (withDiagnosis && received.action === 'observe' && received.incidentId === incident.id &&
				received.service === incident.service && received.observedStatus === 'failed' &&
				!received.id && typeof received.diagnosis === 'string' && received.diagnosis) {
				diagnosis = received.diagnosis;
				return;
			}
			if (!received.id || received.incidentId !== incident.id || received.service !== incident.service ||
				received.action !== 'restart' || received.observedStatus !== 'failed' ||
				!Number.isFinite(Date.parse(received.expiresAt))) {
				throw new Error('The server returned an invalid restart plan.');
			}
			plan = { ...received, action: 'restart' };
			diagnosis = received.diagnosis ?? '';
			expired = Date.parse(received.expiresAt) <= Date.now();
		} catch (cause) {
			failure = showFailure(cause);
		} finally {
			loading = false;
		}
	}

	async function approve() {
		if (!plan || approving || expired || Date.parse(plan.expiresAt) <= Date.now()) return;
		const reviewed = plan;
		approving = true;
		failure = undefined;
		try {
			const result = await api<Verified>(endpoint() + '/' + encodeURIComponent(reviewed.id) + '/approve', 'POST', { confirmed: true });
			if (result.status !== 'verified' || result.service !== reviewed.service || !['active','running'].includes(result.observedStatus) ||
				!Number.isFinite(Date.parse(result.verifiedAt))) {
				throw new Error('The server did not verify recovery.');
			}
			verified = result;
			onverified();
		} catch (cause) {
			failure = showFailure(cause);
		} finally {
			plan = undefined;
			approving = false;
		}
	}
</script>

{#snippet recovery()}
	{#if choosingModel}
		<p>Choose how Codex should diagnose <strong>{incident.service}</strong>. Codex retrieves the current unit state and exit result through the management agent. Any restart requires separate approval.</p>
		{#if modelError}<p role="alert">{modelError}</p>{/if}
		<label>Codex model
			<select bind:value={model} onchange={() => (effort = '')} disabled={loadingModels}>
				<option value="">Account default</option>
				{#each models as entry (entry.id)}<option value={entry.model}>{entry.displayName}</option>{/each}
			</select>
		</label>
		<label>Reasoning effort
			<select bind:value={effort} disabled={loadingModels || !efforts.length}>
				<option value="">Model default</option>
				{#each efforts as option (option.reasoningEffort)}
					<option value={option.reasoningEffort}>{option.reasoningEffort} — {option.description}</option>
				{/each}
			</select>
		</label>
		<div class="actions">
			<Button onclick={onclose}>Cancel</Button>
			<Button onclick={() => review(true)} disabled={loadingModels}>Generate recovery plan</Button>
		</div>
	{:else if loading}
		<p role="status" class="muted">{diagnosing ? 'Inspecting the unit and asking Codex for a diagnosis…' : 'Checking whether the service can be restarted…'}</p>
	{:else if verified}
		<p class="inline-notice" role="status">Restart verified for <strong>{verified.service}</strong>.</p>
		<dl class="detail-list">
			<div><dt>Verified status</dt><dd>{verified.observedStatus}</dd></div>
			<div><dt>Verified at</dt><dd>{formatDate(verified.verifiedAt)}</dd></div>
		</dl>
		<div class="actions"><Button class="push" onclick={onclose}>Done</Button></div>
	{:else if plan}
		<dl class="detail-list">
			<div><dt>Service</dt><dd class="mono">{plan.service}</dd></div>
			<div><dt>Operation</dt><dd>Restart</dd></div>
			<div><dt>Observed status</dt><dd>{plan.observedStatus}</dd></div>
			<div><dt>Plan expires</dt><dd>{formatDate(plan.expiresAt)}</dd></div>
		</dl>
		{#if evidence}
			<strong>Evidence</strong>
			<pre class="logs">{evidence}</pre>
		{/if}
		{#if diagnosis}<p class="support-note"><strong>AI diagnosis</strong> {diagnosis}</p>{/if}
		{#if plan.risk}<p class="support-note"><strong>Risk</strong> {plan.risk.slice(0, 800)}</p>{/if}
		{#if expired}<p class="inline-error" role="alert">This restart plan has expired.</p>{/if}
		{#if approving}<p class="muted" role="status">Restarting and verifying the service…</p>{/if}
		<div class="actions">
			<Button class="push" onclick={onclose} disabled={approving}>Cancel</Button>
			{#if expired && !approving}
				<Button onclick={() => review()}>Review a new plan</Button>
			{:else}
				{#if aiConnected && !diagnosis}<Button onclick={chooseModel} disabled={approving}>Diagnose with AI</Button>{/if}
				<Button variant="danger" onclick={approve} disabled={approving}>Approve restart</Button>
			{/if}
		</div>
	{:else if diagnosis}
		<p class="support-note"><strong>AI diagnosis</strong> {diagnosis}</p>
		<p>Recommended action is to observe the service.</p>
		<div class="actions">
			<Button class="push" onclick={onclose}>Close</Button>
			<Button onclick={() => review()}>Review manual restart</Button>
		</div>
	{:else if failure}
		<p class="inline-error" role="alert">{failure.message}</p>
		{#if failure.status || failure.observed}
			<dl class="detail-list">
				{#if failure.status}<div><dt>Recovery status</dt><dd>{failure.status}</dd></div>{/if}
				{#if failure.observed}<div><dt>Observed service status</dt><dd>{failure.observed}</dd></div>{/if}
			</dl>
		{/if}
		<div class="actions">
			<Button class="push" onclick={onclose}>Close</Button>
			<Button onclick={() => review()}>Review manual restart</Button>
		</div>
	{/if}
{/snippet}

{#if inline}
	<section class="card form" aria-label="Service recovery">
		<h3>Recovery plan for {incident.service}</h3>
		{@render recovery()}
	</section>
{:else}
	<Dialog open title="Review service restart" {onclose} locked={approving}>
		{@render recovery()}
	</Dialog>
{/if}
