<script lang="ts">
	import type { Snippet } from 'svelte';
	import { Dialog } from 'bits-ui';
	import { X } from '@lucide/svelte';
	import Button from './button.svelte';

	let { open, title, onclose, children, locked = false }: {
		open: boolean;
		title: string;
		onclose: () => void;
		children: Snippet;
		locked?: boolean;
	} = $props();
</script>

<Dialog.Root {open} onOpenChange={(value) => { if (!value) onclose(); }}>
	<Dialog.Portal>
		<Dialog.Overlay class="dialog-overlay" />
		<Dialog.Content class="dialog-content"
			escapeKeydownBehavior={locked ? 'ignore' : 'close'}
			interactOutsideBehavior={locked ? 'ignore' : 'close'}>
			<header class="dialog-header">
				<Dialog.Title level={2}>{title}</Dialog.Title>
				<Button variant="ghost" class="icon-button" aria-label="Close dialog" onclick={onclose} disabled={locked}><X size={18} /></Button>
			</header>
			<div class="dialog-body">{@render children()}</div>
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
