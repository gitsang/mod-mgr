package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFS embed.FS

type App struct {
	mu  sync.Mutex
	cfg *Config

	nxmMu   sync.Mutex
	nxmLast *NxmEvent
}

func NewApp(cfg *Config) *App {
	ensureDirs()
	return &App{cfg: cfg}
}

func logf(format string, args ...interface{}) {
	line := fmt.Sprintf("[%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
	fmt.Print(line)
	if f, err := os.OpenFile(logPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		defer f.Close()
		_, _ = f.WriteString(line)
	}
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func errJSON(w http.ResponseWriter, code int, err error) {
	logf("ERROR %s", err.Error())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func decodeBody(r *http.Request, v interface{}) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

func (a *App) requireGame() error {
	if strings.TrimSpace(a.cfg.GameDir) == "" {
		return fmt.Errorf("尚未选择游戏目录")
	}
	ok, reason := validateGameDir(a.cfg.GameDir)
	if !ok {
		return fmt.Errorf("游戏目录不可用：%s", reason)
	}
	return nil
}

func (a *App) requireNexus() error {
	if strings.TrimSpace(a.cfg.NexusAPIKey) == "" {
		return fmt.Errorf("尚未配置 Nexus API Key（Nexus 页签里填）")
	}
	return nil
}

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/game/scan", a.handleGameScan)
	mux.HandleFunc("/api/game/select", a.handleGameSelect)

	mux.HandleFunc("/api/mods", a.handleMods)
	mux.HandleFunc("/api/mods/detail", a.handleModDetail)
	mux.HandleFunc("/api/mods/meta", a.handleModMeta)
	mux.HandleFunc("/api/mods/toggle", a.handleModToggle)
	mux.HandleFunc("/api/mods/backup", a.handleModBackup)
	mux.HandleFunc("/api/mods/rollback", a.handleModRollback)
	mux.HandleFunc("/api/mods/update", a.handleModUpdate)
	mux.HandleFunc("/api/mods/bind", a.handleModBind)
	mux.HandleFunc("/api/mods/unbind", a.handleModUnbind)
	mux.HandleFunc("/api/mods/detect", a.handleModDetect)
	mux.HandleFunc("/api/mods/check-updates", a.handleModCheckUpdates)
	mux.HandleFunc("/api/mods/rename-dir", a.handleModRenameDir)
	mux.HandleFunc("/api/mods/forget", a.handleModForget)

	mux.HandleFunc("/api/backups", a.handleBackups)
	mux.HandleFunc("/api/backups/restore", a.handleBackupRestore)
	mux.HandleFunc("/api/backups/delete", a.handleBackupDelete)

	mux.HandleFunc("/api/analysis", a.handleAnalysis)
	mux.HandleFunc("/api/patch/plan", a.handlePatchPlan)
	mux.HandleFunc("/api/patch/apply", a.handlePatchApply)
	mux.HandleFunc("/api/patch/backups", a.handlePatchBackups)
	mux.HandleFunc("/api/patch/rollback", a.handlePatchRollback)

	mux.HandleFunc("/api/nexus/config", a.handleNexusConfig)
	mux.HandleFunc("/api/nexus/mod", a.handleNexusMod)
	mux.HandleFunc("/api/nexus/files", a.handleNexusFiles)
	mux.HandleFunc("/api/nexus/search", a.handleNexusSearch)
	mux.HandleFunc("/api/nexus/install", a.handleNexusInstall)
	mux.HandleFunc("/api/install/local", a.handleInstallLocal)
	mux.HandleFunc("/api/install/upload", a.handleInstallUpload)

	// nxm:// 协议（Mod Manager Download，免费账号也能下）
	mux.HandleFunc("/api/nxm", a.handleNxm)
	mux.HandleFunc("/api/nxm/last", a.handleNxmLast)
	mux.HandleFunc("/api/nxm/handler", a.handleNxmHandler)
	mux.HandleFunc("/api/nxm/register", a.handleNxmRegister)
	mux.HandleFunc("/api/nxm/unregister", a.handleNxmUnregister)

	mux.HandleFunc("/api/log", a.handleLog)
	mux.Handle("/", staticHandler())
	return mux
}

func staticHandler() http.Handler {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, serr := fs.Stat(sub, p); serr != nil {
			b, rerr := fs.ReadFile(sub, "index.html")
			if rerr != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(b)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

// ---------- 总览 ----------

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]interface{}{
		"version":         "1.1.0",
		"gameDir":         a.cfg.GameDir,
		"configPath":      configPath(),
		"registryPath":    registryPath(),
		"backupsDir":      backupsDir(),
		"nexusConfigured": strings.TrimSpace(a.cfg.NexusAPIKey) != "",
		"nexusDomain":     a.cfg.NexusDomain,
	}
	if a.cfg.GameDir != "" {
		ok, reason := validateGameDir(a.cfg.GameDir)
		out["gameValid"] = ok
		out["gameReason"] = reason
		out["warnings"] = gameWarnings(a.cfg.GameDir)
		if ok {
			mods, err := buildModViews(a.cfg.GameDir)
			if err != nil {
				errJSON(w, 500, err)
				return
			}
			enabled, scripts, updates, unbound, fatal := 0, 0, 0, 0, 0
			for _, m := range mods {
				if m.Status.Enabled {
					enabled++
				}
				scripts += len(m.Scripts)
				if m.Status.Update == "available" {
					updates++
				}
				if m.Status.Nexus == "unbound" {
					unbound++
				}
				if m.Status.Health == "fatal" {
					fatal++
				}
			}
			out["mods"] = mods
			out["modCount"] = len(mods)
			out["enabledCount"] = enabled
			out["scriptCount"] = scripts
			out["updateCount"] = updates
			out["unboundCount"] = unbound
			out["fatalCount"] = fatal
			out["mergedExists"] = isDir(filepath.Join(modsRoot(a.cfg.GameDir), "mod0000_MergedFiles"))
		}
	}
	writeJSON(w, out)
}

func (a *App) handleGameScan(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"candidates": findGameCandidates()})
}

func (a *App) handleGameSelect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	ok, reason := validateGameDir(body.Dir)
	if !ok {
		errJSON(w, 400, fmt.Errorf("目录不可用：%s", reason))
		return
	}
	a.mu.Lock()
	a.cfg.GameDir = body.Dir
	err := saveConfig(a.cfg)
	a.mu.Unlock()
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	logf("选择游戏目录: %s", body.Dir)
	writeJSON(w, map[string]interface{}{"gameDir": body.Dir})
}

// ---------- Mods ----------

func (a *App) handleMods(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	mods, err := buildModViews(a.cfg.GameDir)
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	writeJSON(w, map[string]interface{}{"mods": mods})
}

func (a *App) handleModDetail(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		errJSON(w, 400, fmt.Errorf("缺少 id"))
		return
	}
	d, err := modDetail(a.cfg.GameDir, id)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, d)
}

func (a *App) handleModMeta(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string  `json:"id"`
		Name *string `json:"name"`
		Note *string `json:"note"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	err := withRecord(a.cfg.GameDir, body.ID, func(rec *ModRecord) error {
		if body.Name != nil {
			n := strings.TrimSpace(*body.Name)
			if n == "" {
				return fmt.Errorf("名称不能为空")
			}
			rec.Name = n
		}
		if body.Note != nil {
			rec.Note = *body.Note
		}
		return nil
	})
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("修改 mod %s 的名称/备注", body.ID)
	writeJSON(w, map[string]interface{}{"ok": true})
}

func (a *App) handleModToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Enable bool   `json:"enable"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	rec, err := findRecord(a.cfg.GameDir, body.ID)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	dir, err := resolveModDir(a.cfg.GameDir, rec.DirName)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	newName, err := setModEnabled(a.cfg.GameDir, filepath.Base(dir), body.Enable)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	_ = withRecord(a.cfg.GameDir, body.ID, func(r *ModRecord) error {
		r.DirName = stripOff(newName)
		return nil
	})
	logf("%s %s -> %s", map[bool]string{true: "启用", false: "停用"}[body.Enable], rec.Name, newName)
	writeJSON(w, map[string]interface{}{"id": body.ID, "dirName": newName})
}

func (a *App) handleModBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	rec, err := findRecord(a.cfg.GameDir, body.ID)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	dir, err := resolveModDir(a.cfg.GameDir, rec.DirName)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	info, err := backupMod(a.cfg.GameDir, filepath.Base(dir))
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	logf("备份 %s -> %s", rec.Name, info.File)
	writeJSON(w, info)
}

func (a *App) handleModRollback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string `json:"id"`
		File string `json:"file"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	name, err := rollbackMod(a.cfg.GameDir, body.ID, body.File)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("回滚 %s -> %s", body.ID, name)
	writeJSON(w, map[string]interface{}{"id": body.ID, "dirName": name})
}

func (a *App) handleModUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		FileID int    `json:"fileId"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := updateMod(a.cfg.GameDir, a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.ID, body.FileID)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("更新 %s: %s -> %s（备份 %s）", body.ID, res.OldVersion, res.NewVersion, res.Backup)
	writeJSON(w, res)
}

func (a *App) handleModBind(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Q      string `json:"q"`
		FileID int    `json:"fileId"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := bindNexus(a.cfg.GameDir, a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.ID, body.Q, body.FileID)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("绑定 %s -> nexus %d", body.ID, res.ModID)
	writeJSON(w, res)
}

func (a *App) handleModUnbind(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := unbindNexus(a.cfg.GameDir, body.ID); err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}

func (a *App) handleModDetect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	_ = decodeBody(r, &body)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	reg := loadRegistry()
	g := reg.game(a.cfg.GameDir, false)
	if g == nil {
		errJSON(w, 400, fmt.Errorf("该游戏目录还没有任何 mod 记录"))
		return
	}
	var results []DetectResult
	for _, rec := range g.Mods {
		if body.ID != "" && rec.ID != body.ID {
			continue
		}
		if body.ID == "" && rec.Nexus != nil && rec.Nexus.ModID > 0 {
			continue
		}
		res, err := detectOne(a.cfg.GameDir, a.cfg.NexusAPIKey, a.cfg.NexusDomain, rec.ID, rec)
		if err != nil {
			res = &DetectResult{ID: rec.ID, DirName: rec.DirName, Reason: err.Error()}
		}
		results = append(results, *res)
	}
	if results == nil {
		results = []DetectResult{}
	}
	writeJSON(w, map[string]interface{}{"results": results})
}

func (a *App) handleModCheckUpdates(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []string `json:"ids"`
	}
	_ = decodeBody(r, &body)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := checkUpdates(a.cfg.GameDir, a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.IDs)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, map[string]interface{}{"results": res})
}

func (a *App) handleModRenameDir(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID      string `json:"id"`
		DirName string `json:"dirName"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := renameModDir(a.cfg.GameDir, body.ID, body.DirName); err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("重命名目录 %s -> %s", body.ID, body.DirName)
	writeJSON(w, map[string]interface{}{"ok": true})
}

func (a *App) handleModForget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := forgetRecord(a.cfg.GameDir, body.ID); err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("移除记录 %s", body.ID)
	writeJSON(w, map[string]interface{}{"ok": true})
}

// ---------- 备份 ----------

func (a *App) handleBackups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"backups": listBackups(), "dir": backupsDir()})
}

func (a *App) handleBackupRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File  string `json:"file"`
		Force bool   `json:"force"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	name, err := restoreBackup(a.cfg.GameDir, body.File, body.Force)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("还原备份 %s -> %s", body.File, name)
	writeJSON(w, map[string]interface{}{"name": name})
}

func (a *App) handleBackupDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		File string `json:"file"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := deleteBackup(body.File); err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}

// ---------- 体检 / 修补 ----------

func (a *App) handleAnalysis(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	force := r.URL.Query().Get("force") == "1"
	an, err := analyze(a.cfg.GameDir, force)
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	// 把每个 mod 的最差严重度写回注册表，供 Mods 列表显示状态
	sev := map[string]string{}
	for _, o := range an.Overrides {
		cur, ok := sev[o.Mod]
		if !ok || rankSeverity(o.Severity) < rankSeverity(cur) {
			sev[o.Mod] = o.Severity
		}
	}
	_ = setHealth(a.cfg.GameDir, sev)
	writeJSON(w, an)
}

func rankSeverity(s string) int {
	switch s {
	case "fatal":
		return 0
	case "warn":
		return 1
	default:
		return 2
	}
}

func (a *App) handlePatchPlan(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mod string `json:"mod"`
		Rel string `json:"rel"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	plan, err := planPatch(a.cfg.GameDir, body.Mod, body.Rel)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, plan)
}

func (a *App) handlePatchApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mod   string   `json:"mod"`
		Rel   string   `json:"rel"`
		Names []string `json:"names"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	rec, err := applyPatch(a.cfg.GameDir, body.Mod, body.Rel, body.Names)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("修补 %s/%s: %v", body.Mod, body.Rel, rec.Items)
	writeJSON(w, rec)
}

func (a *App) handlePatchBackups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]interface{}{"backups": listPatchBackups(), "dir": patchBackupDir()})
}

func (a *App) handlePatchRollback(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	path, err := rollbackPatch(a.cfg.GameDir, body.ID)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("回滚补丁 %s -> %s", body.ID, path)
	writeJSON(w, map[string]interface{}{"path": path})
}

// ---------- Nexus ----------

func (a *App) handleNexusConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		masked := ""
		if k := strings.TrimSpace(a.cfg.NexusAPIKey); k != "" {
			if len(k) > 8 {
				masked = k[:4] + "****" + k[len(k)-4:]
			} else {
				masked = "****"
			}
		}
		writeJSON(w, map[string]interface{}{
			"configured": masked != "", "maskedKey": masked, "domain": a.cfg.NexusDomain,
		})
		return
	}
	var body struct {
		APIKey string `json:"apiKey"`
		Domain string `json:"domain"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	if strings.TrimSpace(body.APIKey) != "" {
		a.cfg.NexusAPIKey = strings.TrimSpace(body.APIKey)
	}
	if strings.TrimSpace(body.Domain) != "" {
		a.cfg.NexusDomain = strings.TrimSpace(body.Domain)
	}
	err := saveConfig(a.cfg)
	a.mu.Unlock()
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true})
}

func (a *App) handleNexusMod(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	id, err := parseModID(q)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	mod, err := nexusModInfo(a.cfg.NexusAPIKey, a.cfg.NexusDomain, id)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, mod)
}

func (a *App) handleNexusFiles(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.URL.Query().Get("modId"))
	if err != nil || id <= 0 {
		errJSON(w, 400, fmt.Errorf("modId 无效"))
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	files, err := nexusFiles(a.cfg.NexusAPIKey, a.cfg.NexusDomain, id)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, map[string]interface{}{"files": files})
}

func (a *App) handleNexusSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		errJSON(w, 400, fmt.Errorf("搜索词为空"))
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	mods, err := nexusSearch(a.cfg.NexusAPIKey, a.cfg.NexusDomain, q)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	writeJSON(w, map[string]interface{}{"mods": mods})
}

func (a *App) handleNexusInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ModID  int  `json:"modId"`
		FileID int  `json:"fileId"`
		Force  bool `json:"force"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	if err := a.requireNexus(); err != nil {
		errJSON(w, 400, err)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := nexusDownloadInstall(a.cfg.GameDir, a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.ModID, body.FileID, body.Force)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	// 从 mod-mgr 装的 mod 自动绑定 nexus id
	binding := &NexusBinding{ModID: body.ModID, FileID: body.FileID, BoundBy: "install", VersionSource: "install"}
	if info, ierr := nexusModInfo(a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.ModID); ierr == nil {
		binding.NexusName = info.Name
		binding.Author = info.Author
		binding.URL = info.URL
	}
	if files, ferr := nexusFiles(a.cfg.NexusAPIKey, a.cfg.NexusDomain, body.ModID); ferr == nil {
		for _, f := range files {
			if f.FileID == body.FileID {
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
	logf("安装 Nexus mod %d/%d -> %s（记录 %s）", body.ModID, body.FileID, res.ModName, id)
	writeJSON(w, map[string]interface{}{"result": res, "id": id})
}

// ---------- 本地压缩包安装 ----------

func (a *App) handleInstallLocal(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path  string `json:"path"`
		Force bool   `json:"force"`
	}
	if err := decodeBody(r, &body); err != nil {
		errJSON(w, 400, err)
		return
	}
	if !isFile(body.Path) {
		errJSON(w, 400, fmt.Errorf("文件不存在: %s", body.Path))
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := installFromArchive(a.cfg.GameDir, body.Path, body.Force)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	id := registerInstalled(a.cfg.GameDir, res.ModName, nil, res.Name)
	logf("本地安装 %s -> %s（记录 %s）", body.Path, res.ModName, id)
	writeJSON(w, map[string]interface{}{"result": res, "id": id})
}

func (a *App) handleInstallUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(512 << 20); err != nil {
		errJSON(w, 400, err)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		errJSON(w, 400, fmt.Errorf("缺少上传文件"))
		return
	}
	defer file.Close()
	force := r.FormValue("force") == "true"

	dst := filepath.Join(tempDir(), "upload-"+time.Now().Format("20060102-150405")+"-"+filepath.Base(header.Filename))
	if err := os.MkdirAll(tempDir(), 0o755); err != nil {
		errJSON(w, 500, err)
		return
	}
	out, err := os.Create(dst)
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	if _, err := io.Copy(out, file); err != nil {
		out.Close()
		os.Remove(dst)
		errJSON(w, 500, err)
		return
	}
	out.Close()
	defer os.Remove(dst)

	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	res, err := installFromArchive(a.cfg.GameDir, dst, force)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	id := registerInstalled(a.cfg.GameDir, res.ModName, nil, res.Name)
	logf("上传安装 %s -> %s（记录 %s）", header.Filename, res.ModName, id)
	writeJSON(w, map[string]interface{}{"result": res, "id": id})
}

func (a *App) handleLog(w http.ResponseWriter, r *http.Request) {
	b, err := os.ReadFile(logPath())
	if err != nil {
		writeJSON(w, map[string]interface{}{"lines": []string{}, "path": logPath()})
		return
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > 300 {
		lines = lines[len(lines)-300:]
	}
	writeJSON(w, map[string]interface{}{"lines": lines, "path": logPath()})
}
