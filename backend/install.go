package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// installFromArchive 解压压缩包 → 识别 mod 结构 → 安装到 Mods\。
func installFromArchive(gameDir, archive string, force bool) (*InstallResult, error) {
	ts := time.Now().Format("20060102-150405")
	work := filepath.Join(tempDir(), "install-"+ts)
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	extractDir := filepath.Join(work, "x")
	if err := extractArchive(archive, extractDir); err != nil {
		return nil, err
	}

	root, ok := findModRoot(extractDir)
	if !ok {
		return nil, fmt.Errorf("无法在压缩包里识别 mod 结构（没找到 mod* 目录或 content/scripts）")
	}

	var warnings []string
	for _, dangerous := range []string{"bin", "DLC", "dlc"} {
		if isDir(filepath.Join(extractDir, dangerous)) {
			warnings = append(warnings, fmt.Sprintf("压缩包根目录含 %s/，该 mod 可能还需要额外安装步骤", dangerous))
		}
	}

	name := filepath.Base(root)
	if !strings.HasPrefix(strings.ToLower(name), "mod") {
		name = "mod" + name
	}
	target := filepath.Join(modsRoot(gameDir), name)
	if isDir(target) {
		if !force {
			return nil, fmt.Errorf("Mods\\%s 已存在（勾选「覆盖」后重试）", name)
		}
		aside := filepath.Join(modsRoot(gameDir), fmt.Sprintf("%s%s.replaced-%s", disabledPrefix, name, ts))
		if err := os.Rename(target, aside); err != nil {
			return nil, err
		}
		warnings = append(warnings, "原 mod 已改名为 "+filepath.Base(aside))
	}
	if err := os.MkdirAll(modsRoot(gameDir), 0o755); err != nil {
		return nil, err
	}
	if err := copyTree(root, target); err != nil {
		return nil, err
	}
	return &InstallResult{
		ModName: name, Name: filepath.Base(root), Path: target,
		Files: countFiles(target), Warnings: warnings,
	}, nil
}
