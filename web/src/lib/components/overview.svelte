<script lang="ts">
	import { onMount } from 'svelte';
	import { Network, Activity, Cpu, MemoryStick, HardDrive, ArrowDownUp, Server, Plus, RefreshCw } from '@lucide/svelte';
	import { api, errorMessage, formatBytes, websocket, type Overview } from '../api';
	import State from './state.svelte';
	import Button from './ui/button.svelte';
	import Sparkline from './sparkline.svelte';

	let { monitoring = false, onnew }: { monitoring?: boolean; onnew?: () => void } = $props();
	let history = $state<number[][]>([[], [], [], []]);
	let stale = $state(false);
	let lastLive = 0;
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

	const streamStatus = $derived.by(() => {
		if (stale) return 'Stale';
		if (connection === 'connecting') return 'Connecting';
		if (connection === 'offline') return 'Live updates disconnected';
		return sampled ? 'Online' : 'Waiting for sample';
	});

	function record(value: Overview) {
		const previous = overview;
		// WebSocket heartbeats can contain the same cached sample for several frames.
		if (value.sampledAt === null) return;
		const timestamp = value.sampledAt ? new Date(value.sampledAt) : new Date();
		if (!Number.isFinite(timestamp.getTime())) throw new Error('Invalid sample time');
		if (value.sampledAt && sampled && timestamp <= sampled) {
			error = '';
			return;
		}
		const duration = sampled ? (timestamp.getTime() - sampled.getTime()) / 1000 : 0;
		receiveRate = undefined;
		sendRate = undefined;
		if (previous && previous.hostname === value.hostname && duration >= 0.5 && duration < 45) {
			if (
				value.networkReceived != null &&
				previous.networkReceived != null &&
				value.networkReceived >= previous.networkReceived
			) {
				receiveRate = (value.networkReceived - previous.networkReceived) / duration;
			}
			if (value.networkSent != null && previous.networkSent != null && value.networkSent >= previous.networkSent) {
				sendRate = (value.networkSent - previous.networkSent) / duration;
			}
		}
		if (duration >= 45 || previous?.hostname !== value.hostname) history = [[], [], [], []];
		history = [value.cpuPercent, value.ramPercent, value.diskPercent, receiveRate].map((v, i) =>
			v == null ? [] : [...history[i].slice(-66), v]
		);
		stale = Date.now() - timestamp.getTime() > 45000;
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
		lastLive = Date.now();
		socket = websocket('/overview/ws');
		socket.onmessage = (event) => {
			try {
				const value = JSON.parse(event.data) as Overview | null;
				if (typeof value?.hostname !== 'string') throw new Error('Invalid overview sample');
				lastLive = Date.now();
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
		socket.onerror = () => {
			connection = 'offline';
		};
	}

	onMount(() => {
		void load();
		connect();
		const timer = setInterval(() => {
			stale = !!sampled && Date.now() - sampled.getTime() > 45000;
			if (socket && socket.readyState < WebSocket.CLOSING && Date.now() - lastLive > 12000) {
				connection = 'offline';
				socket?.close();
			}
			if (connection !== 'live' && !loading) void load();
		}, 5000);
		return () => {
			disposed = true;
			clearInterval(timer);
			clearTimeout(reconnect);
			socket?.close();
		};
	});

	function uptime(seconds: number) {
		const days = Math.floor(seconds / 86400);
		const hours = Math.floor((seconds % 86400) / 3600);
		const minutes = Math.floor((seconds % 3600) / 60);
		if (days) return days + 'd ' + hours + 'h';
		if (hours) return hours + 'h ' + minutes + 'm';
		return minutes + 'm';
	}

	function percent(value?: number | null) {
		return value == null ? '—' : value.toFixed(1) + '%';
	}
	function capacity(used?: number | null, total?: number | null, ratio?: number | null) {
		return {
			value: used == null ? percent(ratio) : formatBytes(used),
			detail: used != null && total != null ? 'of ' + formatBytes(total) : 'in use'
		};
	}
	const resources = $derived([
		{
			label: 'CPU usage',
			value: percent(overview?.cpuPercent),
			detail: overview?.logicalCPUs ? overview.logicalCPUs + ' vCPU' : 'utilization',
			icon: Cpu,
			color: 'accent'
		},
		{
			label: 'Memory',
			...capacity(overview?.ramUsed, overview?.ramTotal, overview?.ramPercent),
			icon: MemoryStick,
			color: 'blue'
		},
		{
			label: 'Disk space',
			...capacity(overview?.diskUsed, overview?.diskTotal, overview?.diskPercent),
			icon: HardDrive,
			color: 'violet'
		},
		{
			label: 'Network',
			value: receiveRate == null ? '—' : formatBytes(receiveRate) + '/s',
			detail: '↓ inbound',
			icon: ArrowDownUp,
			color: 'amber'
		}
	]);
</script>

<div class="bar hero host">
	<div class="row">
		<div class="hostlogo"><Server size={27} /></div>
		<div>
			<div class="row">
				<h1>{overview?.hostname || 'VPS'}</h1>
				<span
					class="tag"
					class:mint={connection === 'live' && !!sampled && !stale}
					class:warn={stale || connection === 'offline'}
					role="status"
				>
					<i class="dot"></i>{streamStatus}
				</span>
				{#if connection !== 'live'}<Button
						class="icon-button"
						aria-label="Refresh overview"
						onclick={load}
						disabled={loading}
					>
						<RefreshCw size={16} />
					</Button>{/if}
			</div>
			{#if overview}<small>
					{overview.distribution || 'Distribution unavailable'}
					{#if overview.logicalCPUs}
						  ·   {overview.logicalCPUs} vCPU{/if}{#if overview.ramTotal}
						  ·   {formatBytes(overview.ramTotal)} RAM{/if}   ·   {overview.uptimeSeconds == null
						? 'Uptime unavailable'
						: 'Up ' + uptime(overview.uptimeSeconds)}
					{#if sampled && (stale || connection !== 'live')}
						· Sampled {sampled.toLocaleTimeString()}{/if}
				</small>{/if}
		</div>
	</div>
	{#if onnew}<Button variant="primary" onclick={() => onnew?.()}><Plus size={17} />New project</Button>{/if}
</div>
{#if error}<State {error} retry={load} />{/if}
<div class="stats">
	{#each resources as metric, i}
		<div class="card" style:--c={'var(--' + metric.color + ')'}>
			<div class="row"><metric.icon size={18} />{metric.label}</div>
			<div
				class="num"
				title={i === 1 ? percent(overview?.ramPercent) : i === 2 ? percent(overview?.diskPercent) : undefined}
			>
				<strong>{metric.value}</strong>
				<small>{metric.detail}</small>
			</div>
			<Sparkline id={'metric-' + i} values={history[i]} />
		</div>
	{/each}
</div>
{#if monitoring && overview}
	<div class="settings-grid">
		<section class="panel info-panel" aria-labelledby="workloads-heading">
			<h2 id="workloads-heading"><Activity size={17} /> Workloads</h2>
			<dl class="detail-list">
				<div>
					<dt><a href="#services">Running services</a></dt>
					<dd>{overview.runningServices ?? '—'}</dd>
				</div>
				<div>
					<dt><a href="#projects">Registered projects</a></dt>
					<dd>{overview.projects ?? '—'}</dd>
				</div>
				<div>
					<dt><a href="#incidents">Active incidents</a></dt>
					<dd>{overview.activeIncidents ?? '—'}</dd>
				</div>
			</dl>
		</section>
		<section class="panel info-panel" aria-labelledby="network-heading">
			<h2 id="network-heading"><Network size={17} /> Network activity</h2>
			<dl class="detail-list">
				<div>
					<dt>Received</dt>
					<dd>{formatBytes(overview.networkReceived)}</dd>
				</div>
				<div>
					<dt>Sent</dt>
					<dd>{formatBytes(overview.networkSent)}</dd>
				</div>
				<div>
					<dt>Current rate ↓ / ↑</dt>
					<dd>
						{!stale && receiveRate !== undefined && sendRate !== undefined
							? formatBytes(receiveRate) + '/s / ' + formatBytes(sendRate) + '/s'
							: '—'}
					</dd>
				</div>
			</dl>
		</section>
	</div>
{/if}
