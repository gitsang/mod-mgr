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

func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", a.handleState)
	mux.HandleFunc("/api/game/scan", a.handleGameScan)
	mux.HandleFunc("/api/game/select", a.handleGameSelect)
	mux.HandleFunc("/api/mods", a.handleMods)
	mux.HandleFunc("/api/mods/toggle", a.handleModToggle)
	mux.HandleFunc("/api/mods/backup", a.handleModBackup)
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

// ---------- handlers ----------

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]interface{}{
		"version":         "1.0.0",
		"gameDir":         a.cfg.GameDir,
		"configPath":      configPath(),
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
			mods, err := scanMods(a.cfg.GameDir)
			if err != nil {
				errJSON(w, 500, err)
				return
			}
			enabled := 0
			scripts := 0
			for _, m := range mods {
				if m.Enabled {
					enabled++
				}
				scripts += len(m.Scripts)
			}
			out["mods"] = mods
			out["modCount"] = len(mods)
			out["enabledCount"] = enabled
			out["scriptCount"] = scripts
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

func (a *App) handleMods(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.requireGame(); err != nil {
		errJSON(w, 400, err)
		return
	}
	mods, err := scanMods(a.cfg.GameDir)
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	writeJSON(w, map[string]interface{}{"mods": mods})
}

func (a *App) handleModToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name   string `json:"name"`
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
	newName, err := setModEnabled(a.cfg.GameDir, body.Name, body.Enable)
	if err != nil {
		errJSON(w, 400, err)
		return
	}
	logf("%s %s -> %s", map[bool]string{true: "启用", false: "停用"}[body.Enable], body.Name, newName)
	writeJSON(w, map[string]interface{}{"name": newName})
}

func (a *App) handleModBackup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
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
	info, err := backupMod(a.cfg.GameDir, body.Name)
	if err != nil {
		errJSON(w, 500, err)
		return
	}
	logf("备份 %s -> %s", body.Name, info.File)
	writeJSON(w, info)
}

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
	writeJSON(w, an)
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
	if strings.TrimSpace(a.cfg.NexusAPIKey) == "" {
		errJSON(w, 400, fmt.Errorf("尚未配置 Nexus API Key"))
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
	if strings.TrimSpace(a.cfg.NexusAPIKey) == "" {
		errJSON(w, 400, fmt.Errorf("尚未配置 Nexus API Key"))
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
	if strings.TrimSpace(a.cfg.NexusAPIKey) == "" {
		errJSON(w, 400, fmt.Errorf("尚未配置 Nexus API Key"))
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
	if strings.TrimSpace(a.cfg.NexusAPIKey) == "" {
		errJSON(w, 400, fmt.Errorf("尚未配置 Nexus API Key"))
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
	logf("安装 Nexus mod %d/%d -> %s", body.ModID, body.FileID, res.ModName)
	writeJSON(w, res)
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
	logf("本地安装 %s -> %s", body.Path, res.ModName)
	writeJSON(w, res)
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
	logf("上传安装 %s -> %s", header.Filename, res.ModName)
	writeJSON(w, res)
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
