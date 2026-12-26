<script>
  import { onMount } from 'svelte';
  import { api } from './lib/api.js';
  import Overview from './components/Overview.svelte';
  import Mods from './components/Mods.svelte';
  import Health from './components/Health.svelte';
  import Backups from './components/Backups.svelte';
  import Nexus from './components/Nexus.svelte';
  import Logs from './components/Logs.svelte';

  const tabs = [
    { id: 'overview', label: '总览' },
    { id: 'mods', label: 'Mods' },
    { id: 'health', label: '体检' },
    { id: 'backups', label: '备份' },
    { id: 'nexus', label: 'Nexus' },
    { id: 'logs', label: '日志' }
  ];

  let tab = 'overview';
  let state = null;
  let loading = true;
  let error = '';
  let toast = null;
  let timer;

  async function refresh() {
    try {
      state = await api.state();
      error = '';
    } catch (e) {
      error = e.message;
    } finally {
      loading = false;
    }
  }

  function notify(message, kind = 'ok') {
    toast = { message, kind };
    clearTimeout(timer);
    timer = setTimeout(() => (toast = null), 6000);
  }

  const onNotify = (e) => notify(e.detail.message, e.detail.kind);

  // 浏览器点 Mod Manager Download 后，安装是异步完成的：轮询最近一次 nxm 事件，
  // 有新事件就提示并刷新列表。窗口重新获得焦点时也刷新一次。
  let lastNxmAt = '';
  let pollTimer;

  async function pollNxm() {
    try {
      const res = await api.nxmLast();
      const ev = res?.event;
      if (ev && ev.at && ev.at !== lastNxmAt) {
        const first = lastNxmAt === '';
        lastNxmAt = ev.at;
        if (!first) {
          notify(ev.message, ev.ok ? 'ok' : 'error');
          await refresh();
        }
      }
    } catch (e) {
      /* 轮询失败不打扰用户 */
    }
  }

  onMount(() => {
    refresh();
    pollNxm();
    pollTimer = setInterval(pollNxm, 3000);
    window.addEventListener('focus', refresh);
    return () => {
      clearInterval(pollTimer);
      window.removeEventListener('focus', refresh);
    };
  });
</script>

<div class="wrap">
  <header>
    <div class="brand">
      <span class="logo">W3</span>
      <div>
        <div class="title">w3modmgr</div>
        <div class="sub">巫师3 模组管理器 · v{state?.version ?? '1.0.0'}</div>
      </div>
    </div>
    {#if state?.gameDir}
      <div class="gamedir">
        <span class="badge {state.gameValid ? 'ok' : 'fatal'}">
          {state.gameValid ? '游戏目录正常' : '游戏目录不可用'}
        </span>
        <span class="mono muted">{state.gameDir}</span>
      </div>
    {:else}
      <div class="gamedir"><span class="badge warn">未选择游戏目录</span></div>
    {/if}
  </header>

  <nav>
    {#each tabs as t}
      <button class="tab" class:active={tab === t.id} on:click={() => (tab = t.id)}>
        {t.label}
      </button>
    {/each}
    <div class="spacer"></div>
    <button class="small" on:click={refresh}>刷新</button>
  </nav>

  {#if loading}
    <div class="panel muted">加载中…</div>
  {:else if error}
    <div class="panel"><span class="badge fatal">错误</span> {error}</div>
  {:else if tab === 'overview'}
    <Overview {state} on:refresh={refresh} on:notify={onNotify} on:goto={(e) => (tab = e.detail)} />
  {:else if tab === 'mods'}
    <Mods {state} on:refresh={refresh} on:notify={onNotify} />
  {:else if tab === 'health'}
    <Health {state} on:refresh={refresh} on:notify={onNotify} />
  {:else if tab === 'backups'}
    <Backups on:refresh={refresh} on:notify={onNotify} />
  {:else if tab === 'nexus'}
    <Nexus {state} on:refresh={refresh} on:notify={onNotify} />
  {:else if tab === 'logs'}
    <Logs />
  {/if}

  {#if toast}
    <div class="toast {toast.kind}">{toast.message}</div>
  {/if}
</div>

<style>
  .wrap {
    max-width: 1180px;
    margin: 0 auto;
    padding: 20px 22px 60px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 16px;
    flex-wrap: wrap;
    margin-bottom: 14px;
  }
  .brand { display: flex; align-items: center; gap: 12px; }
  .logo {
    width: 38px;
    height: 38px;
    border-radius: 10px;
    background: var(--accent);
    color: #fff;
    display: grid;
    place-items: center;
    font-weight: 700;
    letter-spacing: 0.5px;
  }
  .title { font-size: 17px; font-weight: 650; }
  .sub { font-size: 12px; color: var(--muted); }
  .gamedir { display: flex; align-items: center; gap: 8px; margin-left: auto; }
  nav {
    display: flex;
    gap: 6px;
    align-items: center;
    border-bottom: 1px solid var(--border);
    margin-bottom: 16px;
    padding-bottom: 8px;
  }
  .tab {
    border: 1px solid transparent;
    background: transparent;
    color: var(--muted);
    border-radius: 8px;
    padding: 6px 14px;
  }
  .tab:hover { color: var(--text); }
  .tab.active {
    background: var(--accent-soft);
    color: var(--accent);
    border-color: var(--accent-soft);
    font-weight: 600;
  }
</style>
