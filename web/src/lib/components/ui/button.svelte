<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';
	import { cn } from '../../utils';

	type Props = HTMLButtonAttributes & {
		variant?: 'primary' | 'outline' | 'ghost' | 'danger';
		children?: Snippet;
	};

	let { variant = 'outline', children, class: className, type = 'button', ...rest }: Props = $props();
</script>

<button {type} {...rest} class={cn('button', 'button-' + variant, className)}>
	{@render children?.()}
</button>
