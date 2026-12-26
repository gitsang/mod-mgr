package main

import (
	"fmt"
	"net/http"
	"runtime"
	"time"
)

// NxmEvent 记录最近一次 nxm:// 处理结果，供界面提示（浏览器点下载后回到界面就能看到）。
type NxmEvent struct {
	At      time.Time      `json:"at"`
	OK      bool           `json:"ok"`
	Message string         `json:"message"`
	Link    *NxmLink       `json:"link,omitempty"`
	Install *InstallResult `json:"install,omitempty"`
	Update  *UpdateResult  `json:"update,omitempty"`
	ID      string         `json:"id,omitempty"`
}

func (a *App) setNxmEvent(ev *NxmEvent) {
	a.nxmMu.Lock()
	a.nxmLast = ev
	a.nxmMu.Unlock()
}

// findRecordByNexusMod 找已绑定该 Nexus mod ID 的记录，返回其 id。
func findRecordByNexusMod(gameDir string, modID int) string {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil {
		return ""
	}
	for id, rec := range g.Mods {
		if rec != nil && rec.Nexus != nil && rec.Nexus.ModID == modID {
			return id
		}
	}
	return ""
}

func (a *App) handleNxmLast(w http.ResponseWriter, r *http.Request) {
	a.nxmMu.Lock()
	ev := a.nxmLast
	a.nxmMu.Unlock()
	writeJSON(w, map[string]interface{}{"event": ev})
}

// handleNxm 处理浏览器通过 nxm:// 协议交过来的下载请求。
func (a *App) handleNxm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URI   string `json:"uri"`
		Force bool   `json:"force"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	fail := func(err error) {
		a.setNxmEvent(&NxmEvent{At: time.Now(), OK: false, Message: err.Error()})
		errJSON(w, 400, err)
	}

	link, err := parseNxm(body.URI)
	if err != nil {
		fail(err)
		return
	}
	if err := a.requireNexus(); err != nil {
		fail(err)
		return
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		fail(err)
		return
	}

	domain := link.Game
	if domain == "" {
		domain = a.cfg.NexusDomain
	}

	// 已经装过同一个 Nexus mod → 走更新，保留 id / 名称 / 备注
	if id := findRecordByNexusMod(a.cfg.GameDir, link.ModID); id != "" {
		res, uerr := updateModSigned(a.cfg.GameDir, a.cfg.NexusAPIKey, domain, id, link.FileID, link)
		if uerr != nil {
			a.setNxmEvent(&NxmEvent{At: time.Now(), OK: false, Message: uerr.Error(), Link: link})
			errJSON(w, 400, uerr)
			return
		}
		msg := fmt.Sprintf("已更新 %s（%s → %s），旧版本备份为 %s",
			res.ModName, res.OldVersion, res.NewVersion, res.Backup)
		logf("nxm 更新 mod %d/%d -> %s（记录 %s）", link.ModID, link.FileID, res.ModName, id)
		a.setNxmEvent(&NxmEvent{At: time.Now(), OK: true, Message: msg, Link: link, Update: res, ID: id})
		writeJSON(w, map[string]interface{}{"ok": true, "mode": "update", "update": res, "id": id, "message": msg})
		return
	}

	res, err := nxmDownloadInstall(a.cfg.GameDir, a.cfg.NexusAPIKey, link, body.Force)
	if err != nil {
		a.setNxmEvent(&NxmEvent{At: time.Now(), OK: false, Message: err.Error(), Link: link})
		errJSON(w, 400, err)
		return
	}

	// 从 nxm 装的 mod 自动绑定 Nexus ID
	binding := &NexusBinding{
		ModID: link.ModID, FileID: link.FileID,
		BoundBy: "nxm", VersionSource: "install",
	}
	if info, ierr := nexusModInfo(a.cfg.NexusAPIKey, domain, link.ModID); ierr == nil {
		binding.NexusName = info.Name
		binding.Author = info.Author
		binding.URL = info.URL
	}
	if files, ferr := nexusFiles(a.cfg.NexusAPIKey, domain, link.ModID); ferr == nil {
		for _, f := range files {
			if f.FileID == link.FileID {
				binding.Version = f.Version
				binding.LatestVersion = f.Version
				binding.LatestFileID = f.FileID
				binding.LatestName = f.Name
				break
			}
		}
	}
	binding.CheckedAt = time.Now()
	id := registerInstalled(a.cfg.GameDir, res.ModName, binding, res.Name)

	msg := fmt.Sprintf("已安装并绑定 Nexus → Mods\\%s（%d 个文件）", res.ModName, res.Files)
	logf("nxm 安装 mod %d/%d -> %s（记录 %s）", link.ModID, link.FileID, res.ModName, id)
	a.setNxmEvent(&NxmEvent{At: time.Now(), OK: true, Message: msg, Link: link, Install: res, ID: id})
	writeJSON(w, map[string]interface{}{"ok": true, "mode": "install", "result": res, "id": id, "message": msg})
}

// ---------- 协议注册 ----------

func (a *App) handleNxmHandler(w http.ResponseWriter, r *http.Request) {
	cmd := nxmHandlerCommand()
	writeJSON(w, map[string]interface{}{
		"supported":   runtime.GOOS == "windows",
		"registered":  cmd != "",
		"isOurs":      isOurHandler(cmd),
		"command":     cmd,
		"exe":         selfExe(),
		"prevCommand": a.cfg.NxmPrevCommand,
	})
}

func (a *App) handleNxmRegister(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	prev := nxmHandlerCommand()
	if prev != "" && !isOurHandler(prev) {
		a.cfg.NxmPrevCommand = prev
		_ = saveConfig(a.cfg)
	}
	if err := nxmRegister(selfExe()); err != nil {
		errJSON(w, 500, err)
		return
	}
	logf("已注册 nxm:// 协议处理器（原有处理器：%s）", prev)
	writeJSON(w, map[string]interface{}{"ok": true, "prevCommand": prev, "command": nxmHandlerCommand()})
}

func (a *App) handleNxmUnregister(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	prev := a.cfg.NxmPrevCommand
	if err := nxmRestore(prev); err != nil {
		errJSON(w, 500, err)
		return
	}
	a.cfg.NxmPrevCommand = ""
	_ = saveConfig(a.cfg)
	if prev != "" {
		logf("已取消注册 nxm://，已还原为原处理器：%s", prev)
	} else {
		logf("已取消注册 nxm://")
	}
	writeJSON(w, map[string]interface{}{"ok": true, "restored": prev, "command": nxmHandlerCommand()})
}
