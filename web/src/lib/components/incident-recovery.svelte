<script lang="ts">
	import { onMount } from 'svelte';
	import { APIError, api, errorMessage, formatDate, type Incident } from '../api';
	import Button from './ui/button.svelte';
	import Dialog from './ui/dialog.svelte';

	let { incident, onclose, onverified }: { incident: Incident; onclose: () => void; onverified: () => void } = $props();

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
	let failure = $state<Failure>();
	let loading = $state(true);
	let approving = $state(false);
	let expired = $state(false);
	let evidence = $derived(Array.isArray(plan?.evidence) ? plan.evidence.slice(0, 20).join('\n').slice(0, 4000) : plan?.evidence?.slice(0, 4000));
	const endpoint = () => '/incidents/' + encodeURIComponent(incident.id) + '/recovery';

	onMount(() => { void review(); });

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

	async function review() {
		loading = true;
		failure = undefined;
		plan = undefined;
		expired = false;
		try {
			const received = await api<Plan>(endpoint(), 'POST', {});
			if (!received.id || received.incidentId !== incident.id || received.service !== incident.service ||
				received.action !== 'restart' || received.observedStatus !== 'failed' ||
				!Number.isFinite(Date.parse(received.expiresAt))) {
				throw new Error('The server returned an invalid restart plan.');
			}
			plan = received;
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
			if (result.status !== 'verified' || result.service !== reviewed.service || !result.observedStatus ||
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

<Dialog open title="Review service restart" {onclose} locked={approving}>
	{#if loading}
		<p role="status" class="muted">Checking whether the service can be restarted…</p>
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
		{#if plan.risk}<p class="support-note"><strong>Risk</strong> {plan.risk.slice(0, 800)}</p>{/if}
		{#if expired}<p class="inline-error" role="alert">This restart plan has expired.</p>{/if}
		{#if approving}<p class="muted" role="status">Restarting and verifying the service…</p>{/if}
		<div class="actions">
			<Button class="push" onclick={onclose} disabled={approving}>Cancel</Button>
			{#if expired && !approving}
				<Button onclick={review}>Review a new plan</Button>
			{:else}
				<Button variant="danger" onclick={approve} disabled={approving}>Approve restart</Button>
			{/if}
		</div>
	{:else if failure}
		<p class="inline-error" role="alert">{failure.message}</p>
		{#if failure.status || failure.observed}
			<dl class="detail-list">
				{#if failure.status}<div><dt>Recovery status</dt><dd>{failure.status}</dd></div>{/if}
				{#if failure.observed}<div><dt>Observed service status</dt><dd>{failure.observed}</dd></div>{/if}
			</dl>
		{/if}
		<div class="actions"><Button class="push" onclick={onclose}>Close</Button></div>
	{/if}
</Dialog>
