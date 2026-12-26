async function req(path, opts = {}) {
  const res = await fetch(path, {
    headers: { 'Content-Type': 'application/json' },
    ...opts
  });
  let data = {};
  try {
    data = await res.json();
  } catch (e) {
    data = {};
  }
  if (!res.ok) throw new Error(data.error || `请求失败 (${res.status})`);
  return data;
}

const post = (path, body) =>
  req(path, { method: 'POST', body: JSON.stringify(body ?? {}) });

export const api = {
  state: () => req('/api/state'),
  scan: () => req('/api/game/scan'),
  select: (dir) => post('/api/game/select', { dir }),

  // ---- mod（全部按 id 操作）----
  mods: () => req('/api/mods'),
  modDetail: (id) => req('/api/mods/detail?id=' + encodeURIComponent(id)),
  saveMeta: (id, name, note) => post('/api/mods/meta', { id, name, note }),
  toggle: (id, enable) => post('/api/mods/toggle', { id, enable }),
  backup: (id) => post('/api/mods/backup', { id }),
  rollback: (id, file) => post('/api/mods/rollback', { id, file: file || '' }),
  update: (id, fileId) => post('/api/mods/update', { id, fileId: fileId || 0 }),
  bind: (id, q, fileId) => post('/api/mods/bind', { id, q, fileId: fileId || 0 }),
  unbind: (id) => post('/api/mods/unbind', { id }),
  detect: (id) => post('/api/mods/detect', { id: id || '' }),
  checkUpdates: (ids) => post('/api/mods/check-updates', { ids: ids || [] }),
  renameDir: (id, dirName) => post('/api/mods/rename-dir', { id, dirName }),
  forget: (id) => post('/api/mods/forget', { id }),

  // ---- 备份 ----
  backups: () => req('/api/backups'),
  restore: (file, force) => post('/api/backups/restore', { file, force }),
  delBackup: (file) => post('/api/backups/delete', { file }),

  // ---- 体检 / 修补（按目录名，因为体检报告里就是目录名）----
  analysis: (force) => req('/api/analysis' + (force ? '?force=1' : '')),
  patchPlan: (mod, rel) => post('/api/patch/plan', { mod, rel }),
  patchApply: (mod, rel, names) => post('/api/patch/apply', { mod, rel, names }),
  patchBackups: () => req('/api/patch/backups'),
  patchRollback: (id) => post('/api/patch/rollback', { id }),

  // ---- Nexus ----
  nexusConfig: () => req('/api/nexus/config'),
  saveNexus: (apiKey, domain) => post('/api/nexus/config', { apiKey, domain }),
  nexusMod: (q) => req('/api/nexus/mod?q=' + encodeURIComponent(q)),
  nexusFiles: (modId) => req('/api/nexus/files?modId=' + modId),
  nexusSearch: (q) => req('/api/nexus/search?q=' + encodeURIComponent(q)),
  nexusInstall: (modId, fileId, force) =>
    post('/api/nexus/install', { modId, fileId, force }),
  installLocal: (path, force) => post('/api/install/local', { path, force }),

  // ---- nxm:// 协议（Mod Manager Download，免费账号也能下）----
  nxmLast: () => req('/api/nxm/last'),
  nxmHandler: () => req('/api/nxm/handler'),
  nxmRegister: () => post('/api/nxm/register'),
  nxmUnregister: () => post('/api/nxm/unregister'),

  log: () => req('/api/log')
};

export function fmtSize(n) {
  if (!n) return '0 B';
  const u = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
}

export function fmtTime(t) {
  if (!t) return '-';
  const d = new Date(t);
  if (isNaN(d.getTime())) return '-';
  const p = (x) => String(x).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(
    d.getHours()
  )}:${p(d.getMinutes())}`;
}
