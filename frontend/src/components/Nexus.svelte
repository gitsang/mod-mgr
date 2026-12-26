<script>
  import { onMount, createEventDispatcher } from 'svelte';
  import { api, fmtSize, fmtTime } from '../lib/api.js';

  export let state;
  const dispatch = createEventDispatcher();

  let apiKey = '';
  let domain = 'witcher3';
  let cfg = { configured: false, maskedKey: '', domain: 'witcher3' };
  let saving = false;

  let query = '';
  let searching = false;
  let results = [];
  let mod = null;
  let files = [];
  let loadingFiles = false;
  let installing = '';
  let force = false;
  let lastInstall = null;
  let lastId = '';

  // 本地压缩包安装
  let localPath = '';
  let uploadFile = null;
  let installingLocal = false;

  // nxm:// 协议
  let nxm = null;
  let nxmBusy = false;

  async function loadNxm() {
    try {
      nxm = await api.nxmHandler();
    } catch (e) {
      nxm = null;
    }
  }

  async function registerNxm() {
    nxmBusy = true;
    try {
      const res = await api.nxmRegister();
      await loadNxm();
      dispatch('notify', {
        message: res.prevCommand
          ? `已注册 nxm://（原处理器已记下，取消注册时会还原）`
          : '已注册 nxm:// 协议',
        kind: 'ok'
      });
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      nxmBusy = false;
    }
  }

  async function unregisterNxm() {
    nxmBusy = true;
    try {
      const res = await api.nxmUnregister();
      await loadNxm();
      dispatch('notify', {
        message: res.restored ? '已取消注册，并还原原处理器' : '已取消注册 nxm://',
        kind: 'ok'
      });
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      nxmBusy = false;
    }
  }

  async function loadCfg() {
    try {
      cfg = await api.nexusConfig();
      domain = cfg.domain || 'witcher3';
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    }
  }

  async function save() {
    saving = true;
    try {
      await api.saveNexus(apiKey, domain);
      apiKey = '';
      await loadCfg();
      dispatch('notify', { message: '已保存 Nexus 配置', kind: 'ok' });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      saving = false;
    }
  }

  async function doSearch() {
    const q = query.trim();
    if (!q) return;
    searching = true;
    mod = null;
    files = [];
    try {
      if (/^\d+$/.test(q) || /nexusmods\.com/i.test(q)) {
        mod = await api.nexusMod(q);
        results = [];
        await loadFiles(mod.id);
      } else {
        const res = await api.nexusSearch(q);
        results = res.mods || [];
        if (!results.length) {
          dispatch('notify', { message: '没有搜索结果', kind: 'error' });
        }
      }
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      searching = false;
    }
  }

  async function pick(m) {
    mod = m;
    results = [];
    await loadFiles(m.id);
  }

  async function loadFiles(id) {
    loadingFiles = true;
    try {
      const res = await api.nexusFiles(id);
      files = res.files || [];
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      loadingFiles = false;
    }
  }

  async function install(f) {
    installing = String(f.fileId);
    try {
      const res = await api.nexusInstall(mod.id, f.fileId, force);
      lastInstall = res.result;
      lastId = res.id;
      dispatch('notify', {
        message: `已安装并自动绑定 Nexus → Mods\\${res.result.modName}（${res.result.files} 个文件）`,
        kind: 'ok'
      });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      installing = '';
    }
  }

  async function installLocal() {
    if (!localPath.trim()) return;
    installingLocal = true;
    try {
      const res = await api.installLocal(localPath.trim(), force);
      lastInstall = res.result;
      lastId = res.id;
      dispatch('notify', {
        message: `已安装 → Mods\\${res.result.modName}（可在 Mods 页手动绑定 Nexus）`,
        kind: 'ok'
      });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      installingLocal = false;
    }
  }

  async function installUpload() {
    if (!uploadFile) return;
    installingLocal = true;
    try {
      const fd = new FormData();
      fd.append('file', uploadFile);
      fd.append('force', String(force));
      const res = await fetch('/api/install/upload', { method: 'POST', body: fd }).then(
        async (r) => {
          const d = await r.json().catch(() => ({}));
          if (!r.ok) throw new Error(d.error || '安装失败');
          return d;
        }
      );
      lastInstall = res.result;
      lastId = res.id;
      dispatch('notify', {
        message: `已安装 → Mods\\${res.result.modName}（可在 Mods 页手动绑定 Nexus）`,
        kind: 'ok'
      });
      dispatch('refresh');
    } catch (e) {
      dispatch('notify', { message: e.message, kind: 'error' });
    } finally {
      installingLocal = false;
    }
  }

  onMount(() => {
    loadCfg();
    loadNxm();
  });
</script>

<div class="panel">
  <h2>Nexus 配置</h2>
  <p class="muted">
    API Key 在 <a href="https://www.nexusmods.com/users/myaccount?tab=api" target="_blank" rel="noreferrer">Nexus 个人设置 → API</a>
    里生成，保存在本机 <code class="mono">{state.configPath}</code>（明文，注意不要外传）。
  </p>
  <div class="row">
    <input type="password" placeholder={cfg.configured ? `已配置：${cfg.maskedKey}` : '粘贴 API Key'} bind:value={apiKey} />
    <input type="text" placeholder="游戏域名（默认 witcher3）" bind:value={domain} style="min-width:160px" />
    <button class="primary" on:click={save} disabled={saving || (!apiKey.trim() && domain === cfg.domain)}>
      {saving ? '保存中…' : '保存'}
    </button>
    {#if cfg.configured}<span class="badge ok">已配置</span>{:else}<span class="badge warn">未配置</span>{/if}
  </div>
  <p class="muted" style="margin-bottom:0">
    说明：<strong>直接下载</strong>需要 Nexus 会员（API 拿下载直链）；非会员请用下面的
    <strong>nxm:// 协议</strong>（在网页点一次 Mod Manager Download），或手动下载后用「本地压缩包安装」。
  </p>
</div>

<div class="panel">
  <h2>nxm:// 协议（免费账号下载）</h2>
  <p class="muted">
    注册后，在 Nexus 文件页点 <strong>Mod Manager Download</strong>，浏览器会把带签名的短期链接交给 w3modmgr，
    由它下载、安装并自动绑定 Nexus ID。已装过的同一个 mod 会走「更新」（保留 id / 名称 / 备注，旧版本自动备份）。
    这是 Nexus 官方给第三方管理器用的通道，不需要会员，也不碰网页内容。
  </p>
  {#if nxm}
    <div class="row">
      {#if !nxm.supported}
        <span class="badge warn">当前系统不支持注册</span>
      {:else if nxm.isOurs}
        <span class="badge ok">已注册到 w3modmgr</span>
        <button on:click={unregisterNxm} disabled={nxmBusy}>{nxmBusy ? '处理中…' : '取消注册'}</button>
      {:else if nxm.registered}
        <span class="badge warn">已被其它程序占用</span>
        <button class="primary" on:click={registerNxm} disabled={nxmBusy}>
          {nxmBusy ? '处理中…' : '改由 w3modmgr 处理'}
        </button>
      {:else}
        <span class="badge off">未注册</span>
        <button class="primary" on:click={registerNxm} disabled={nxmBusy}>
          {nxmBusy ? '处理中…' : '注册 nxm:// 协议'}
        </button>
      {/if}
    </div>
    <p class="muted" style="margin:8px 0 0">
      当前处理器：<code class="mono">{nxm.command || '（无）'}</code>
    </p>
    {#if nxm.prevCommand}
      <p class="muted" style="margin:4px 0 0">
        已记下原处理器，取消注册时会还原：<code class="mono">{nxm.prevCommand}</code>
      </p>
    {/if}
    <p class="muted" style="margin:8px 0 0">
      用法：注册后打开 Nexus 的 mod → Files 标签 → 点 <strong>Mod Manager Download</strong>（浏览器若询问用哪个程序打开，选 w3modmgr）。
      作者关掉该按钮的文件仍需手动下载后用下面的「本地压缩包安装」。
    </p>
  {:else}
    <p class="muted">读取协议状态失败。</p>
  {/if}
</div>

<div class="panel">
  <h2>搜索 / 查看 mod</h2>
  <div class="row">
    <input type="text" placeholder="关键词，或粘贴 mod 链接 / ID" bind:value={query} style="min-width:320px"
      on:keydown={(e) => e.key === 'Enter' && doSearch()} />
    <button class="primary" on:click={doSearch} disabled={searching}>
      {searching ? '请求中…' : '搜索 / 查看'}
    </button>
    <a class="muted" href={`https://www.nexusmods.com/${domain}/mods`} target="_blank" rel="noreferrer">
      在浏览器里打开 Nexus ↗
    </a>
  </div>

  {#if results.length}
    <table style="margin-top:12px">
      <thead><tr><th>名称</th><th>作者</th><th>版本</th><th>下载量</th><th></th></tr></thead>
      <tbody>
        {#each results as m}
          <tr>
            <td>
              <div>{m.name}</div>
              <div class="muted" style="font-size:12.5px">{m.summary || ''}</div>
            </td>
            <td>{m.author}</td>
            <td class="nowrap">{m.version}</td>
            <td>{m.downloads}</td>
            <td><button class="small primary" on:click={() => pick(m)}>查看文件</button></td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}

  {#if mod}
    <div class="modbox">
      <div class="row">
        <h3 style="margin:0">{mod.name}</h3>
        <span class="badge info">ID {mod.id}</span>
        {#if mod.version}<span class="badge off">v{mod.version}</span>{/if}
        <div class="spacer"></div>
        <a href={mod.url} target="_blank" rel="noreferrer">Nexus 页面 ↗</a>
      </div>
      <p class="muted" style="margin:6px 0 0">{mod.summary || ''}</p>

      {#if loadingFiles}
        <p class="muted">读取文件列表…</p>
      {:else if !files.length}
        <p class="muted">没有文件。</p>
      {:else}
        <table style="margin-top:10px">
          <thead><tr><th>文件</th><th>分类</th><th>版本</th><th>大小</th><th>上传时间</th><th></th></tr></thead>
          <tbody>
            {#each files as f (f.fileId)}
              <tr>
                <td>
                  <div class="mono">{f.name}</div>
                  {#if f.description}<div class="muted" style="font-size:12.5px">{f.description}</div>{/if}
                </td>
                <td>{f.category}</td>
                <td class="nowrap">{f.version}</td>
                <td class="nowrap">{fmtSize(f.sizeKb * 1024)}</td>
                <td class="nowrap muted">{f.uploaded ? fmtTime(f.uploaded * 1000) : '-'}</td>
                <td class="nowrap">
                  <div class="row" style="gap:6px">
                    <button
                      class="small primary"
                      on:click={() => install(f)}
                      disabled={installing === String(f.fileId)}
                    >
                      {installing === String(f.fileId) ? '安装中…' : '下载并安装'}
                    </button>
                    <a class="small" href={f.url} target="_blank" rel="noreferrer">浏览器打开 ↗</a>
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      {/if}
    </div>
  {/if}

  <label class="row" style="gap:6px; margin-top:12px">
    <input type="checkbox" bind:checked={force} /> 安装时覆盖已存在的同名 mod（原有目录会改名为 off_…replaced-时间戳）
  </label>

  {#if lastInstall}
    <div class="result">
      <span class="badge ok">已安装</span>
      <span class="mono">{lastInstall.path}</span>（{lastInstall.files} 个文件）
      {#if lastId}<span class="muted mono"> · 记录 {lastId}</span>{/if}
      {#if lastInstall.warnings && lastInstall.warnings.length}
        <ul>
          {#each lastInstall.warnings as w}<li class="muted">{w}</li>{/each}
        </ul>
      {/if}
    </div>
  {/if}
</div>

<div class="panel">
  <h2>本地压缩包安装</h2>
  <p class="muted">
    支持 zip / 7z / rar。会自动识别 <code>mod*</code> 目录（或含 <code>content</code>、<code>scripts</code> 的根目录），
    安装到 <code>Mods\</code>。压缩包根目录若含 <code>bin</code> / <code>DLC</code>，会给出提示但不会自动处理。
  </p>
  <div class="row">
    <input type="text" placeholder="压缩包完整路径，例如 D:\downloads\modX.zip" bind:value={localPath} style="min-width:360px" />
    <button on:click={installLocal} disabled={installingLocal || !localPath.trim()}>
      {installingLocal ? '安装中…' : '从路径安装'}
    </button>
  </div>
  <div class="row" style="margin-top:10px">
    <input
      type="file"
      accept=".zip,.7z,.rar"
      on:change={(e) => (uploadFile = e.currentTarget.files?.[0] ?? null)}
    />
    <button on:click={installUpload} disabled={installingLocal || !uploadFile}>
      {installingLocal ? '安装中…' : '上传并安装'}
    </button>
  </div>
</div>

<style>
  .modbox {
    margin-top: 14px;
    padding: 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
    background: var(--bg);
  }
  .result {
    margin-top: 12px;
    padding: 10px 12px;
    border: 1px solid var(--border);
    border-radius: 8px;
  }
  .result ul { margin: 6px 0 0; padding-left: 18px; }
  a.small { text-decoration: none; border: 1px solid var(--border); border-radius: 8px; padding: 3px 9px; font-size: 12.5px; color: var(--text); }
</style>
