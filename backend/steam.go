package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// GameCandidate 一个候选游戏目录。
type GameCandidate struct {
	Dir      string   `json:"dir"`
	Valid    bool     `json:"valid"`
	Reason   string   `json:"reason"`
	Source   string   `json:"source"`
	Warnings []string `json:"warnings"`
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// validateGameDir 判断目录是否是可用的巫师3 安装。
// 只要求存在 content\content0（脚本与资源都在这里），主程序缺失不算致命，
// 因为 mod 管理本身不依赖 exe，缺失时通过 gameWarnings 提示。
func validateGameDir(dir string) (bool, string) {
	if !isDir(dir) {
		return false, "目录不存在"
	}
	if !isDir(filepath.Join(dir, "content", "content0")) {
		return false, "缺少 content\\content0"
	}
	return true, ""
}

// gameWarnings 返回不影响 mod 管理、但值得提醒的问题。
func gameWarnings(dir string) []string {
	var w []string
	exes := []string{
		filepath.Join(dir, "bin", "x64_dx12", "witcher3.exe"),
		filepath.Join(dir, "bin", "x64", "witcher3.exe"),
	}
	found := false
	for _, e := range exes {
		if isFile(e) {
			found = true
			break
		}
	}
	if !found {
		w = append(w, "缺少 bin\\x64_dx12\\witcher3.exe：游戏本体文件缺失，请在 Steam 里「验证游戏文件的完整性」")
	}
	if !isDir(filepath.Join(dir, "Mods")) {
		w = append(w, "没有 Mods 目录（首次安装 mod 时会自动创建）")
	}
	return w
}

var vdfPathRe = regexp.MustCompile(`(?i)"path"\s*"([^"]+)"`)

func steamRoots() []string {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = filepath.Clean(p)
		if p == "" || seen[p] {
			return
		}
		if isDir(p) {
			seen[p] = true
			out = append(out, p)
		}
	}

	// 注册表里的 SteamPath
	if b, err := exec.Command("reg", "query", `HKCU\Software\Valve\Steam`, "/v", "SteamPath").Output(); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "steampath") {
				if i := strings.Index(low, "reg_sz"); i >= 0 {
					add(strings.TrimSpace(line[i+len("reg_sz"):]))
				}
			}
		}
	}

	// 兜底：各盘常见位置
	for c := 'A'; c <= 'Z'; c++ {
		root := string(c) + `:\`
		if !isDir(root) {
			continue
		}
		for _, sub := range []string{`Steam`, `SteamLibrary`, `Games\Steam`, `Program Files (x86)\Steam`, `Program Files\Steam`} {
			add(filepath.Join(root, sub))
		}
	}
	return out
}

func steamLibraries() []string {
	seen := map[string]bool{}
	var libs []string
	add := func(p string) {
		p = filepath.Clean(p)
		if p == "" || seen[p] {
			return
		}
		if isDir(filepath.Join(p, "steamapps")) {
			seen[p] = true
			libs = append(libs, p)
		}
	}
	for _, root := range steamRoots() {
		add(root)
		for _, vdf := range []string{
			filepath.Join(root, "steamapps", "libraryfolders.vdf"),
			filepath.Join(root, "libraryfolders.vdf"),
			filepath.Join(root, "config", "libraryfolders.vdf"),
		} {
			b, err := os.ReadFile(vdf)
			if err != nil {
				continue
			}
			for _, m := range vdfPathRe.FindAllStringSubmatch(string(b), -1) {
				add(strings.ReplaceAll(m[1], `\\`, `\`))
			}
		}
	}
	return libs
}

// findGameCandidates 扫描所有 Steam 库，找 The Witcher 3 安装目录。
func findGameCandidates() []GameCandidate {
	seen := map[string]bool{}
	var out []GameCandidate
	for _, lib := range steamLibraries() {
		dir := filepath.Join(lib, "steamapps", "common", "The Witcher 3")
		if seen[dir] || !isDir(dir) {
			continue
		}
		seen[dir] = true
		ok, reason := validateGameDir(dir)
		src := "steam"
		if isFile(filepath.Join(lib, "steamapps", "appmanifest_292030.acf")) {
			src = "steam(appmanifest 292030)"
		}
		out = append(out, GameCandidate{
			Dir: dir, Valid: ok, Reason: reason, Source: src,
			Warnings: gameWarnings(dir),
		})
	}
	return out
}
