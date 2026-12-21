<script lang="ts">
	import { Sparkles } from '@lucide/svelte';
	import { api, errorMessage } from '../api';
	import Button from './ui/button.svelte';

	type Check = { status: 'healthy' } | {
		status: 'approval_required';
		id: string;
		expiresAt: string;
		command: string[];
		check: string[];
	};
	let plan = $state<Extract<Check, { status: 'approval_required' }>>();
	let busy = $state(false);
	let error = $state('');
	let notice = $state('');

	async function check() {
		if (busy) return;
		busy = true;
		plan = undefined;
		error = '';
		notice = '';
		try {
			const result = await api<Check>('/recovery/podman-worker', 'POST', {});
			if (result.status === 'healthy') notice = 'The rootless Podman worker passed its API check.';
			else plan = result;
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			busy = false;
		}
	}

	async function approve() {
		if (!plan || busy) return;
		const id = plan.id;
		plan = undefined;
		busy = true;
		error = '';
		try {
			const outcome = await api<{ status: string }>('/recovery/podman-worker/' + encodeURIComponent(id) + '/approve', 'POST', { confirmed: true });
			if (outcome.status !== 'verified') throw new Error('Worker recovery was not verified.');
			notice = 'Verified recovery. The rootless Podman API is responding again.';
		} catch (cause) {
			error = errorMessage(cause);
		} finally {
			busy = false;
		}
	}
</script>

<section class="card form">
	<h3>OppsAi Podman worker</h3>
	<p>Check the dedicated rootless deployment worker. If the API check fails, review a repair plan for the worker’s user service.</p>
	{#if error}<p class="inline-error" role="alert">{error}</p>{/if}
	{#if notice}<p class="inline-notice" role="status">{notice}</p>{/if}
	{#if plan}
		<p>Both commands run as the deployment worker account through its systemd user bus. Restarting the API can interrupt deployment requests.</p>
		<div><strong>Repair command and arguments</strong><pre class="logs">{JSON.stringify(plan.command)}</pre></div>
		<div><strong>Verification command and arguments</strong><pre class="logs">{JSON.stringify(plan.check)}</pre></div>
		<p>The check must return <code>true</code>. Approval expires at {new Date(plan.expiresAt).toLocaleTimeString()}.</p>
		<div class="actions">
			<Button onclick={() => (plan = undefined)}>Cancel</Button>
			<Button variant="primary" onclick={approve}>Approve worker repair</Button>
		</div>
	{:else}
		<Button onclick={check} disabled={busy}><Sparkles size={16} />{busy ? 'Checking Podman worker…' : 'Fix Podman worker'}</Button>
	{/if}
</section>
