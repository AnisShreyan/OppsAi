<script lang="ts">
	let { values, id }: { values: number[]; id: string } = $props();
	const path = $derived.by(() => {
		const low = Math.min(...values),
			high = Math.max(...values);
		const step = 330 / (values.length - 1);
		const y = (value: number) => (high === low ? 28 : 46 - (38 * (value - low)) / (high - low));
		return values
			.map((value, i) => {
				if (!i) return 'M0 ' + y(value);
				const mid = (i - 0.5) * step;
				return 'C' + [mid, y(values[i - 1]), mid, y(value), i * step, y(value)].join(' ');
			})
			.join('');
	});
</script>

{#if values.length > 1}
	<svg class="graph" viewBox="0 0 330 55" preserveAspectRatio="none" aria-hidden="true">
		<defs>
			<linearGradient {id} x2="0" y2="1">
				<stop stop-color="currentColor" stop-opacity=".3" />
				<stop offset="1" stop-color="currentColor" stop-opacity=".015" />
			</linearGradient>
		</defs>
		<path d={path + 'V55H0Z'} fill={'url(#' + id + ')'} />
		<path d={path} fill="none" stroke="currentColor" stroke-width="1.7" vector-effect="non-scaling-stroke" />
	</svg>
{:else}
	<div class="graph waiting">{values.length ? 'Waiting for samples…' : 'No sample yet'}</div>
{/if}
