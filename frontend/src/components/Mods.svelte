<script>
  import { createEventDispatcher } from 'svelte';
  import { api, fmtSize, fmtTime } from '../lib/api.js';

  export let state;
  const dispatch = createEventDispatcher();

  let filter = '';
  let busy = {};
  let expanded = {};

  $: mods = (state.mods || []).filter((m) =>
    m.name.toLowerCase().includes(filter.trim().toLowerCase())
  );

  function setBusy(key, v) {
    busy = { ...busy, [key]: v };
  }

  async function toggle(m) {
    setBusy(m.name, true);
    try {
      const res = await api.toggle(m.name, !m.enabled);
      dispatch('notify', {
        message: `${m.enabled ? '已停用' : '已启用'} ${m.name}${res.name !== m.name ? ' → ' + res.name : ''}`,
        kind: 'ok'
      });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      setBusy(m.name, false);
    }
  }

  async function backup(m) {
    setBusy('bk_' + m.name, true);
    try {
      const res = await api.backup(m.name);
      dispatch('notify', { message: `已备份 → ${res.file}`, kind: 'ok' });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      setBusy('bk_' + m.name, false);
    }
  }

  function statusBadge(m) {
    if (m.enabled) return { cls: 'ok', text: '启用中' };
    if (!m.active) return { cls: 'off', text: '已停用（改名）' };
    return { cls: 'warn', text: '游戏内已禁用' };
  }
</script>

<div class="panel">
  <div class="row">
    <h2 style="margin:0">Mods（{state.modCount ?? 0}）</h2>
    <div class="spacer"></div>
    <input type="text" placeholder="按名称过滤" bind:value={filter} />
  </div>

  {#if !mods.length}
    <p class="muted" style="margin-top:12px">没有匹配的 mod。</p>
  {:else}
    <table style="margin-top:12px">
      <thead>
        <tr>
          <th>名称</th>
          <th>状态</th>
          <th>文件</th>
          <th>大小</th>
          <th>脚本 / 覆盖本体</th>
          <th>备份</th>
          <th>最后修改</th>
          <th></th>
        </tr>
      </thead>
      <tbody>
        {#each mods as m (m.name)}
          {@const st = statusBadge(m)}
          <tr>
            <td>
              <div class="mono">{m.name}</div>
              {#if expanded[m.name]}
                <div class="detail">
                  <div class="muted">脚本文件（{m.scripts.length}）</div>
                  {#if m.scripts.length}
                    <ul>
                      {#each m.scripts as s}
                        <li class="mono">
                          {s}
                          {#if m.overrides.includes(s)}
                            <span class="badge info">覆盖本体</span>
                          {/if}
                        </li>
                      {/each}
                    </ul>
                  {:else}
                    <div class="muted">无脚本（纯资源 mod）</div>
                  {/if}
                  <div class="muted mono" style="margin-top:6px">{m.path}</div>
                </div>
              {/if}
            </td>
            <td><span class="badge {st.cls}">{st.text}</span></td>
            <td>{m.files}</td>
            <td class="nowrap">{fmtSize(m.size)}</td>
            <td>{m.scripts.length} / {m.overrides.length}</td>
            <td>{m.backups}</td>
            <td class="nowrap muted">{fmtTime(m.modTime)}</td>
            <td class="nowrap">
              <div class="row" style="gap:6px">
                <button
                  class="small"
                  on:click={() => (expanded = { ...expanded, [m.name]: !expanded[m.name] })}
                >
                  {expanded[m.name] ? '收起' : '详情'}
                </button>
                <button
                  class="small"
                  on:click={() => backup(m)}
                  disabled={busy['bk_' + m.name]}
                >
                  备份
                </button>
                <button
                  class="small {m.enabled ? '' : 'primary'}"
                  on:click={() => toggle(m)}
                  disabled={busy[m.name]}
                >
                  {m.enabled ? '停用' : '启用'}
                </button>
              </div>
            </td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .detail {
    margin-top: 8px;
    padding: 8px 10px;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 8px;
  }
  .detail ul {
    margin: 4px 0 0;
    padding-left: 18px;
    max-height: 220px;
    overflow: auto;
  }
</style>
