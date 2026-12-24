<script>
  import { createEventDispatcher } from 'svelte';
  import { api, fmtSize, fmtTime } from '../lib/api.js';

  export let state;
  const dispatch = createEventDispatcher();

  let filter = '';
  let busy = {};
  let details = {}; // id -> ModDetail
  let edit = {}; // id -> {name, note}
  let bindInput = {}; // id -> 手动绑定输入
  let detectInfo = {}; // id -> DetectResult
  let globalBusy = '';

  $: mods = (state.mods || []).filter((m) => {
    const q = filter.trim().toLowerCase();
    if (!q) return true;
    return (
      (m.name || '').toLowerCase().includes(q) ||
      (m.dirName || '').toLowerCase().includes(q) ||
      (m.note || '').toLowerCase().includes(q) ||
      (m.id || '').toLowerCase().includes(q)
    );
  });

  function setBusy(key, v) {
    busy = { ...busy, [key]: v };
  }
  const notify = (message, kind = 'ok') => dispatch('notify', { message, kind });

  async function run(key, fn, okMsg) {
    setBusy(key, true);
    try {
      const res = await fn();
      if (okMsg) notify(typeof okMsg === 'function' ? okMsg(res) : okMsg, 'ok');
      dispatch('refresh');
      return res;
    } catch (e) {
      notify(e.message, 'error');
      return null;
    } finally {
      setBusy(key, false);
    }
  }

  async function loadDetail(m) {
    if (details[m.id]) {
      const next = { ...details };
      delete next[m.id];
      details = next;
      return;
    }
    setBusy('d_' + m.id, true);
    try {
      const d = await api.modDetail(m.id);
      details = { ...details, [m.id]: d };
      edit = { ...edit, [m.id]: { name: d.mod.name, note: d.mod.note || '' } };
    } catch (e) {
      notify(e.message, 'error');
    } finally {
      setBusy('d_' + m.id, false);
    }
  }

  async function reloadDetail(id) {
    try {
      const d = await api.modDetail(id);
      details = { ...details, [id]: d };
      edit = { ...edit, [id]: { name: d.mod.name, note: d.mod.note || '' } };
    } catch (e) {
      notify(e.message, 'error');
    }
  }

  const toggle = (m) =>
    run('t_' + m.id, () => api.toggle(m.id, !m.status.enabled), (r) =>
      `${m.status.enabled ? '已停用' : '已启用'} ${m.name}（目录 ${r.dirName}）`
    );

  const backup = (m) =>
    run('b_' + m.id, () => api.backup(m.id), (r) => `已备份 ${m.name} → ${r.file}`);

  async function rollback(m, file) {
    if (
      !confirm(
        `回滚会把 ${m.name} 还原成备份里的内容，当前目录会被替换。\n确定继续？`
      )
    )
      return;
    const res = await run('r_' + m.id, () => api.rollback(m.id, file), (r) =>
      `已回滚 ${m.name} → ${r.dirName}`
    );
    if (res && details[m.id]) await reloadDetail(m.id);
  }

  async function update(m) {
    if (
      !confirm(
        `更新 ${m.name}？\n会先自动备份，再下载最新版本并替换目录内容。`
      )
    )
      return;
    const res = await run('u_' + m.id, () => api.update(m.id), (r) =>
      `已更新 ${m.name}：${r.oldVersion || '?'} → ${r.newVersion || '?'}（备份 ${r.backup}）`
    );
    if (res && details[m.id]) await reloadDetail(m.id);
  }

  async function saveMeta(m) {
    const e = edit[m.id] || {};
    const res = await run('m_' + m.id, () => api.saveMeta(m.id, e.name, e.note), '已保存');
    if (res) await reloadDetail(m.id);
  }

  async function bind(m, q) {
    const query = (q ?? bindInput[m.id] ?? '').trim();
    if (!query) {
      notify('先填 Nexus 链接或 mod ID', 'error');
      return;
    }
    const res = await run('bind_' + m.id, () => api.bind(m.id, query), (r) =>
      `已绑定 Nexus ${r.modId}${r.version ? '（已装版本 ' + r.version + '）' : ''}`
    );
    if (res) {
      bindInput = { ...bindInput, [m.id]: '' };
      const next = { ...detectInfo };
      delete next[m.id];
      detectInfo = next;
      await reloadDetail(m.id);
    }
  }

  async function unbind(m) {
    const res = await run('bind_' + m.id, () => api.unbind(m.id), '已解除绑定');
    if (res) await reloadDetail(m.id);
  }

  async function detect(m) {
    setBusy('det_' + m.id, true);
    try {
      const res = await api.detect(m.id);
      const r = (res.results || [])[0];
      if (r) {
        detectInfo = { ...detectInfo, [m.id]: r };
        if (r.bound) {
          notify(`已自动绑定：${r.reason}`, 'ok');
          await reloadDetail(m.id);
        } else {
          notify(r.reason || '没能自动识别，请手动绑定', 'error');
        }
      }
      dispatch('refresh');
    } catch (e) {
      notify(e.message, 'error');
    } finally {
      setBusy('det_' + m.id, false);
    }
  }

  async function detectAll() {
    globalBusy = 'detect';
    try {
      const res = await api.detect('');
      const results = res.results || [];
      const bound = results.filter((r) => r.bound).length;
      const map = { ...detectInfo };
      for (const r of results) map[r.id] = r;
      detectInfo = map;
      notify(`自动识别完成：绑定 ${bound} / 待处理 ${results.length - bound}`, bound ? 'ok' : 'error');
      dispatch('refresh');
    } catch (e) {
      notify(e.message, 'error');
    } finally {
      globalBusy = '';
    }
  }

  async function checkUpdates(ids) {
    globalBusy = 'update';
    try {
      const res = await api.checkUpdates(ids);
      const results = res.results || [];
      const avail = results.filter((r) => r.update === 'available').length;
      const errs = results.filter((r) => r.error).length;
      notify(
        `检查更新完成：${avail} 个可更新${errs ? `，${errs} 个失败` : ''}`,
        avail ? 'ok' : 'ok'
      );
      dispatch('refresh');
    } catch (e) {
      notify(e.message, 'error');
    } finally {
      globalBusy = '';
    }
  }

  async function renameDir(m) {
    const next = prompt('新的目录名（不含 off_ 前缀）', m.dirName);
    if (!next || next === m.dirName) return;
    const res = await run('rd_' + m.id, () => api.renameDir(m.id, next), '已重命名目录');
    if (res) await reloadDetail(m.id);
  }

  async function forget(m) {
    if (!confirm(`从管理器里移除 ${m.name} 的记录？（不会删除磁盘文件）`)) return;
    await run('f_' + m.id, () => api.forget(m.id), '已移除记录');
  }

  // ---- 展示辅助 ----
  function statusBadges(m) {
    const out = [];
    const s = m.status;
    if (s.missing) out.push({ cls: 'fatal', text: '目录丢失' });
    else if (!s.enabled) out.push({ cls: 'off', text: s.active ? '游戏内已禁用' : '已停用' });
    else out.push({ cls: 'ok', text: '启用中' });

    if (s.health === 'fatal') out.push({ cls: 'fatal', text: '脚本致命' });
    else if (s.health === 'warn') out.push({ cls: 'warn', text: '脚本警告' });
    else if (s.health === 'ok') out.push({ cls: 'ok', text: '脚本正常' });

    if (s.nexus === 'unbound') out.push({ cls: 'warn', text: '未绑定 Nexus' });
    else if (s.update === 'available') out.push({ cls: 'info', text: '有更新' });
    else if (s.update === 'upToDate') out.push({ cls: 'off', text: '已是最新' });
    else if (s.update === 'ahead') out.push({ cls: 'off', text: '本地更新' });
    else out.push({ cls: 'off', text: '版本未知' });
    return out;
  }

  const boundByText = {
    install: '安装时自动绑定',
    'auto-file': '包内链接识别',
    'auto-name': '名称匹配',
    manual: '手动绑定'
  };
  const versionSourceText = {
    install: '安装记录',
    file: '指定文件',
    guess: '按时间推测',
    manual: '手动指定'
  };
</script>

<div class="panel">
  <div class="row">
    <h2 style="margin:0">Mods（{state.modCount ?? 0}）</h2>
    <div class="spacer"></div>
    <input type="text" placeholder="按名称 / 目录 / 备注 / id 过滤" bind:value={filter} />
    <button
      on:click={detectAll}
      disabled={!!globalBusy}
      title="对所有未绑定的 mod 尝试自动识别 Nexus ID"
    >
      {globalBusy === 'detect' ? '识别中…' : `自动识别未绑定（${state.unboundCount ?? 0}）`}
    </button>
    <button class="primary" on:click={() => checkUpdates([])} disabled={!!globalBusy}>
      {globalBusy === 'update' ? '检查中…' : '检查更新'}
    </button>
  </div>
  <p class="muted" style="margin:8px 0 0">
    每个 mod 有一个随机生成、不可修改的 <code>id</code>；名称与备注可随时改。从本工具安装的 mod 会自动绑定 Nexus ID，
    旧 mod 可点「自动识别」，识别不到的用详情里的「手动绑定」。绑定后即可检查更新。
  </p>
</div>

{#if !mods.length}
  <div class="panel"><p class="muted" style="margin:0">没有匹配的 mod。</p></div>
{:else}
  <div class="panel">
    <table>
      <thead>
        <tr>
          <th>ID</th>
          <th>名称 / 备注</th>
          <th>Nexus</th>
          <th>状态</th>
          <th>文件</th>
          <th>操作</th>
        </tr>
      </thead>
      <tbody>
        {#each mods as m (m.id)}
          {@const d = details[m.id]}
          {@const det = detectInfo[m.id]}
          <tr>
            <td class="mono nowrap">{m.id}</td>
            <td>
              <div class="name">{m.name}</div>
              {#if m.note}<div class="muted note">{m.note}</div>{/if}
              <div class="muted mono" style="font-size:11.5px">{m.dirName}</div>
            </td>
            <td class="nowrap">
              {#if m.nexus.bound}
                <div>
                  <a href={m.nexus.url} target="_blank" rel="noreferrer">#{m.nexus.modId}</a>
                  <span class="muted">{m.nexus.nexusName || ''}</span>
                </div>
                <div class="muted" style="font-size:12px">
                  已装 {m.nexus.version || '未知'} · 最新 {m.nexus.latestVersion || '未检查'}
                </div>
              {:else}
                <span class="muted">未绑定</span>
              {/if}
            </td>
            <td>
              <div class="badges">
                {#each statusBadges(m) as b}
                  <span class="badge {b.cls}">{b.text}</span>
                {/each}
              </div>
            </td>
            <td class="nowrap">
              <div>{fmtSize(m.size)} · {m.files} 个文件</div>
              <div class="muted" style="font-size:12px">
                脚本 {m.scripts.length} · 覆盖本体 {m.overrides.length} · 备份 {m.backups}
              </div>
            </td>
            <td class="nowrap">
              <div class="row" style="gap:6px">
                <button
                  class="small primary"
                  on:click={() => update(m)}
                  disabled={!m.nexus.bound || !!busy['u_' + m.id]}
                  title={m.nexus.bound ? '备份后下载最新版替换' : '先绑定 Nexus'}
                >
                  {busy['u_' + m.id] ? '更新中…' : '更新'}
                </button>
                <button class="small" on:click={() => backup(m)} disabled={!!busy['b_' + m.id]}>
                  备份
                </button>
                <button
                  class="small"
                  on:click={() => rollback(m, '')}
                  disabled={!m.backups || !!busy['r_' + m.id]}
                  title={m.backups ? '还原最近一次备份' : '还没有备份'}
                >
                  回滚
                </button>
                <button
                  class="small {m.status.enabled ? '' : 'primary'}"
                  on:click={() => toggle(m)}
                  disabled={!!busy['t_' + m.id] || m.status.missing}
                >
                  {m.status.enabled ? '停用' : '启用'}
                </button>
                <button class="small" on:click={() => loadDetail(m)} disabled={!!busy['d_' + m.id]}>
                  {d ? '收起' : '详情'}
                </button>
              </div>
            </td>
          </tr>

          {#if d}
            <tr class="detailrow">
              <td colspan="6">
                <div class="detail">
                  <div class="grid">
                    <!-- 左：基本信息 -->
                    <div>
                      <h3>基本信息</h3>
                      <table class="kv">
                        <tbody>
                          <tr><th>ID（不可改）</th><td class="mono">{d.mod.id}</td></tr>
                          <tr><th>目录名</th><td class="mono">{d.mod.dirName}</td></tr>
                          <tr><th>路径</th><td class="mono">{d.mod.path || '（磁盘上不存在）'}</td></tr>
                          <tr><th>来源</th><td>{d.mod.source === 'install' ? '本工具安装' : '扫描发现'}</td></tr>
                          <tr><th>大小 / 文件</th><td>{fmtSize(d.mod.size)} / {d.mod.files} 个</td></tr>
                          <tr><th>最后修改</th><td>{fmtTime(d.mod.modTime)}</td></tr>
                          <tr><th>登记时间</th><td>{fmtTime(d.mod.createdAt)}</td></tr>
                        </tbody>
                      </table>

                      <h3 style="margin-top:14px">名称 / 备注</h3>
                      <div class="row">
                        <input
                          type="text"
                          placeholder="显示名称"
                          value={edit[m.id]?.name ?? d.mod.name}
                          on:input={(e) =>
                            (edit = {
                              ...edit,
                              [m.id]: { ...(edit[m.id] || {}), name: e.currentTarget.value }
                            })}
                        />
                      </div>
                      <div class="row" style="margin-top:8px">
                        <input
                          type="text"
                          placeholder="备注（可空）"
                          style="min-width:320px"
                          value={edit[m.id]?.note ?? d.mod.note ?? ''}
                          on:input={(e) =>
                            (edit = {
                              ...edit,
                              [m.id]: { ...(edit[m.id] || {}), note: e.currentTarget.value }
                            })}
                        />
                        <button class="small primary" on:click={() => saveMeta(m)} disabled={!!busy['m_' + m.id]}>
                          保存
                        </button>
                      </div>

                      <div class="row" style="margin-top:10px">
                        <button class="small" on:click={() => renameDir(m)}>重命名目录</button>
                        {#if d.mod.status.missing}
                          <button class="small danger" on:click={() => forget(m)}>移除记录</button>
                        {/if}
                      </div>
                    </div>

                    <!-- 右：Nexus 绑定 -->
                    <div>
                      <h3>Nexus 绑定</h3>
                      {#if d.mod.nexus.bound}
                        <table class="kv">
                          <tbody>
                            <tr><th>mod ID</th><td><a href={d.mod.nexus.url} target="_blank" rel="noreferrer">{d.mod.nexus.modId} ↗</a></td></tr>
                            <tr><th>Nexus 名称</th><td>{d.mod.nexus.nexusName || '-'}</td></tr>
                            <tr><th>作者</th><td>{d.mod.nexus.author || '-'}</td></tr>
                            <tr>
                              <th>已装版本</th>
                              <td>
                                {d.mod.nexus.version || '未知'}
                                {#if d.mod.nexus.versionSource}
                                  <span class="muted">（{versionSourceText[d.mod.nexus.versionSource] || d.mod.nexus.versionSource}）</span>
                                {/if}
                              </td>
                            </tr>
                            <tr><th>最新版本</th><td>{d.mod.nexus.latestVersion || '未检查'}</td></tr>
                            <tr><th>绑定方式</th><td>{boundByText[d.mod.nexus.boundBy] || d.mod.nexus.boundBy || '-'}</td></tr>
                            <tr><th>上次检查</th><td>{fmtTime(d.mod.nexus.checkedAt)}</td></tr>
                          </tbody>
                        </table>
                        <div class="row" style="margin-top:8px">
                          <button class="small" on:click={() => checkUpdates([m.id])} disabled={!!globalBusy}>
                            检查更新
                          </button>
                          <button class="small danger" on:click={() => unbind(m)} disabled={!!busy['bind_' + m.id]}>
                            解除绑定
                          </button>
                        </div>
                      {:else}
                        <p class="muted" style="margin-top:0">
                          还没有绑定 Nexus ID。绑定后才能检查更新 / 一键更新。
                        </p>
                        <div class="row">
                          <button class="small primary" on:click={() => detect(m)} disabled={!!busy['det_' + m.id]}>
                            {busy['det_' + m.id] ? '识别中…' : '自动识别'}
                          </button>
                          <span class="muted">或手动填：</span>
                        </div>
                      {/if}

                      <div class="row" style="margin-top:8px">
                        <input
                          type="text"
                          placeholder="Nexus 链接或 mod ID"
                          style="min-width:260px"
                          value={bindInput[m.id] ?? ''}
                          on:input={(e) => (bindInput = { ...bindInput, [m.id]: e.currentTarget.value })}
                        />
                        <button class="small" on:click={() => bind(m)} disabled={!!busy['bind_' + m.id]}>
                          {d.mod.nexus.bound ? '改绑' : '绑定'}
                        </button>
                      </div>

                      {#if det && det.candidates && det.candidates.length}
                        <div class="cand">
                          <div class="muted">自动识别候选（点「绑定」采用）：{det.reason}</div>
                          <table>
                            <thead><tr><th>候选</th><th>作者</th><th>匹配度</th><th></th></tr></thead>
                            <tbody>
                              {#each det.candidates as c}
                                <tr>
                                  <td>{c.name} <span class="muted mono">#{c.modId}</span></td>
                                  <td>{c.author}</td>
                                  <td>{Math.round(c.score * 100)}%</td>
                                  <td><button class="small" on:click={() => bind(m, String(c.modId))}>绑定</button></td>
                                </tr>
                              {/each}
                            </tbody>
                          </table>
                        </div>
                      {/if}

                      <h3 style="margin-top:14px">脚本（{d.mod.scripts.length}）</h3>
                      {#if d.mod.scripts.length}
                        <ul class="filelist mono">
                          {#each d.mod.scripts as s}
                            <li>
                              {s}
                              {#if d.mod.overrides.includes(s)}<span class="badge info">覆盖本体</span>{/if}
                            </li>
                          {/each}
                        </ul>
                      {:else}
                        <p class="muted">无脚本（纯资源 mod）</p>
                      {/if}
                    </div>
                  </div>

                  <!-- 底部：备份与修补记录 -->
                  <div class="grid" style="margin-top:14px">
                    <div>
                      <h3>备份（{d.backups.length}）</h3>
                      {#if !d.backups.length}
                        <p class="muted">还没有备份。</p>
                      {:else}
                        <table>
                          <thead><tr><th>时间</th><th>文件</th><th>大小</th><th></th></tr></thead>
                          <tbody>
                            {#each d.backups as b (b.file)}
                              <tr>
                                <td class="nowrap muted">{fmtTime(b.time)}</td>
                                <td class="mono">{b.file}</td>
                                <td class="nowrap">{fmtSize(b.size)}</td>
                                <td><button class="small" on:click={() => rollback(m, b.file)}>回滚到此版</button></td>
                              </tr>
                            {/each}
                          </tbody>
                        </table>
                      {/if}
                    </div>
                    <div>
                      <h3>修补记录（{d.patches.length}）</h3>
                      {#if !d.patches.length}
                        <p class="muted">没有做过自动修补。</p>
                      {:else}
                        <table>
                          <thead><tr><th>时间</th><th>文件</th><th>条目</th><th>状态</th></tr></thead>
                          <tbody>
                            {#each d.patches as p (p.id)}
                              <tr>
                                <td class="nowrap muted">{fmtTime(p.time)}</td>
                                <td class="mono">{p.relPath}</td>
                                <td class="mono">{p.items.join(', ')}</td>
                                <td>
                                  {#if p.rolled}<span class="badge off">已回滚</span>
                                  {:else}<span class="badge ok">已应用</span>{/if}
                                </td>
                              </tr>
                            {/each}
                          </tbody>
                        </table>
                      {/if}
                    </div>
                  </div>
                </div>
              </td>
            </tr>
          {/if}
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .name { font-weight: 600; }
  .note { font-size: 12.5px; }
  .badges { display: flex; flex-wrap: wrap; gap: 4px; max-width: 220px; }
  .detailrow td { background: var(--bg); }
  .detail {
    padding: 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--panel);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(380px, 1fr));
    gap: 18px;
  }
  table.kv th { width: 110px; font-weight: 500; }
  table.kv td, table.kv th { padding: 5px 8px; }
  .filelist {
    margin: 4px 0 0;
    padding-left: 18px;
    max-height: 200px;
    overflow: auto;
  }
  .cand { margin-top: 10px; }
</style>
