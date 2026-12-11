<script lang="ts">
  import { onMount } from 'svelte'
  import { api, APIError, type SystemServiceDetail } from '$lib/api'
  import { formatBytes } from '$lib/format'
  import Button from './ui/Button.svelte'

  let { name, onClose, onLogout }: {
    name: string; onClose: () => void; onLogout: (notice: string) => void
  } = $props()

  let dialog: HTMLDialogElement
  let detail = $state<SystemServiceDetail>()
  let error = $state('')

  onMount(() => {
    dialog.showModal()
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  })

  async function load(signal: AbortSignal) {
    try {
      detail = await api.serviceDetail(name, signal)
    } catch (cause) {
      if (signal.aborted) return
      if (cause instanceof APIError && cause.status === 401) {
        onLogout('Your session ended. Sign in to continue.')
      } else {
        error = cause instanceof Error ? cause.message : 'Service details are unavailable.'
      }
    }
  }
</script>

<dialog bind:this={dialog} class="access-card service-dialog" aria-labelledby="service-detail-title" onclose={onClose}>
  <h2 id="service-detail-title">{name}</h2>
  {#if error}
    <p class="alert" role="alert">{error}</p>
  {:else if detail}
    {#if detail.description}<p class="muted service-description">{detail.description}</p>{/if}
    <dl class="setup-details">
      <div><dt>Load state</dt><dd>{detail.loadState ?? 'Unloaded'}</dd></div>
      <div><dt>Active state</dt><dd>{detail.activeState ?? '—'}</dd></div>
      <div><dt>Substate</dt><dd>{detail.subState ?? '—'}</dd></div>
      <div><dt>Unit file state</dt><dd>{detail.unitFileState ?? '—'}</dd></div>
      <div><dt>Main PID</dt><dd>{detail.mainPid ?? '—'}</dd></div>
      <div><dt>Tasks</dt><dd>{detail.tasksCurrent ?? '—'}</dd></div>
      <div><dt>Memory</dt><dd>{detail.memoryBytes == null ? '—' : formatBytes(detail.memoryBytes)}</dd></div>
      <div><dt>CPU time</dt><dd>{detail.cpuTimeSeconds == null ? '—' : `${detail.cpuTimeSeconds.toLocaleString(undefined, { maximumFractionDigits: 3 })} s`}</dd></div>
    </dl>
  {:else}
    <p role="status">Loading service details…</p>
  {/if}
  <div class="setup-actions"><Button onclick={() => { dialog.close() }}>Close</Button></div>
</dialog>
