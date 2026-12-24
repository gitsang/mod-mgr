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
  req(path, { method: 'POST', body: JSON.stringify(body) });

export const api = {
  state: () => req('/api/state'),
  scan: () => req('/api/game/scan'),
  select: (dir) => post('/api/game/select', { dir }),
  mods: () => req('/api/mods'),
  toggle: (name, enable) => post('/api/mods/toggle', { name, enable }),
  backup: (name) => post('/api/mods/backup', { name }),
  backups: () => req('/api/backups'),
  restore: (file, force) => post('/api/backups/restore', { file, force }),
  delBackup: (file) => post('/api/backups/delete', { file }),
  analysis: (force) => req('/api/analysis' + (force ? '?force=1' : '')),
  patchPlan: (mod, rel) => post('/api/patch/plan', { mod, rel }),
  patchApply: (mod, rel, names) => post('/api/patch/apply', { mod, rel, names }),
  patchBackups: () => req('/api/patch/backups'),
  patchRollback: (id) => post('/api/patch/rollback', { id }),
  nexusConfig: () => req('/api/nexus/config'),
  saveNexus: (apiKey, domain) => post('/api/nexus/config', { apiKey, domain }),
  nexusMod: (q) => req('/api/nexus/mod?q=' + encodeURIComponent(q)),
  nexusFiles: (modId) => req('/api/nexus/files?modId=' + modId),
  nexusSearch: (q) => req('/api/nexus/search?q=' + encodeURIComponent(q)),
  nexusInstall: (modId, fileId, force) =>
    post('/api/nexus/install', { modId, fileId, force }),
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
