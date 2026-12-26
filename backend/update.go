package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---------- 检查更新 / 更新安装 ----------

type UpdateCheckResult struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DirName       string `json:"dirName"`
	ModID         int    `json:"modId"`
	Version       string `json:"version"`
	LatestVersion string `json:"latestVersion"`
	LatestFileID  int    `json:"latestFileId"`
	LatestName    string `json:"latestName"`
	Update        string `json:"update"`
	Error         string `json:"error"`
}

// pickLatestFile 选出「主文件」里最新上传的那个。
func pickLatestFile(files []NexusFile) *NexusFile {
	if len(files) == 0 {
		return nil
	}
	main := make([]NexusFile, 0, len(files))
	for _, f := range files {
		if strings.Contains(strings.ToLower(f.Category), "main") {
			main = append(main, f)
		}
	}
	pool := main
	if len(pool) == 0 {
		pool = files
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].Uploaded > pool[j].Uploaded })
	f := pool[0]
	return &f
}

// checkUpdates 查询绑定 mod 的最新版本并写回注册表。
func checkUpdates(gameDir, apiKey, domain string, ids []string) ([]UpdateCheckResult, error) {
	r := loadRegistry()
	g := r.game(gameDir, false)
	if g == nil {
		return nil, fmt.Errorf("该游戏目录还没有任何 mod 记录")
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}

	var out []UpdateCheckResult
	changed := false
	for _, rec := range g.Mods {
		if len(want) > 0 && !want[rec.ID] {
			continue
		}
		res := UpdateCheckResult{ID: rec.ID, Name: rec.Name, DirName: rec.DirName}
		if rec.Nexus == nil || rec.Nexus.ModID <= 0 {
			res.Error = "未绑定 Nexus"
			out = append(out, res)
			continue
		}
		res.ModID = rec.Nexus.ModID
		res.Version = rec.Nexus.Version
		files, err := nexusFiles(apiKey, domain, rec.Nexus.ModID)
		if err != nil {
			res.Error = err.Error()
			out = append(out, res)
			continue
		}
		f := pickLatestFile(files)
		if f == nil {
			res.Error = "Nexus 上没有可用文件"
			out = append(out, res)
			continue
		}
		rec.Nexus.LatestVersion = f.Version
		rec.Nexus.LatestFileID = f.FileID
		rec.Nexus.LatestName = f.Name
		rec.Nexus.CheckedAt = time.Now()
		rec.UpdatedAt = time.Now()
		changed = true

		res.LatestVersion, res.LatestFileID, res.LatestName = f.Version, f.FileID, f.Name
		switch {
		case strings.TrimSpace(rec.Nexus.Version) == "":
			res.Update = "unknown"
		case compareVersion(f.Version, rec.Nexus.Version) > 0:
			res.Update = "available"
		case compareVersion(f.Version, rec.Nexus.Version) == 0:
			res.Update = "upToDate"
		default:
			res.Update = "ahead"
		}
		out = append(out, res)
	}
	if changed {
		_ = saveRegistry(r)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func downloadFile(url, dest string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type UpdateResult struct {
	ID         string   `json:"id"`
	ModName    string   `json:"modName"`
	Path       string   `json:"path"`
	Files      int      `json:"files"`
	Backup     string   `json:"backup"`
	OldVersion string   `json:"oldVersion"`
	NewVersion string   `json:"newVersion"`
	Warnings   []string `json:"warnings"`
}

// updateMod 备份 → 下载新版本 → 原地替换目录内容（保留 id / 名称 / 备注）。
func updateMod(gameDir, apiKey, domain, id string, fileID int) (*UpdateResult, error) {
	return updateModCore(gameDir, apiKey, domain, id, fileID, func(modID, fid int) (string, error) {
		return nexusDownloadLink(apiKey, domain, modID, fid)
	})
}

// updateModSigned 用 nxm 链接的 key/expires 换直链来更新（非会员可用）。
func updateModSigned(gameDir, apiKey, domain, id string, fileID int, link *NxmLink) (*UpdateResult, error) {
	return updateModCore(gameDir, apiKey, domain, id, fileID, func(modID, fid int) (string, error) {
		return nexusDownloadLinkSigned(apiKey, domain, modID, fid, link.Key, link.Expires)
	})
}

func updateModCore(gameDir, apiKey, domain, id string, fileID int,
	resolve func(modID, fileID int) (string, error)) (*UpdateResult, error) {
	rec, err := findRecord(gameDir, id)
	if err != nil {
		return nil, err
	}
	if rec.Nexus == nil || rec.Nexus.ModID <= 0 {
		return nil, fmt.Errorf("该 mod 还没有绑定 Nexus，无法更新")
	}
	if fileID <= 0 {
		fileID = rec.Nexus.LatestFileID
	}
	if fileID <= 0 {
		files, ferr := nexusFiles(apiKey, domain, rec.Nexus.ModID)
		if ferr != nil {
			return nil, ferr
		}
		f := pickLatestFile(files)
		if f == nil {
			return nil, fmt.Errorf("Nexus 上没有可用文件")
		}
		fileID = f.FileID
	}
	// 找到这个文件的版本号
	var newVersion string
	if files, ferr := nexusFiles(apiKey, domain, rec.Nexus.ModID); ferr == nil {
		for _, f := range files {
			if f.FileID == fileID {
				newVersion = f.Version
				break
			}
		}
	}

	dir, err := resolveModDir(gameDir, rec.DirName)
	if err != nil {
		return nil, err
	}

	// 1) 先备份，出问题能回滚
	bk, err := backupMod(gameDir, filepath.Base(dir))
	if err != nil {
		return nil, fmt.Errorf("更新前备份失败：%v", err)
	}

	// 2) 下载并解压
	link, err := resolve(rec.Nexus.ModID, fileID)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Format("20060102-150405")
	work := filepath.Join(tempDir(), fmt.Sprintf("update-%d-%d-%s", rec.Nexus.ModID, fileID, ts))
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	archive := filepath.Join(work, "download.archive")
	if err := downloadFile(link, archive); err != nil {
		return nil, err
	}
	extractDir := filepath.Join(work, "x")
	if err := extractArchive(archive, extractDir); err != nil {
		return nil, err
	}
	root, ok := findModRoot(extractDir)
	if !ok {
		return nil, fmt.Errorf("新版本压缩包里识别不出 mod 结构（没找到 mod* 目录或 content/scripts）")
	}

	// 3) 原地替换：旧目录挪到临时处，新内容拷进同名目录
	aside := filepath.Join(work, "old")
	if err := os.Rename(dir, aside); err != nil {
		return nil, err
	}
	if err := copyTree(root, dir); err != nil {
		// 失败时把旧目录放回去
		_ = os.RemoveAll(dir)
		_ = os.Rename(aside, dir)
		return nil, err
	}

	var warnings []string
	for _, dangerous := range []string{"bin", "DLC", "dlc"} {
		if isDir(filepath.Join(extractDir, dangerous)) {
			warnings = append(warnings, fmt.Sprintf("压缩包根目录含 %s/，该 mod 可能还需要额外安装步骤", dangerous))
		}
	}
	if old, oerr := os.ReadDir(aside); oerr == nil && len(old) > 0 {
		warnings = append(warnings, "旧版本已备份为 "+bk.File)
	}

	oldVersion := rec.Nexus.Version
	if err := withRecord(gameDir, id, func(r *ModRecord) error {
		if r.Nexus == nil {
			r.Nexus = &NexusBinding{ModID: rec.Nexus.ModID}
		}
		r.Nexus.FileID = fileID
		if newVersion != "" {
			r.Nexus.Version = newVersion
			r.Nexus.VersionSource = "install"
			r.Nexus.LatestVersion = newVersion
			r.Nexus.LatestFileID = fileID
		}
		r.Nexus.CheckedAt = time.Now()
		return nil
	}); err != nil {
		warnings = append(warnings, "更新成功但写回注册表失败："+err.Error())
	}

	return &UpdateResult{
		ID: id, ModName: filepath.Base(dir), Path: dir, Files: countFiles(dir),
		Backup: bk.File, OldVersion: oldVersion, NewVersion: newVersion, Warnings: warnings,
	}, nil
}

// ---------- 手动绑定 / 解绑 ----------

type BindResult struct {
	ID      string `json:"id"`
	ModID   int    `json:"modId"`
	Version string `json:"version"`
	BoundBy string `json:"boundBy"`
}

// bindNexus 手动绑定：q 可以是 nexus 链接或纯数字 id；fileId 可选（指定已装的是哪个文件）。
func bindNexus(gameDir, apiKey, domain, id, q string, fileID int) (*BindResult, error) {
	rec, err := findRecord(gameDir, id)
	if err != nil {
		return nil, err
	}
	modID, err := parseModID(q)
	if err != nil {
		return nil, err
	}
	info, err := nexusModInfo(apiKey, domain, modID)
	if err != nil {
		return nil, err
	}
	b := bindingFromInfo(info, "manual")

	if fileID > 0 {
		if files, ferr := nexusFiles(apiKey, domain, modID); ferr == nil {
			for _, f := range files {
				if f.FileID == fileID {
					b.FileID = f.FileID
					b.Version = f.Version
					b.VersionSource = "manual"
					break
				}
			}
		}
	}
	if b.Version == "" {
		var dirTime time.Time
		if dir, derr := resolveModDir(gameDir, rec.DirName); derr == nil {
			dirTime = dirModTime(dir)
		}
		b.Version, b.VersionSource = guessInstalledVersion(apiKey, domain, modID, dirTime)
	}

	if err := withRecord(gameDir, id, func(r *ModRecord) error {
		r.Nexus = b
		return nil
	}); err != nil {
		return nil, err
	}
	return &BindResult{ID: id, ModID: modID, Version: b.Version, BoundBy: b.BoundBy}, nil
}

func unbindNexus(gameDir, id string) error {
	return withRecord(gameDir, id, func(r *ModRecord) error {
		r.Nexus = nil
		return nil
	})
}
