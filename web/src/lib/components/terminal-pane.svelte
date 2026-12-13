<script lang="ts">
	import { onMount } from 'svelte';
	import { Terminal } from '@xterm/xterm';
	import { FitAddon } from '@xterm/addon-fit';
	import '@xterm/xterm/css/xterm.css';
	import { errorMessage, pathParam, websocket } from '../api';
	import Button from './ui/button.svelte';

	let { path, active }: { path: string; active: boolean } = $props();
	let element: HTMLDivElement;
	let terminal: Terminal | undefined;
	let fit: FitAddon | undefined;
	let socket: WebSocket | undefined;
	let status = $state('Connecting');
	let clipboardError = $state('');

	$effect(() => {
		if (active) requestAnimationFrame(() => fit?.fit());
	});

	function connect() {
		terminal?.reset();
		status = 'Connecting';
		clipboardError = '';
		socket = websocket('/terminal/ws' + pathParam(path));
		socket.binaryType = 'arraybuffer';
		socket.onopen = () => {
			status = 'Connected';
			fit?.fit();
			resize();
		};
		socket.onmessage = ({ data }) => terminal?.write(typeof data === 'string' ? data : new Uint8Array(data));
		socket.onclose = () => { status = 'Disconnected'; };
		socket.onerror = () => { status = 'Connection failed'; };
	}

	function resize() {
		if (terminal && socket?.readyState === WebSocket.OPEN) {
			socket.send(JSON.stringify({ type: 'resize', cols: terminal.cols, rows: terminal.rows }));
		}
	}

	function send(value: string | Uint8Array<ArrayBuffer>) {
		if (socket?.readyState === WebSocket.OPEN) {
			socket.send(typeof value === 'string' ? new TextEncoder().encode(value) : value);
		}
	}

	async function copy() {
		clipboardError = '';
		const selection = terminal?.getSelection();
		if (!selection) return;
		try {
			await navigator.clipboard.writeText(selection);
		} catch (cause) {
			clipboardError = errorMessage(cause);
		}
	}

	async function paste() {
		clipboardError = '';
		try {
			terminal?.paste(await navigator.clipboard.readText());
			terminal?.focus();
		} catch (cause) {
			clipboardError = errorMessage(cause);
		}
	}

	onMount(() => {
		terminal = new Terminal({
			cursorBlink: true,
			fontFamily: 'ui-monospace, SFMono-Regular, Consolas, monospace',
			fontSize: 13,
			scrollback: 4000,
			theme: { background: '#111815', foreground: '#e8f1e9', cursor: '#9bddb2', selectionBackground: '#285744' }
		});
		fit = new FitAddon();
		terminal.loadAddon(fit);
		terminal.open(element);
		const observer = new ResizeObserver(() => {
			if (active) fit?.fit();
		});
		observer.observe(element);
		terminal.onData(send);
		terminal.onBinary((value) => send(Uint8Array.from(value, (character) => character.charCodeAt(0))));
		terminal.onResize(resize);
		terminal.attachCustomKeyEventHandler((event) => {
			if (event.type !== 'keydown' || !event.shiftKey || !(event.ctrlKey || event.metaKey)) return true;
			switch (event.key.toLowerCase()) {
				case 'c':
					void copy();
					return false;
				case 'v':
					void paste();
					return false;
				default:
					return true;
			}
		});
		connect();
		return () => {
			observer.disconnect();
			socket?.close();
			terminal?.dispose();
		};
	});
</script>

<div class="terminal-pane" hidden={!active}>
	<div class="terminal-toolbar">
		<span role="status">{status}</span>
		<span class="mono terminal-path">{path}</span>
		<div class="actions">
			<Button variant="ghost" onclick={copy}>Copy</Button>
			<Button variant="ghost" onclick={paste} disabled={status !== 'Connected'}>Paste</Button>
			{#if status === 'Disconnected' || status === 'Connection failed'}
				<Button variant="ghost" onclick={connect}>Reconnect</Button>
			{/if}
		</div>
	</div>
	{#if clipboardError}<p class="inline-error terminal-error" role="alert">{clipboardError}</p>{/if}
	<div class="terminal-surface" bind:this={element}></div>
</div>
