<script lang="ts">
  import type { Snippet } from 'svelte'
  let { label, value, detail, percent = null, icon }: {
    label: string; value: string; detail: string; percent?: number | null; icon: Snippet;
  } = $props()
</script>
<section class="metric">
  <div class="metric-label">{@render icon()} <h2>{label}</h2></div>
  <div class="metric-value">{value}</div>
  {#if percent !== null}<progress max="100" value={percent} aria-label={label}></progress>{/if}
  <p>{detail}</p>
</section>
