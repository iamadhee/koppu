<script lang="ts">
  import { ICONS, type IconName } from '../lib/icons';
  let { n }: { n: IconName } = $props();
</script>

<!-- The icons are constants in the source, so the HTML is safe. -->
<svg class="i" viewBox="0 0 24 24" aria-hidden="true">{@html ICONS[n]}</svg>
