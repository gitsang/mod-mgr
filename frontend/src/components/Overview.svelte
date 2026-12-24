<script>
  import { createEventDispatcher } from 'svelte';
  import { api, fmtSize } from '../lib/api.js';

  export let state;
  const dispatch = createEventDispatcher();

  let candidates = [];
  let scanning = false;
  let manual = '';
  let busy = false;

  async function scan() {
    scanning = true;
    try {
      const res = await api.scan();
      candidates = res.candidates || [];
      dispatch('notify', {
        message: candidates.length ? `找到 ${candidates.length} 个候选目录` : '没找到巫师3 安装目录',
        kind: candidates.length ? 'ok' : 'error'
      });
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      scanning = false;
    }
  }

  async function choose(dir) {
    busy = true;
    try {
      await api.select(dir);
      dispatch('notify', { message: '已设置游戏目录', kind: 'ok' });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      busy = false;
    }
  }
</script>

{#if !state.gameDir}
  <div class="panel">
    <h2>先选择游戏目录</h2>
    <p class="muted">
      工具会自动扫描本机所有 Steam 库里的 <code>The Witcher 3</code>。找不到时也可以手动粘贴路径。
    </p>
    <div class="row">
      <button class="primary" on:click={scan} disabled={scanning}>
        {scanning ? '扫描中…' : '扫描 Steam 库'}
      </button>
      <input type="text" placeholder="或手动输入游戏根目录" bind:value={manual} />
      <button on:click={() => choose(manual)} disabled={busy || !manual.trim()}>使用该路径</button>
    </div>

    {#if candidates.length}
      <table style="margin-top:14px">
        <thead>
          <tr><th>目录</th><th>状态</th><th>来源</th><th></th></tr>
        </thead>
        <tbody>
          {#each candidates as c}
            <tr>
              <td class="mono">{c.dir}</td>
              <td>
                {#if c.valid}
                  <span class="badge ok">可用</span>
                {:else}
                  <span class="badge fatal">不可用</span>
                  <span class="muted">{c.reason}</span>
                {/if}
              </td>
              <td class="muted">{c.source}</td>
              <td class="nowrap">
                <button class="small primary" disabled={!c.valid || busy} on:click={() => choose(c.dir)}>
                  选择
                </button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>
{:else}
  <div class="cards">
    <div class="card">
      <div class="num">{state.modCount ?? 0}</div>
      <div class="label">Mod 总数</div>
    </div>
    <div class="card">
      <div class="num">{state.enabledCount ?? 0}</div>
      <div class="label">已启用</div>
    </div>
    <div class="card">
      <div class="num">{state.scriptCount ?? 0}</div>
      <div class="label">脚本文件 (.ws)</div>
    </div>
    <div class="card">
      <div class="num" style="color:var(--fatal)">{state.fatalCount ?? 0}</div>
      <div class="label">脚本致命</div>
    </div>
    <div class="card">
      <div class="num" style="color:var(--accent)">{state.updateCount ?? 0}</div>
      <div class="label">可更新</div>
    </div>
    <div class="card">
      <div class="num" style="color:var(--warn)">{state.unboundCount ?? 0}</div>
      <div class="label">未绑定 Nexus</div>
    </div>
    <div class="card">
      <div class="num">{state.mergedExists ? '有' : '无'}</div>
      <div class="label">脚本合并目录</div>
    </div>
  </div>

  <div class="panel" style="margin-top:16px">
    <h2>游戏目录</h2>
    <div class="row">
      <span class="mono">{state.gameDir}</span>
      {#if !state.gameValid}
        <span class="badge fatal">{state.gameReason}</span>
      {/if}
    </div>
    {#if state.warnings && state.warnings.length}
      <ul class="warnlist">
        {#each state.warnings as w}
          <li><span class="badge warn">注意</span> {w}</li>
        {/each}
      </ul>
    {/if}
    <div class="row" style="margin-top:12px">
      <button on:click={scan} disabled={scanning}>{scanning ? '扫描中…' : '重新扫描 Steam 库'}</button>
      <button on:click={() => dispatch('goto', 'health')}>去体检</button>
      <button on:click={() => dispatch('goto', 'mods')}>管理 Mods</button>
    </div>
    {#if candidates.length}
      <table style="margin-top:12px">
        <thead><tr><th>候选目录</th><th>状态</th><th></th></tr></thead>
        <tbody>
          {#each candidates as c}
            <tr>
              <td class="mono">{c.dir}</td>
              <td>
                {#if c.valid}<span class="badge ok">可用</span>
                {:else}<span class="badge fatal">不可用</span> <span class="muted">{c.reason}</span>{/if}
              </td>
              <td>
                <button class="small" disabled={!c.valid || busy} on:click={() => choose(c.dir)}>切换</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>

  <div class="panel">
    <h2>数据位置</h2>
    <table>
      <tbody>
        <tr><th style="width:140px">配置文件</th><td class="mono">{state.configPath}</td></tr>
        <tr><th>mod 注册表</th><td class="mono">{state.registryPath}</td></tr>
        <tr><th>备份目录</th><td class="mono">{state.backupsDir}</td></tr>
        <tr><th>Nexus</th><td>{state.nexusConfigured ? '已配置 API Key' : '未配置（Nexus 页签里填）'}</td></tr>
      </tbody>
    </table>
    <p class="muted" style="margin-bottom:0">
      启用/停用用「改名法」实现：游戏只加载 <code>Mods\</code> 下以 <code>mod</code> 开头的目录，停用时改成
      <code>off_</code> 前缀，随时可逆。每个 mod 的 id / 名称 / 备注 / Nexus 绑定都记在注册表里，
      改目录名或停用都不会丢。
    </p>
  </div>
{/if}

<style>
  .warnlist {
    margin: 10px 0 0;
    padding-left: 0;
    list-style: none;
  }
  .warnlist li {
    margin: 6px 0;
  }
</style>
