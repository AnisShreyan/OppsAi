<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { HTMLButtonAttributes } from 'svelte/elements'
  import { cn } from '$lib/utils'

  let { children, variant = 'secondary', class: className, type = 'button', ...props }: HTMLButtonAttributes &
    { children?: Snippet; variant?: 'primary' | 'secondary' | 'ghost' } = $props()
</script>

<button {type} class={cn('button', `button-${variant}`, className)} {...props}>
  {@render children?.()}
</button>
