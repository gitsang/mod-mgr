<script>
  import { onMount, createEventDispatcher } from 'svelte';

  const dispatch = createEventDispatcher();
  let lines = [];
  let path = '';
  let loading = false;

  async function load() {
    loading = true;
    try {
      const res = await fetch('/api/log').then((r) => r.json());
      lines = res.lines || [];
      path = res.path;
    } catch (e) {
      dispatch('notify', { message: String(e), kind: 'error' });
    } finally {
      loading = false;
    }
  }

  onMount(load);
</script>

<div class="panel">
  <div class="row">
    <h2 style="margin:0">日志</h2>
    <div class="spacer"></div>
    <button on:click={load} disabled={loading}>{loading ? '读取中…' : '刷新'}</button>
  </div>
  <p class="muted" style="margin:8px 0 12px">文件：<span class="mono">{path}</span>（只保留最近 300 行）</p>
  {#if !lines.length}
    <p class="muted">暂无日志。</p>
  {:else}
    <pre class="log">{lines.join('\n')}</pre>
  {/if}
</div>
