package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ---------- 详情 / 回滚 ----------

type ModDetail struct {
	Mod     ModView       `json:"mod"`
	Backups []BackupInfo  `json:"backups"`
	Patches []PatchBackup `json:"patches"`
}

func backupsOf(dirName string) []BackupInfo {
	want := normDir(dirName)
	out := []BackupInfo{}
	for _, b := range listBackups() {
		if normDir(b.Mod) == want {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

func patchesOf(dirName string) []PatchBackup {
	want := normDir(dirName)
	out := []PatchBackup{}
	for _, p := range listPatchBackups() {
		if normDir(p.Mod) == want {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })
	return out
}

func modDetail(gameDir, id string) (*ModDetail, error) {
	rec, err := findRecord(gameDir, id)
	if err != nil {
		return nil, err
	}
	views, err := buildModViews(gameDir)
	if err != nil {
		return nil, err
	}
	var view ModView
	found := false
	for _, v := range views {
		if v.ID == id {
			view, found = v, true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("找不到 mod：%s", id)
	}
	return &ModDetail{
		Mod:     view,
		Backups: backupsOf(rec.DirName),
		Patches: patchesOf(rec.DirName),
	}, nil
}

// rollbackMod 用备份还原 mod（默认取最近一次）。
func rollbackMod(gameDir, id, file string) (string, error) {
	rec, err := findRecord(gameDir, id)
	if err != nil {
		return "", err
	}
	if file == "" {
		list := backupsOf(rec.DirName)
		if len(list) == 0 {
			return "", fmt.Errorf("这个 mod 还没有备份")
		}
		file = list[0].File
	}
	name, err := restoreBackup(gameDir, file, true)
	if err != nil {
		return "", err
	}
	_ = withRecord(gameDir, id, func(r *ModRecord) error {
		r.DirName = stripOff(name)
		if strings.TrimSpace(r.Name) == "" {
			r.Name = r.DirName
		}
		return nil
	})
	return name, nil
}

// renameModDir 改磁盘目录名（加载顺序靠目录名，必要时才用）。
func renameModDir(gameDir, id, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return fmt.Errorf("新目录名不能为空")
	}
	if strings.ContainsAny(newName, `\/:*?"<>|`) {
		return fmt.Errorf("目录名不能包含 \\ / : * ? \" < > |")
	}
	rec, err := findRecord(gameDir, id)
	if err != nil {
		return err
	}
	dir, err := resolveModDir(gameDir, rec.DirName)
	if err != nil {
		return err
	}
	// 保持当前的启用/停用前缀
	prefix := ""
	if strings.HasPrefix(strings.ToLower(filepath.Base(dir)), disabledPrefix) {
		prefix = disabledPrefix
	}
	target := filepath.Join(modsRoot(gameDir), prefix+newName)
	if isDir(target) {
		return fmt.Errorf("目标目录已存在：%s", filepath.Base(target))
	}
	if err := os.Rename(dir, target); err != nil {
		return err
	}
	return withRecord(gameDir, id, func(r *ModRecord) error {
		r.DirName = stripOff(newName)
		return nil
	})
}
