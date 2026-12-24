package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const nexusBase = "https://api.nexusmods.com"

type NexusMod struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Summary   string `json:"summary"`
	Version   string `json:"version"`
	Author    string `json:"author"`
	Downloads int    `json:"downloads"`
	URL       string `json:"url"`
}

type NexusFile struct {
	FileID      int    `json:"fileId"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Category    string `json:"category"`
	SizeKB      int64  `json:"sizeKb"`
	Uploaded    int64  `json:"uploaded"`
	Description string `json:"description"`
	URL         string `json:"url"`
}

type InstallResult struct {
	ModName  string   `json:"modName"`
	Path     string   `json:"path"`
	Files    int      `json:"files"`
	Warnings []string `json:"warnings"`
}

var modIDRe = regexp.MustCompile(`(?i)nexusmods\.com/[^/]+/mods/(\d+)`)

func parseModID(s string) (int, error) {
	s = strings.TrimSpace(s)
	if m := modIDRe.FindStringSubmatch(s); m != nil {
		return strconv.Atoi(m[1])
	}
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n, nil
	}
	return 0, fmt.Errorf("无法解析 mod ID: %s", s)
}

func nexusDo(apiKey, method, url string, body io.Reader) ([]byte, int, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("apikey", apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "w3modmgr/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return b, resp.StatusCode, err
}

func nexusErr(status int, b []byte) error {
	msg := strings.TrimSpace(string(b))
	if len(msg) > 300 {
		msg = msg[:300]
	}
	switch status {
	case 401, 403:
		return fmt.Errorf("Nexus 拒绝访问（%d）：API Key 无效，或该操作需要 Nexus 会员。%s", status, msg)
	case 404:
		return fmt.Errorf("Nexus 找不到该资源（404）")
	}
	return fmt.Errorf("Nexus 请求失败（%d）：%s", status, msg)
}

func nexusGameID(apiKey, domain string) (int, error) {
	b, st, err := nexusDo(apiKey, "GET", fmt.Sprintf("%s/v1/games/%s.json", nexusBase, domain), nil)
	if err != nil {
		return 0, err
	}
	if st != 200 {
		return 0, nexusErr(st, b)
	}
	var g struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return 0, err
	}
	return g.ID, nil
}

func nexusModInfo(apiKey, domain string, modID int) (*NexusMod, error) {
	b, st, err := nexusDo(apiKey, "GET", fmt.Sprintf("%s/v1/games/%s/mods/%d.json", nexusBase, domain, modID), nil)
	if err != nil {
		return nil, err
	}
	if st != 200 {
		return nil, nexusErr(st, b)
	}
	var raw struct {
		ModID     int    `json:"mod_id"`
		Name      string `json:"name"`
		Summary   string `json:"summary"`
		Version   string `json:"version"`
		Author    string `json:"author"`
		Downloads int    `json:"mod_downloads"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	return &NexusMod{
		ID: raw.ModID, Name: raw.Name, Summary: raw.Summary, Version: raw.Version,
		Author: raw.Author, Downloads: raw.Downloads,
		URL: fmt.Sprintf("https://www.nexusmods.com/%s/mods/%d", domain, modID),
	}, nil
}

func nexusFiles(apiKey, domain string, modID int) ([]NexusFile, error) {
	b, st, err := nexusDo(apiKey, "GET", fmt.Sprintf("%s/v1/games/%s/mods/%d/files.json", nexusBase, domain, modID), nil)
	if err != nil {
		return nil, err
	}
	if st != 200 {
		return nil, nexusErr(st, b)
	}
	var raw struct {
		Files []struct {
			FileID      int    `json:"file_id"`
			Name        string `json:"name"`
			Version     string `json:"version"`
			Category    string `json:"category_name"`
			SizeKB      int64  `json:"size_kb"`
			Uploaded    int64  `json:"uploaded_timestamp"`
			Description string `json:"description"`
		} `json:"files"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	out := make([]NexusFile, 0, len(raw.Files))
	for _, f := range raw.Files {
		out = append(out, NexusFile{
			FileID: f.FileID, Name: f.Name, Version: f.Version, Category: f.Category,
			SizeKB: f.SizeKB, Uploaded: f.Uploaded, Description: f.Description,
			URL: fmt.Sprintf("https://www.nexusmods.com/%s/mods/%d?tab=files&file_id=%d", domain, modID, f.FileID),
		})
	}
	return out, nil
}

// nexusSearch 使用 GraphQL v2 搜索（best-effort，失败时前端会退化为浏览器搜索）。
func nexusSearch(apiKey, domain, query string) ([]NexusMod, error) {
	gid, err := nexusGameID(apiKey, domain)
	if err != nil {
		return nil, err
	}
	gql := `query Search($gameId: Int!, $search: String!, $count: Int!) {
  mods(gameId: $gameId, search: $search, first: $count) {
    nodes { id name summary version downloads author { name } }
  }
}`
	payload := map[string]interface{}{
		"query": gql,
		"variables": map[string]interface{}{
			"gameId": gid, "search": query, "count": 20,
		},
	}
	pb, _ := json.Marshal(payload)
	b, st, err := nexusDo(apiKey, "POST", nexusBase+"/v2/graphql", strings.NewReader(string(pb)))
	if err != nil {
		return nil, err
	}
	if st != 200 {
		return nil, nexusErr(st, b)
	}
	var raw struct {
		Data struct {
			Mods struct {
				Nodes []struct {
					ID        int    `json:"id"`
					Name      string `json:"name"`
					Summary   string `json:"summary"`
					Version   string `json:"version"`
					Downloads int    `json:"downloads"`
					Author    struct {
						Name string `json:"name"`
					} `json:"author"`
				} `json:"nodes"`
			} `json:"mods"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	if len(raw.Errors) > 0 {
		return nil, fmt.Errorf("Nexus 搜索失败：%s", raw.Errors[0].Message)
	}
	out := make([]NexusMod, 0, len(raw.Data.Mods.Nodes))
	for _, n := range raw.Data.Mods.Nodes {
		out = append(out, NexusMod{
			ID: n.ID, Name: n.Name, Summary: n.Summary, Version: n.Version,
			Author: n.Author.Name, Downloads: n.Downloads,
			URL: fmt.Sprintf("https://www.nexusmods.com/%s/mods/%d", domain, n.ID),
		})
	}
	return out, nil
}

func nexusDownloadLink(apiKey, domain string, modID, fileID int) (string, error) {
	b, st, err := nexusDo(apiKey, "GET",
		fmt.Sprintf("%s/v1/games/%s/mods/%d/files/%d/download_link.json", nexusBase, domain, modID, fileID), nil)
	if err != nil {
		return "", err
	}
	if st != 200 {
		return "", nexusErr(st, b)
	}
	var raw struct {
		URI string `json:"URI"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return "", err
	}
	if raw.URI == "" {
		return "", fmt.Errorf("Nexus 未返回下载链接")
	}
	return raw.URI, nil
}

func sevenZipPath() string {
	cands := []string{
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	}
	for _, c := range cands {
		if isFile(c) {
			return c
		}
	}
	if p, err := exec.LookPath("7z"); err == nil {
		return p
	}
	return ""
}

func winRarPath() string {
	cands := []string{
		`C:\Program Files\WinRAR\WinRAR.exe`,
		`C:\Program Files (x86)\WinRAR\WinRAR.exe`,
	}
	for _, c := range cands {
		if isFile(c) {
			return c
		}
	}
	return ""
}

func extractArchive(archive, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	if z := sevenZipPath(); z != "" {
		cmd := exec.Command(z, "x", "-y", "-o"+dest, archive)
		if out, err := cmd.CombinedOutput(); err == nil {
			return nil
		} else {
			last := out
			if len(last) > 400 {
				last = last[len(last)-400:]
			}
			if r := winRarPath(); r == "" {
				return fmt.Errorf("7-Zip 解压失败：%s", strings.TrimSpace(string(last)))
			}
		}
	}
	if r := winRarPath(); r != "" {
		cmd := exec.Command(r, "x", "-y", archive, dest+string(os.PathSeparator))
		if out, err := cmd.CombinedOutput(); err != nil {
			if len(out) > 400 {
				out = out[len(out)-400:]
			}
			return fmt.Errorf("WinRAR 解压失败：%s", strings.TrimSpace(string(out)))
		}
		return nil
	}
	return fmt.Errorf("找不到 7-Zip 或 WinRAR，无法解压")
}

// findModRoot 在解压目录里定位 mod 根目录（含 content / scripts 的那层）。
func findModRoot(dir string) (string, bool) {
	type cand struct {
		path  string
		depth int
	}
	var best *cand
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || !info.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, p)
		if rerr != nil {
			return nil
		}
		depth := 0
		if rel != "." {
			depth = len(strings.Split(filepath.ToSlash(rel), "/"))
		}
		if depth > 4 {
			return filepath.SkipDir
		}
		name := strings.ToLower(filepath.Base(p))
		hasContent := isDir(filepath.Join(p, "content")) || isDir(filepath.Join(p, "scripts"))
		if !hasContent {
			return nil
		}
		if !strings.HasPrefix(name, "mod") && depth != 0 {
			return nil
		}
		if best == nil || depth < best.depth {
			c := cand{path: p, depth: depth}
			best = &c
		}
		return nil
	})
	if best == nil {
		return "", false
	}
	return best.path, true
}

func countFiles(dir string) int {
	n := 0
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// nexusDownloadInstall 下载 → 解压 → 识别结构 → 安装到 Mods\。
func nexusDownloadInstall(gameDir, apiKey, domain string, modID, fileID int, force bool) (*InstallResult, error) {
	link, err := nexusDownloadLink(apiKey, domain, modID, fileID)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Format("20060102-150405")
	work := filepath.Join(tempDir(), fmt.Sprintf("nexus-%d-%d-%s", modID, fileID, ts))
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	archive := filepath.Join(work, "download.archive")
	resp, err := http.Get(link)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(archive)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return nil, err
	}
	f.Close()

	return installFromArchive(gameDir, archive, force)
}
