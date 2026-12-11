<script lang="ts">
  import { Network } from '@lucide/svelte'
  import type { NetworkInterface } from '$lib/api'

  let { interfaces, loading }: { interfaces?: NetworkInterface[] | null; loading: boolean } = $props()
</script>

<section class="panel network-panel" aria-labelledby="network-interfaces-title">
  <h2 id="network-interfaces-title"><Network size={17} aria-hidden="true" /> Network interfaces</h2>
  {#if loading}
    <p class="network-empty muted">Loading interfaces…</p>
  {:else if interfaces == null}
    <p class="network-empty muted">Interface information unavailable.</p>
  {:else if interfaces.length === 0}
    <p class="network-empty muted">No interfaces reported.</p>
  {:else}
    <table class="network-table" aria-labelledby="network-interfaces-title">
      <thead>
        <tr><th scope="col">Interface</th><th scope="col">State</th><th scope="col">MTU</th><th scope="col">IP addresses</th></tr>
      </thead>
      <tbody>
        {#each interfaces as iface (iface.index)}
          <tr>
            <th scope="row">
              {iface.name}
              {#if iface.loopback}<span class="network-kind muted">Loopback</span>{/if}
            </th>
            <td><span class="network-state" class:network-up={iface.up}>{iface.up ? 'Up' : 'Down'}</span></td>
            <td>{iface.mtu || '—'}</td>
            <td>
              {#if iface.addresses == null}
                <span class="muted">Unavailable</span>
              {:else if iface.addresses.length === 0}
                <span class="muted">No addresses</span>
              {:else}
                <ul class="interface-addresses">
                  {#each iface.addresses as address}<li>{address}</li>{/each}
                </ul>
              {/if}
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</section>
