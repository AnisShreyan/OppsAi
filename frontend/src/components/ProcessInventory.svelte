<script lang="ts">
  import { ChevronRight, List } from '@lucide/svelte'
  import { api, APIError, type ProcessPage } from '$lib/api'
  import { formatBytes } from '$lib/format'
  import Button from './ui/Button.svelte'

  let { onLogout }: { onLogout: (notice?: string) => void } = $props()
  let page = $state<ProcessPage>()
  let cursors = $state<(number | null)[]>([null])
  let requested = $state(false)
  let pending = $state(false)
  let error = $state('')

  async function load(nextCursors: (number | null)[]) {
    if (pending) return
    requested = true
    pending = true
    error = ''
    try {
      page = await api.processes(nextCursors.at(-1) ?? null)
      cursors = nextCursors
    } catch (cause) {
      if (cause instanceof APIError && cause.status === 401) {
        onLogout('Your session ended. Sign in to continue.')
      } else {
        error = cause instanceof Error ? cause.message : 'Process information is unavailable.'
      }
    } finally {
      pending = false
    }
  }

  function nextPage() {
    if (page?.nextAfterPid != null) void load([...cursors, page.nextAfterPid])
  }
</script>

<details class="panel inventory-panel" ontoggle={(event) => {
  if (event.currentTarget.open && !requested) void load([null])
}}>
  <summary id="process-inventory-title">
    <span><List size={17} aria-hidden="true" /> Processes</span>
    <ChevronRight class="inventory-chevron" size={16} aria-hidden="true" />
  </summary>
  <div class="inventory-toolbar">
    <Button disabled={pending} onclick={() => load([null])}>Refresh processes</Button>
  </div>
  {#if error}<p class="alert inventory-message" role="alert">{error}</p>{/if}
  {#if pending && !page}
    <p class="inventory-message muted" role="status">Loading processes…</p>
  {:else if page && page.processes.length === 0}
    <p class="inventory-message muted">No processes on this page.</p>
  {:else if page}
    <table class="process-table" aria-labelledby="process-inventory-title" aria-busy={pending}>
      <thead><tr>
        <th scope="col">PID</th><th scope="col">Name</th><th scope="col">State</th>
        <th scope="col">CPU</th><th scope="col">Resident memory</th>
      </tr></thead>
      <tbody>
        {#each page.processes as process (process.pid)}
          <tr>
            <td>{process.pid}</td>
            <th scope="row">{process.name || 'Unavailable'}</th>
            <td class="capitalize">{process.state}</td>
            <td>{process.cpuPercent == null ? '—' : `${process.cpuPercent.toFixed(1)}%`}</td>
            <td>{process.memoryBytes == null ? '—' : formatBytes(process.memoryBytes)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  {#if page && (cursors.length > 1 || page.nextAfterPid != null)}
    <div class="process-pagination">
      <span class="muted">Page {cursors.length}</span>
      <Button disabled={pending || cursors.length < 2} onclick={() => load(cursors.slice(0, -1))}>Previous</Button>
      <Button disabled={pending || page.nextAfterPid == null} onclick={nextPage}>Next</Button>
    </div>
  {/if}
</details>
