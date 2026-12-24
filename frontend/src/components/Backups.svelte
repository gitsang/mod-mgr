<script>
  import { onMount, createEventDispatcher } from 'svelte';
  import { api, fmtSize, fmtTime } from '../lib/api.js';

  const dispatch = createEventDispatcher();
  let list = [];
  let dir = '';
  let loading = false;
  let force = false;
  let busy = '';

  async function load() {
    loading = true;
    try {
      const res = await api.backups();
      list = res.backups || [];
      dir = res.dir;
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      loading = false;
    }
  }

  async function restore(b) {
    busy = b.file;
    try {
      const res = await api.restore(b.file, force);
      dispatch('notify', { message: `已还原 → Mods\\${res.name}`, kind: 'ok' });
      dispatch('refresh');
      await load();
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      busy = '';
    }
  }

  async function remove(b) {
    busy = b.file;
    try {
      await api.delBackup(b.file);
      dispatch('notify', { message: `已删除备份 ${b.file}`, kind: 'ok' });
      await load();
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      busy = '';
    }
  }

  onMount(load);
</script>

<div class="panel">
  <div class="row">
    <h2 style="margin:0">备份（{list.length}）</h2>
    <div class="spacer"></div>
    <label class="row" style="gap:6px">
      <input type="checkbox" bind:checked={force} /> 覆盖已存在的同名 mod
    </label>
    <button on:click={load} disabled={loading}>{loading ? '读取中…' : '刷新'}</button>
  </div>
  <p class="muted" style="margin:8px 0 0">
    备份是整个 mod 目录的 zip，存在 <code class="mono">{dir}</code>。还原时会解压回
    <code>Mods\&lt;mod&gt;</code>；勾选「覆盖」时，原有目录会被改名为
    <code>off_&lt;mod&gt;.replaced-时间戳</code> 保留。
  </p>

  {#if !list.length}
    <p class="muted" style="margin-top:12px">还没有备份。在 Mods 页签点「备份」即可生成。</p>
  {:else}
    <table style="margin-top:12px">
      <thead><tr><th>时间</th><th>Mod</th><th>文件</th><th>大小</th><th></th></tr></thead>
      <tbody>
        {#each list as b (b.file)}
          <tr>
            <td class="nowrap muted">{fmtTime(b.time)}</td>
            <td class="mono">{b.mod}</td>
            <td class="mono">{b.file}</td>
            <td class="nowrap">{fmtSize(b.size)}</td>
            <td class="nowrap">
              <div class="row" style="gap:6px">
                <button class="small primary" on:click={() => restore(b)} disabled={busy === b.file}>
                  还原
                </button>
                <button class="small danger" on:click={() => remove(b)} disabled={busy === b.file}>
                  删除
                </button>
              </div>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>
