<script>
  import { onMount, createEventDispatcher } from 'svelte';
  import { api, fmtTime } from '../lib/api.js';

  export let state;
  const dispatch = createEventDispatcher();

  let an = null;
  let loading = false;
  let err = '';
  let plans = {};
  let selected = {};
  let busyKey = '';
  let patchBackups = [];

  const planKey = (mod, rel) => `${mod}::${rel}`;

  async function load(force = false) {
    loading = true;
    err = '';
    try {
      an = await api.analysis(force);
      patchBackups = (await api.patchBackups()).backups || [];
    } catch (e) {
      err = e.message;
    } finally {
      loading = false;
    }
  }

  async function openPlan(mod, rel) {
    const key = planKey(mod, rel);
    busyKey = key;
    try {
      const plan = await api.patchPlan(mod, rel);
      plans = { ...plans, [key]: plan };
      const sel = {};
      for (const it of plan.items) if (it.ok) sel[it.name] = true;
      selected = { ...selected, [key]: sel };
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      busyKey = '';
    }
  }

  async function applyPlan(mod, rel) {
    const key = planKey(mod, rel);
    const sel = selected[key] || {};
    const names = Object.keys(sel).filter((n) => sel[n]);
    if (!names.length) {
      dispatch('notify', { message: '没有选中要修补的条目', kind: 'error' });
      return;
    }
    busyKey = key;
    try {
      const rec = await api.patchApply(mod, rel, names);
      dispatch('notify', {
        message: `已修补 ${rec.items.length} 项（备份 ID ${rec.id}，可回滚）`,
        kind: 'ok'
      });
      const next = { ...plans };
      delete next[key];
      plans = next;
      await load(true);
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      busyKey = '';
    }
  }

  async function rollback(id) {
    try {
      const res = await api.patchRollback(id);
      dispatch('notify', { message: `已回滚 → ${res.path}`, kind: 'ok' });
      await load(true);
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    }
  }

  function sevBadge(sev) {
    if (sev === 'fatal') return { cls: 'fatal', text: '致命' };
    if (sev === 'warn') return { cls: 'warn', text: '警告' };
    return { cls: 'ok', text: '正常' };
  }

  onMount(() => load(false));
</script>

<div class="panel">
  <div class="row">
    <h2 style="margin:0">脚本体检</h2>
    <div class="spacer"></div>
    <button class="primary" on:click={() => load(true)} disabled={loading}>
      {loading ? '分析中…' : '重新体检'}
    </button>
  </div>
  <p class="muted" style="margin:8px 0 0">
    逐个对比 mod 覆盖文件与本体 <code>content0\scripts</code>，找出本体有、mod 缺的函数与类级变量；
    若本体其它脚本调用了缺失函数，则判定为<strong>致命</strong>（游戏会因脚本编译失败而无法启动）。
  </p>
</div>

{#if err}
  <div class="panel"><span class="badge fatal">错误</span> {err}</div>
{:else if an}
  <div class="cards">
    <div class="card">
      <div class="num" style="color:var(--fatal)">{an.summary.fatal}</div>
      <div class="label">致命文件</div>
    </div>
    <div class="card">
      <div class="num" style="color:var(--warn)">{an.summary.warn}</div>
      <div class="label">警告文件</div>
    </div>
    <div class="card">
      <div class="num" style="color:var(--ok)">{an.summary.ok}</div>
      <div class="label">正常文件</div>
    </div>
    <div class="card">
      <div class="num">{an.summary.conflicts}</div>
      <div class="label">覆盖冲突</div>
    </div>
    <div class="card">
      <div class="num">{an.baseScripts}</div>
      <div class="label">本体脚本总数</div>
    </div>
  </div>

  {#if !an.merged && an.summary.overrides > 0}
    <div class="panel" style="margin-top:16px">
      <span class="badge warn">未合并</span>
      未发现 <code>Mods\mod0000_MergedFiles</code>：当前所有 mod 脚本都是<strong>整文件覆盖</strong>本体。
      多个 mod 覆盖同一文件时，只有加载顺序靠前的会生效；建议用 Remastered 版 Script Merger 合并。
    </div>
  {/if}

  {#if an.conflicts.length}
    <div class="panel">
      <h3>覆盖冲突（{an.conflicts.length}）</h3>
      <table>
        <thead><tr><th>本体脚本</th><th>覆盖它的 mod</th></tr></thead>
        <tbody>
          {#each an.conflicts as c}
            <tr>
              <td class="mono">{c.relPath}</td>
              <td>{c.mods.join('、')}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  {#each an.overrides as o (o.mod + o.relPath)}
    {@const b = sevBadge(o.severity)}
    {@const key = planKey(o.mod, o.relPath)}
    {@const plan = plans[key]}
    <div class="panel">
      <div class="row">
        <span class="badge {b.cls}">{b.text}</span>
        <span class="mono">{o.relPath}</span>
        <span class="badge info">{o.mod}</span>
        {#if o.baseNewer}
          <span class="badge warn">本体比 mod 新</span>
        {/if}
        <div class="spacer"></div>
        {#if o.missing.length}
          <button class="small" on:click={() => openPlan(o.mod, o.relPath)} disabled={busyKey === key}>
            修补方案
          </button>
        {/if}
      </div>

      {#if o.missing.length}
        <table style="margin-top:10px">
          <thead>
            <tr>
              <th>缺失项</th><th>类型</th><th>所属类</th><th>本体行号</th><th>声明</th><th>本体引用处</th>
            </tr>
          </thead>
          <tbody>
            {#each o.missing as it}
              <tr>
                <td class="mono">
                  {it.name}
                  {#if it.fatal}<span class="badge fatal">致命</span>{/if}
                </td>
                <td>{it.kind === 'func' ? '函数' : '变量'}</td>
                <td class="mono">{it.class || '-'}</td>
                <td>{it.line}</td>
                <td class="mono">{it.sig}</td>
                <td class="mono muted">
                  {#if it.usedIn && it.usedIn.length}
                    {#each it.usedIn as u}{u}<br />{/each}
                  {:else}—{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {:else}
        <p class="muted" style="margin:10px 0 0">未发现缺失的函数或类级变量。</p>
      {/if}

      {#if plan}
        <div class="plan">
          <h3>修补方案</h3>
          {#if !plan.items.length}
            <p class="muted">没有需要修补的内容。</p>
          {:else}
            <table>
              <thead><tr><th style="width:36px"></th><th>条目</th><th>插入类</th><th>说明</th></tr></thead>
              <tbody>
                {#each plan.items as it}
                  <tr>
                    <td>
                      <input
                        type="checkbox"
                        disabled={!it.ok}
                        checked={!!(selected[key] || {})[it.name]}
                        on:change={(e) =>
                          (selected = {
                            ...selected,
                            [key]: { ...(selected[key] || {}), [it.name]: e.currentTarget.checked }
                          })}
                      />
                    </td>
                    <td class="mono">{it.kind === 'func' ? 'function' : 'var'} {it.name}</td>
                    <td class="mono">{it.target || '-'}</td>
                    <td class="muted">{it.ok ? '可自动插入' : it.note}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
            <div class="row" style="margin-top:10px">
              <button
                class="primary"
                on:click={() => applyPlan(o.mod, o.relPath)}
                disabled={busyKey === key || !plan.canApply}
              >
                应用修补（自动备份，可回滚）
              </button>
              <button on:click={() => (plans = { ...plans, [key]: null })}>收起</button>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/each}

  <div class="panel">
    <h3>修补记录（{patchBackups.length}）</h3>
    {#if !patchBackups.length}
      <p class="muted" style="margin:0">还没有做过自动修补。</p>
    {:else}
      <table>
        <thead><tr><th>时间</th><th>Mod / 文件</th><th>条目</th><th>状态</th><th></th></tr></thead>
        <tbody>
          {#each patchBackups as p}
            <tr>
              <td class="nowrap muted">{fmtTime(p.time)}</td>
              <td class="mono">{p.mod} / {p.relPath}</td>
              <td class="mono">{p.items.join(', ')}</td>
              <td>
                {#if p.rolled}<span class="badge off">已回滚</span>
                {:else}<span class="badge ok">已应用</span>{/if}
              </td>
              <td>
                <button class="small" on:click={() => rollback(p.id)} disabled={p.rolled}>回滚</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>
{/if}

<style>
  .plan {
    margin-top: 12px;
    padding: 12px;
    border: 1px dashed var(--border);
    border-radius: 8px;
    background: var(--bg);
  }
</style>
