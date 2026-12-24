package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- 数据模型 ----------
//
// 每个 mod 在注册表里有一条记录：
//   ID      随机生成，一旦分配永不变更（也不允许用户改）
//   Name    显示名称，可改
//   Note    备注，可改
//   DirName 磁盘上的目录名（不含 off_ 前缀），随启用/停用/重命名同步
//   Nexus   nexus 绑定：mod id / 已装版本 / 最新版本
//   Health  最近一次体检的结论缓存

const registryVersion = 1

// NexusBinding 记录 mod 与 Nexus 上条目的绑定关系。
type NexusBinding struct {
	ModID         int       `json:"modId"`
	FileID        int       `json:"fileId"`        // 已安装的文件
	Version       string    `json:"version"`       // 已安装版本
	VersionSource string    `json:"versionSource"` // install | file | guess | manual
	NexusName     string    `json:"nexusName"`
	Author        string    `json:"author"`
	URL           string    `json:"url"`
	LatestVersion string    `json:"latestVersion"`
	LatestFileID  int       `json:"latestFileId"`
	LatestName    string    `json:"latestName"`
	CheckedAt     time.Time `json:"checkedAt"`
	BoundBy       string    `json:"boundBy"` // install | auto-file | auto-name | manual
}

// HealthInfo 是体检结果在注册表里的缓存，避免每次列 mod 都重跑分析。
type HealthInfo struct {
	Severity  string    `json:"severity"` // fatal | warn | ok
	Files     int       `json:"files"`    // 参与判定的覆盖文件数
	CheckedAt time.Time `json:"checkedAt"`
}

// ModRecord 注册表里的一条 mod 记录。
type ModRecord struct {
	ID        string        `json:"id"`
	DirName   string        `json:"dirName"`
	Name      string        `json:"name"`
	Note      string        `json:"note"`
	Source    string        `json:"source"` // install | scan
	Nexus     *NexusBinding `json:"nexus"`
	Health    *HealthInfo   `json:"health"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

// GameRecord 单个游戏目录下的所有 mod 记录。
type GameRecord struct {
	Mods map[string]*ModRecord `json:"mods"` // id -> record
}

// Registry 整个注册表，按游戏目录分组。
type Registry struct {
	Version int                    `json:"version"`
	Games   map[string]*GameRecord `json:"games"`
}

var (
	regMu sync.Mutex
	reg   *Registry
)

func registryPath() string { return filepath.Join(configDir(), "registry.json") }

func loadRegistry() *Registry {
	if reg != nil {
		return reg
	}
	r := &Registry{Version: registryVersion, Games: map[string]*GameRecord{}}
	if b, err := os.ReadFile(registryPath()); err == nil {
		_ = json.Unmarshal(b, r)
	}
	if r.Games == nil {
		r.Games = map[string]*GameRecord{}
	}
	r.Version = registryVersion
	reg = r
	return r
}

func saveRegistry(r *Registry) error {
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	tmp := registryPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, registryPath())
}

// newModID 生成随机且不可变的 mod id。
func newModID() string {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		// 极端情况下退回时间戳，仍然保证唯一
		return fmt.Sprintf("m_%d", time.Now().UnixNano())
	}
	return "m_" + hex.EncodeToString(buf)
}

func normDir(name string) string { return strings.ToLower(stripOff(name)) }

func (r *Registry) game(gameDir string, create bool) *GameRecord {
	key := filepath.Clean(gameDir)
	g := r.Games[key]
	if g == nil && create {
		g = &GameRecord{Mods: map[string]*ModRecord{}}
		r.Games[key] = g
	}
	if g != nil && g.Mods == nil {
		g.Mods = map[string]*ModRecord{}
	}
	return g
}

// findByDir 按目录名（忽略大小写与 off_ 前缀）找记录。
func (g *GameRecord) findByDir(dir string) *ModRecord {
	want := normDir(dir)
	for _, rec := range g.Mods {
		if normDir(rec.DirName) == want {
			return rec
		}
	}
	return nil
}

func (g *GameRecord) findByID(id string) *ModRecord {
	if rec, ok := g.Mods[id]; ok {
		return rec
	}
	return nil
}

// ensure 为磁盘上出现的新目录补一条记录（source=scan）。
func (r *Registry) ensure(gameDir, dirName string) *ModRecord {
	g := r.game(gameDir, true)
	if rec := g.findByDir(dirName); rec != nil {
		return rec
	}
	now := time.Now()
	rec := &ModRecord{
		ID:        newModID(),
		DirName:   stripOff(dirName),
		Name:      stripOff(dirName),
		Source:    "scan",
		CreatedAt: now,
		UpdatedAt: now,
	}
	g.Mods[rec.ID] = rec
	return rec
}

// ---------- 对外视图 ----------

type NexusView struct {
	Bound         bool      `json:"bound"`
	ModID         int       `json:"modId"`
	FileID        int       `json:"fileId"`
	Version       string    `json:"version"`
	VersionSource string    `json:"versionSource"`
	LatestVersion string    `json:"latestVersion"`
	LatestFileID  int       `json:"latestFileId"`
	LatestName    string    `json:"latestName"`
	NexusName     string    `json:"nexusName"`
	Author        string    `json:"author"`
	URL           string    `json:"url"`
	CheckedAt     time.Time `json:"checkedAt"`
	BoundBy       string    `json:"boundBy"`
	Update        string    `json:"update"` // available | upToDate | ahead | unknown
}

// ModStatus 是派生出来的状态，UI 直接照着画徽章。
type ModStatus struct {
	Enabled     bool   `json:"enabled"`
	Active      bool   `json:"active"`      // 目录名以 mod 开头
	SettingsOff bool   `json:"settingsOff"` // mods.settings 里被禁用
	Missing     bool   `json:"missing"`     // 注册表里有、磁盘上没了
	Health      string `json:"health"`      // fatal | warn | ok | unknown
	Nexus       string `json:"nexus"`       // bound | unbound
	Update      string `json:"update"`      // available | upToDate | ahead | unknown | none
	State       string `json:"state"`       // missing | disabled | fatal | update | warn | unbound | ok
}

type ModView struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	DirName   string    `json:"dirName"`
	Note      string    `json:"note"`
	Source    string    `json:"source"`
	Path      string    `json:"path"`
	Exists    bool      `json:"exists"`
	Files     int       `json:"files"`
	Size      int64     `json:"size"`
	Scripts   []string  `json:"scripts"`
	Overrides []string  `json:"overrides"`
	Assets    int       `json:"assets"`
	ModTime   time.Time `json:"modTime"`
	Backups   int       `json:"backups"`
	Nexus     NexusView `json:"nexus"`
	Status    ModStatus `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func nexusView(b *NexusBinding) NexusView {
	if b == nil || b.ModID <= 0 {
		return NexusView{Bound: false, Update: "none"}
	}
	v := NexusView{
		Bound: true, ModID: b.ModID, FileID: b.FileID, Version: b.Version,
		VersionSource: b.VersionSource, LatestVersion: b.LatestVersion,
		LatestFileID: b.LatestFileID, LatestName: b.LatestName,
		NexusName: b.NexusName, Author: b.Author, URL: b.URL,
		CheckedAt: b.CheckedAt, BoundBy: b.BoundBy,
	}
	switch {
	case b.LatestVersion == "":
		v.Update = "unknown"
	case strings.TrimSpace(b.Version) == "":
		v.Update = "unknown"
	default:
		c := compareVersion(b.LatestVersion, b.Version)
		switch {
		case c > 0:
			v.Update = "available"
		case c == 0:
			v.Update = "upToDate"
		default:
			v.Update = "ahead"
		}
	}
	return v
}

func statusOf(rec *ModRecord, view *ModView) ModStatus {
	st := ModStatus{
		Enabled: view.Exists && view.Status.Active && !view.Status.SettingsOff,
		Active:  view.Status.Active, SettingsOff: view.Status.SettingsOff,
		Missing: !view.Exists,
		Health:  "unknown",
		Nexus:   "unbound",
		Update:  view.Nexus.Update,
	}
	if rec.Health != nil && rec.Health.Severity != "" {
		st.Health = rec.Health.Severity
	}
	if view.Nexus.Bound {
		st.Nexus = "bound"
	}
	switch {
	case st.Missing:
		st.State = "missing"
	case !st.Enabled:
		st.State = "disabled"
	case st.Health == "fatal":
		st.State = "fatal"
	case st.Update == "available":
		st.State = "update"
	case st.Health == "warn":
		st.State = "warn"
	case st.Nexus == "unbound":
		st.State = "unbound"
	default:
		st.State = "ok"
	}
	return st
}

// buildModViews 扫描磁盘 + 合并注册表，产出给前端的列表。
func buildModViews(gameDir string) ([]ModView, error) {
	scanned, err := scanMods(gameDir)
	if err != nil {
		return nil, err
	}
	r := loadRegistry()
	g := r.game(gameDir, true)

	byDir := map[string]ModInfo{}
	for _, m := range scanned {
		byDir[normDir(m.Name)] = m
	}

	used := map[string]bool{}
	var out []ModView

	makeView := func(rec *ModRecord, m *ModInfo) ModView {
		v := ModView{
			ID: rec.ID, Name: rec.Name, DirName: rec.DirName, Note: rec.Note,
			Source: rec.Source, Nexus: nexusView(rec.Nexus),
			CreatedAt: rec.CreatedAt, UpdatedAt: rec.UpdatedAt,
			Scripts: []string{}, Overrides: []string{},
		}
		if v.Name == "" {
			v.Name = rec.DirName
		}
		if m != nil {
			v.Exists = true
			v.Path = m.Path
			v.Files, v.Size, v.Assets = m.Files, m.Size, m.Assets
			v.Scripts, v.Overrides = m.Scripts, m.Overrides
			v.ModTime = m.ModTime
			v.Backups = m.Backups
			v.Status.Active = m.Active
			v.Status.SettingsOff = m.SettingsOff
		}
		v.Status = statusOf(rec, &v)
		return v
	}

	// 1) 磁盘上存在的 mod
	for _, m := range scanned {
		rec := g.findByDir(m.Name)
		if rec == nil {
			rec = r.ensure(gameDir, m.Name)
		}
		if used[rec.ID] {
			continue
		}
		used[rec.ID] = true
		mm := m
		out = append(out, makeView(rec, &mm))
	}

	// 2) 注册表里有、磁盘上已经没有的（目录被删/改名）
	for _, rec := range g.Mods {
		if used[rec.ID] {
			continue
		}
		out = append(out, makeView(rec, nil))
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Exists != out[j].Exists {
			return out[i].Exists
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	_ = saveRegistry(r)
	return out, nil
}

// ---------- 记录读写 ----------

func withRecord(gameDir, id string, fn func(rec *ModRecord) error) error {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil {
		return fmt.Errorf("该游戏目录还没有任何 mod 记录")
	}
	rec := g.findByID(id)
	if rec == nil {
		return fmt.Errorf("找不到 mod：%s", id)
	}
	if err := fn(rec); err != nil {
		return err
	}
	rec.UpdatedAt = time.Now()
	return saveRegistry(r)
}

func findRecord(gameDir, id string) (*ModRecord, error) {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil {
		return nil, fmt.Errorf("该游戏目录还没有任何 mod 记录")
	}
	rec := g.findByID(id)
	if rec == nil {
		return nil, fmt.Errorf("找不到 mod：%s", id)
	}
	return rec, nil
}

// forgetRecord 从注册表移除一条记录（不删磁盘文件）。
func forgetRecord(gameDir, id string) error {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil || g.Mods[id] == nil {
		return fmt.Errorf("找不到 mod：%s", id)
	}
	delete(g.Mods, id)
	return saveRegistry(r)
}

// setHealth 把体检结论写回注册表。
func setHealth(gameDir string, severities map[string]string) error {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil {
		return nil
	}
	now := time.Now()
	for dir, sev := range severities {
		rec := g.findByDir(dir)
		if rec == nil {
			continue
		}
		if rec.Health == nil {
			rec.Health = &HealthInfo{}
		}
		rec.Health.Severity = sev
		rec.Health.CheckedAt = now
	}
	return saveRegistry(r)
}

// compareVersion 比较两个版本号：>0 表示 a 更新。
func compareVersion(a, b string) int {
	pa, pb := versionTokens(a), versionTokens(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		var x, y string
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		xi, xok := atoiSafe(x)
		yi, yok := atoiSafe(y)
		if xok && yok {
			if xi != yi {
				if xi > yi {
					return 1
				}
				return -1
			}
			continue
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

func versionTokens(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "v")
	var out []string
	cur := strings.Builder{}
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') {
			cur.WriteRune(r)
		} else {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func atoiSafe(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

// registerInstalled 安装完成后登记/更新注册表；带 nexus 信息时自动绑定。
// 返回记录 id。
func registerInstalled(gameDir, dirName string, binding *NexusBinding, displayName string) string {
	r := loadRegistry()
	rec := r.ensure(gameDir, dirName)
	rec.Source = "install"
	if strings.TrimSpace(displayName) != "" {
		rec.Name = displayName
	} else if strings.TrimSpace(rec.Name) == "" {
		rec.Name = stripOff(dirName)
	}
	if binding != nil {
		rec.Nexus = binding
	}
	rec.UpdatedAt = time.Now()
	if err := saveRegistry(r); err != nil {
		logf("写注册表失败: %v", err)
	}
	return rec.ID
}
