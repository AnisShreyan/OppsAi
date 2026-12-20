<script lang="ts">
	import { onMount } from 'svelte';
	import { Activity, Cpu, Database, HardDrive, Network, RefreshCw, Server, Boxes, Folder, TerminalSquare, CircleAlert, ArrowUpRight } from '@lucide/svelte';
	import { api, errorMessage, formatBytes, websocket, type Overview } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';

	const features = [
		{ page: 'projects', label: 'Projects', detail: 'Discover workloads and deploy releases', icon: Boxes },
		{ page: 'services', label: 'Services', detail: 'Inspect services and view logs', icon: Activity },
		{ page: 'files', label: 'Files', detail: 'Browse and edit workspace files', icon: Folder },
		{ page: 'terminal', label: 'Terminal', detail: 'Open a shell in the workspace', icon: TerminalSquare },
		{ page: 'incidents', label: 'Incidents', detail: 'Review alerts and recovery status', icon: CircleAlert }
	];
	let overview = $state<Overview>();
	let loading = $state(true);
	let error = $state('');
	let connection = $state<'connecting' | 'live' | 'offline'>('connecting');
	let socket: WebSocket | undefined;
	let reconnect: ReturnType<typeof setTimeout> | undefined;
	let disposed = false;
	let sampled = $state<Date>();
	let receiveRate = $state<number>();
	let sendRate = $state<number>();
	let samples = 0;

	function record(value: Overview) {
		const previous = overview;
		const timestamp = new Date();
		const duration = sampled ? (timestamp.getTime() - sampled.getTime()) / 1000 : 0;
		receiveRate = undefined;
		sendRate = undefined;
		if (previous && duration > 0) {
			if (value.networkReceived != null && previous.networkReceived != null) {
				receiveRate = Math.max(0, value.networkReceived - previous.networkReceived) / duration;
			}
			if (value.networkSent != null && previous.networkSent != null) {
				sendRate = Math.max(0, value.networkSent - previous.networkSent) / duration;
			}
		}
		overview = value;
		samples++;
		sampled = timestamp;
		error = '';
		loading = false;
	}

	async function load() {
		const before = samples;
		loading = true;
		error = '';
		try {
			const value = await api<Overview>('/overview');
			if (!disposed && samples === before) record(value);
		} catch (cause) {
			if (!disposed && samples === before) error = errorMessage(cause);
		} finally {
			loading = false;
		}
	}

	function connect() {
		if (disposed) return;
		socket = websocket('/overview/ws');
		socket.onmessage = (event) => {
			try {
				const value = JSON.parse(event.data) as Overview | null;
				if (typeof value?.hostname !== 'string') throw new Error('Invalid overview sample');
				record(value);
				connection = 'live';
			} catch {
				connection = 'offline';
				socket?.close();
			}
		};
		socket.onclose = ({ code }) => {
			connection = 'offline';
			if (disposed) return;
			if (code === 1008) {
				window.dispatchEvent(new Event('oppsai-session-ended'));
				return;
			}
			reconnect = setTimeout(connect, 3500);
		};
		socket.onerror = () => { connection = 'offline'; };
	}

	onMount(() => {
		void load();
		connect();
		return () => {
			disposed = true;
			clearTimeout(reconnect);
			socket?.close();
		};
	});

	function uptime(seconds: number) {
		const days = Math.floor(seconds / 86400);
		const hours = Math.floor(seconds % 86400 / 3600);
		const minutes = Math.floor(seconds % 3600 / 60);
		if (days) return days + 'd ' + hours + 'h';
		if (hours) return hours + 'h ' + minutes + 'm';
		return minutes + 'm';
	}

	const resources = $derived(overview ? [
		{ label: 'CPU utilization', value: overview.cpuPercent, icon: Cpu },
		{ label: 'Memory utilization', value: overview.ramPercent, icon: Database },
		{ label: 'Disk usage', value: overview.diskPercent, icon: HardDrive }
	] : []);
</script>

{#if overview}
	<div class="host-panel panel">
		<div class="host-icon"><Server size={23} /></div>
		<div class="host-details">
			<h2>{overview.hostname || 'Server'}</h2>
			<p>{overview.distribution || 'Distribution unavailable'}</p>
		</div>
		<div class="host-uptime"><span>Uptime</span><strong>{overview.uptimeSeconds == null ? '—' : uptime(overview.uptimeSeconds)}</strong></div>
		<div class:connected={connection === 'live'} class="connection" role="status">
			<i></i>{connection === 'live' ? 'Live updates' : connection === 'connecting' ? 'Connecting' : 'Live updates disconnected'}
		</div>
	</div>
	{#if error}<p class="inline-error" role="alert">{error}</p>{/if}

	<section class="section" aria-labelledby="resources-heading">
		<div class="section-heading">
			<h2 id="resources-heading">System resources</h2>
			<div class="actions">
				{#if sampled}<span>Sampled {sampled.toLocaleTimeString()}</span>{/if}
				{#if connection !== 'live'}<Button class="icon-button" aria-label="Refresh overview" onclick={load} disabled={loading}><RefreshCw size={16} /></Button>{/if}
			</div>
		</div>
		<div class="metric-grid">
			{#each resources as metric (metric.label)}
				<article class="panel metric">
					<div class="metric-caption"><metric.icon size={17} />{metric.label}</div>
					<div class="metric-value">{metric.value == null ? '—' : metric.value.toLocaleString(undefined, { maximumFractionDigits: 1 }) + '%'}</div>
					{#if metric.value != null}<progress aria-label={metric.label} max="100" value={metric.value}></progress>{/if}
				</article>
			{/each}
		</div>
	</section>

	<div class="overview-bottom section">
		<section class="panel info-panel" aria-labelledby="workloads-heading">
			<h2 id="workloads-heading"><Activity size={17} /> Workloads</h2>
			<dl class="detail-list">
				<div><dt><a href="#services">Running services</a></dt><dd>{overview.runningServices ?? '—'}</dd></div>
				<div><dt><a href="#projects">Registered projects</a></dt><dd>{overview.projects ?? '—'}</dd></div>
				<div><dt><a href="#incidents">Active incidents</a></dt><dd>{overview.activeIncidents ?? '—'}</dd></div>
			</dl>
		</section>
		<section class="panel info-panel" aria-labelledby="network-heading">
			<h2 id="network-heading"><Network size={17} /> Network activity</h2>
			<dl class="detail-list">
				<div><dt>Received</dt><dd>{formatBytes(overview.networkReceived)}</dd></div>
				<div><dt>Sent</dt><dd>{formatBytes(overview.networkSent)}</dd></div>
				<div><dt>Current rate ↓ / ↑</dt><dd>{connection === 'live' && receiveRate !== undefined && sendRate !== undefined ? formatBytes(receiveRate) + '/s / ' + formatBytes(sendRate) + '/s' : '—'}</dd></div>
			</dl>
		</section>
	</div>
{:else}
	<State {loading} {error} retry={load} />
{/if}

<section class="section" aria-labelledby="feature-heading">
	<div class="section-heading"><h2 id="feature-heading">Dashboard tools</h2></div>
	<ul class="feature-grid">
		{#each features as feature (feature.page)}
			<li><a class="panel feature-link" href={'#' + feature.page}>
				<span class="project-card-icon"><feature.icon size={17} /></span>
				<span><strong>{feature.label}</strong><small>{feature.detail}</small></span>
				<ArrowUpRight class="feature-arrow" size={15} />
			</a></li>
		{/each}
	</ul>
</section>
