package main

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const disabledPrefix = "off_"

// ModInfo 单个 mod 的扫描结果。
type ModInfo struct {
	Name        string    `json:"name"`
	Active      bool      `json:"active"`      // 目录名以 mod 开头（游戏才会加载）
	SettingsOff bool      `json:"settingsOff"` // mods.settings 里被禁用
	Enabled     bool      `json:"enabled"`     // 最终是否生效
	Path        string    `json:"path"`
	Files       int       `json:"files"`
	Size        int64     `json:"size"`
	Scripts     []string  `json:"scripts"`   // content/scripts 下的相对路径
	Overrides   []string  `json:"overrides"` // 其中覆盖了本体脚本的
	Assets      int       `json:"assets"`
	ModTime     time.Time `json:"modTime"`
	Backups     int       `json:"backups"`
}

func baseScriptsDir(gameDir string) string {
	return filepath.Join(gameDir, "content", "content0", "scripts")
}

func modsRoot(gameDir string) string { return filepath.Join(gameDir, "Mods") }

func documentsGameDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, "Documents", "The Witcher 3")
}

func modsSettingsPath(gameDir string) string {
	if d := documentsGameDir(); d != "" && isDir(d) {
		return filepath.Join(d, "mods.settings")
	}
	return filepath.Join(gameDir, "mods.settings")
}

func stripOff(name string) string {
	if strings.HasPrefix(strings.ToLower(name), disabledPrefix) {
		return name[len(disabledPrefix):]
	}
	return name
}

// readModsSettings 返回被禁用的 mod 名集合。
func readModsSettings(gameDir string) map[string]bool {
	off := map[string]bool{}
	b, err := os.ReadFile(modsSettingsPath(gameDir))
	if err != nil {
		return off
	}
	cur := ""
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if cur != "" && strings.HasPrefix(strings.ToLower(line), "enabled") {
			if i := strings.Index(line, "="); i >= 0 {
				v := strings.TrimSpace(strings.ToLower(line[i+1:]))
				off[cur] = v == "false" || v == "0"
			}
		}
	}
	return off
}

// setModsSettingsEntry 把 mods.settings 中某个 mod 设为启用/禁用（写前备份）。
func setModsSettingsEntry(gameDir, mod string, enabled bool) error {
	p := modsSettingsPath(gameDir)
	b, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		bak := p + "." + time.Now().Format("20060102-150405") + ".bak"
		_ = os.WriteFile(bak, b, 0o644)
	}
	lines := strings.Split(string(b), "\n")
	cur := ""
	found := false
	val := "true"
	if !enabled {
		val = "false"
	}
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			cur = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		if cur == mod && strings.HasPrefix(strings.ToLower(line), "enabled") {
			lines[i] = "Enabled=" + val
			found = true
		}
	}
	if !found {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "["+mod+"]", "Enabled="+val)
	}
	return os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644)
}

func scriptsRelPath(p string) (string, bool) {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "content") && strings.EqualFold(parts[i+1], "scripts") {
			return strings.Join(parts[i+2:], "/"), true
		}
	}
	return "", false
}

func scanMods(gameDir string) ([]ModInfo, error) {
	root := modsRoot(gameDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []ModInfo{}, nil
		}
		return nil, err
	}
	disabled := readModsSettings(gameDir)
	base := baseScriptsDir(gameDir)
	var out []ModInfo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		mi := ModInfo{Name: name, Path: filepath.Join(root, name), Scripts: []string{}, Overrides: []string{}}
		mi.Active = strings.HasPrefix(strings.ToLower(name), "mod")
		mi.SettingsOff = disabled[stripOff(name)]
		mi.Enabled = mi.Active && !mi.SettingsOff
		_ = filepath.WalkDir(mi.Path, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			info, ierr := d.Info()
			if ierr == nil {
				mi.Files++
				mi.Size += info.Size()
				if info.ModTime().After(mi.ModTime) {
					mi.ModTime = info.ModTime()
				}
			}
			if strings.HasSuffix(strings.ToLower(p), ".ws") {
				if rel, ok := scriptsRelPath(p); ok && rel != "" {
					mi.Scripts = append(mi.Scripts, rel)
					if isFile(filepath.Join(base, filepath.FromSlash(rel))) {
						mi.Overrides = append(mi.Overrides, rel)
					}
				}
			} else {
				mi.Assets++
			}
			return nil
		})
		sort.Strings(mi.Scripts)
		sort.Strings(mi.Overrides)
		mi.Backups = countBackups(name)
		out = append(out, mi)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func resolveModDir(gameDir, name string) (string, error) {
	root := modsRoot(gameDir)
	candidates := []string{name, disabledPrefix + name, stripOff(name)}
	for _, c := range candidates {
		p := filepath.Join(root, c)
		if isDir(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("找不到 mod 目录: %s", name)
}

// setModEnabled 用改名法启用/停用：游戏只加载以 mod 开头的目录。
func setModEnabled(gameDir, name string, enable bool) (string, error) {
	old := filepath.Join(modsRoot(gameDir), name)
	if !isDir(old) {
		return "", fmt.Errorf("mod 目录不存在: %s", name)
	}
	base := stripOff(name)
	var newName string
	if enable {
		newName = base
		if !strings.HasPrefix(strings.ToLower(newName), "mod") {
			newName = "mod" + newName
		}
	} else {
		newName = disabledPrefix + base
	}
	if newName == name {
		if enable {
			_ = setModsSettingsEntry(gameDir, newName, true)
		}
		return name, nil
	}
	target := filepath.Join(modsRoot(gameDir), newName)
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("目标目录已存在: %s", newName)
	}
	if err := os.Rename(old, target); err != nil {
		return "", err
	}
	if enable {
		_ = setModsSettingsEntry(gameDir, newName, true)
	}
	return newName, nil
}

// ---------- 备份 / 还原 ----------

type BackupInfo struct {
	File  string    `json:"file"`
	Mod   string    `json:"mod"`
	Time  time.Time `json:"time"`
	Size  int64     `json:"size"`
	Valid bool      `json:"valid"`
}

func countBackups(modName string) int {
	n := 0
	for _, b := range listBackups() {
		if b.Mod == modName || b.Mod == stripOff(modName) {
			n++
		}
	}
	return n
}

func listBackups() []BackupInfo {
	entries, err := os.ReadDir(backupsDir())
	if err != nil {
		return []BackupInfo{}
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".zip") {
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		mod := strings.TrimSuffix(e.Name(), ".zip")
		if i := strings.Index(mod, "__"); i > 0 {
			mod = mod[:i]
		}
		out = append(out, BackupInfo{
			File: e.Name(), Mod: mod, Time: info.ModTime(), Size: info.Size(), Valid: true,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

func zipDir(srcDir, destZip string) error {
	f, err := os.Create(destZip)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	base := filepath.Clean(srcDir)
	return filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		rel, rerr := filepath.Rel(base, p)
		if rerr != nil {
			return rerr
		}
		// 归档里保留一层 mod 目录名，还原时才能放回 Mods\<mod>
		w, werr := zw.Create(filepath.ToSlash(filepath.Join(filepath.Base(base), rel)))
		if werr != nil {
			return werr
		}
		src, oerr := os.Open(p)
		if oerr != nil {
			return oerr
		}
		defer src.Close()
		_, cerr := io.Copy(w, src)
		return cerr
	})
}

func backupMod(gameDir, name string) (*BackupInfo, error) {
	dir, err := resolveModDir(gameDir, name)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(backupsDir(), 0o755); err != nil {
		return nil, err
	}
	fname := fmt.Sprintf("%s__%s.zip", filepath.Base(dir), time.Now().Format("20060102-150405"))
	dest := filepath.Join(backupsDir(), fname)
	if err := zipDir(dir, dest); err != nil {
		return nil, err
	}
	st, _ := os.Stat(dest)
	var size int64
	var mt time.Time
	if st != nil {
		size = st.Size()
		mt = st.ModTime()
	}
	return &BackupInfo{File: fname, Mod: filepath.Base(dir), Time: mt, Size: size, Valid: true}, nil
}

func unzipTo(zipPath, destDir string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer r.Close()
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	top := ""
	for _, f := range r.File {
		name := filepath.ToSlash(f.Name)
		if strings.HasPrefix(name, "../") || strings.Contains(name, "/../") || filepath.IsAbs(name) {
			return "", fmt.Errorf("压缩包含非法路径: %s", f.Name)
		}
		if top == "" {
			if i := strings.Index(name, "/"); i > 0 {
				top = name[:i]
			} else {
				top = name
			}
		}
		target := filepath.Join(destDir, filepath.FromSlash(name))
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", err
		}
		rc, oerr := f.Open()
		if oerr != nil {
			return "", oerr
		}
		out, cerr := os.Create(target)
		if cerr != nil {
			rc.Close()
			return "", cerr
		}
		_, werr := io.Copy(out, rc)
		out.Close()
		rc.Close()
		if werr != nil {
			return "", werr
		}
	}
	return top, nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, oerr := os.Open(p)
		if oerr != nil {
			return oerr
		}
		defer in.Close()
		out, cerr := os.Create(target)
		if cerr != nil {
			return cerr
		}
		defer out.Close()
		_, werr := io.Copy(out, in)
		return werr
	})
}

// restoreBackup 从备份还原 mod；目标已存在时需要 force。
func restoreBackup(gameDir, file string, force bool) (string, error) {
	zipPath := filepath.Join(backupsDir(), filepath.Base(file))
	if !isFile(zipPath) {
		return "", fmt.Errorf("备份不存在: %s", file)
	}
	tmp := filepath.Join(tempDir(), "restore-"+time.Now().Format("20060102-150405"))
	defer os.RemoveAll(tmp)
	top, err := unzipTo(zipPath, tmp)
	if err != nil {
		return "", err
	}
	if top == "" {
		return "", fmt.Errorf("备份内容为空")
	}
	src := filepath.Join(tmp, top)
	if !isDir(src) {
		src = tmp
		top = filepath.Base(strings.TrimSuffix(zipPath, ".zip"))
		if i := strings.Index(top, "__"); i > 0 {
			top = top[:i]
		}
	}
	target := filepath.Join(modsRoot(gameDir), top)
	if isDir(target) {
		if !force {
			return "", fmt.Errorf("目标已存在: %s（需要 force 覆盖）", top)
		}
		aside := filepath.Join(modsRoot(gameDir), fmt.Sprintf("%s%s.replaced-%s", disabledPrefix, top, time.Now().Format("20060102-150405")))
		if err := os.Rename(target, aside); err != nil {
			return "", err
		}
	}
	if err := copyTree(src, target); err != nil {
		return "", err
	}
	return top, nil
}

func deleteBackup(file string) error {
	p := filepath.Join(backupsDir(), filepath.Base(file))
	if !isFile(p) {
		return fmt.Errorf("备份不存在")
	}
	return os.Remove(p)
}
