package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ---------- nxm:// 链接 ----------
//
// 形如：
//
//	nxm://witcher3/mods/1234/files/5678?key=xxxx&expires=1735689600&user_id=99
//
// Nexus 网页上的「Mod Manager Download」按钮会签发这种短期链接。
//
// 为什么走这条路：API 的 download_link.json 对非会员返回 403（"this is for premium users only"），
// 但官方文档明确写了「非会员必须提供网站签发的 key 与过期时间，建议客户端从 nxm 链接里提取」，
// 也就是把 key/expires 原样带回同一个接口即可拿到 CDN 直链。Vortex / MO2 就是这么做的。
// 这是合规路径：不碰网页、不需要登录 Cookie、没有爬虫。

type NxmLink struct {
	Raw     string `json:"raw"`
	Game    string `json:"game"`
	ModID   int    `json:"modId"`
	FileID  int    `json:"fileId"`
	Key     string `json:"key"`
	Expires int64  `json:"expires"`
	UserID  string `json:"userId"`
}

func parseNxm(raw string) (*NxmLink, error) {
	raw = strings.Trim(strings.TrimSpace(raw), `"`)
	if !strings.HasPrefix(strings.ToLower(raw), "nxm://") {
		return nil, fmt.Errorf("不是 nxm:// 链接：%s", raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("nxm 链接无法解析：%v", err)
	}

	var segs []string
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	game := u.Host
	if game == "" && len(segs) > 0 && !strings.EqualFold(segs[0], "mods") {
		game = segs[0]
		segs = segs[1:]
	}
	if len(segs) >= 1 && strings.EqualFold(segs[0], "collections") {
		return nil, fmt.Errorf("暂不支持 Collections 链接，请在网页里逐个文件下载")
	}
	if len(segs) < 4 || !strings.EqualFold(segs[0], "mods") || !strings.EqualFold(segs[2], "files") {
		return nil, fmt.Errorf("nxm 链接不是「mod 文件」类型：%s", raw)
	}
	modID, err := strconv.Atoi(segs[1])
	if err != nil || modID <= 0 {
		return nil, fmt.Errorf("nxm 链接里的 mod ID 无效：%s", segs[1])
	}
	fileID, err := strconv.Atoi(segs[3])
	if err != nil || fileID <= 0 {
		return nil, fmt.Errorf("nxm 链接里的 file ID 无效：%s", segs[3])
	}

	q := u.Query()
	link := &NxmLink{
		Raw: raw, Game: strings.ToLower(game), ModID: modID, FileID: fileID,
		Key: q.Get("key"), UserID: q.Get("user_id"),
	}
	if v := q.Get("expires"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			link.Expires = n
		}
	}
	if link.Key == "" {
		return nil, fmt.Errorf("nxm 链接缺少 key —— 请点网页上的「Mod Manager Download」，而不是普通下载按钮")
	}
	if link.Expires > 0 && time.Now().Unix() > link.Expires {
		return nil, fmt.Errorf("nxm 链接已过期，请在 Nexus 页面重新点一次 Mod Manager Download")
	}
	return link, nil
}

// parseDownloadLinkResponse 兼容数组与对象两种返回。
// v1 文档说返回数组（首选镜像在第一个元素），旧代码只按对象解析会失败。
func parseDownloadLinkResponse(b []byte) (string, error) {
	var arr []struct {
		Name string `json:"name"`
		URI  string `json:"URI"`
	}
	if err := json.Unmarshal(b, &arr); err == nil {
		for _, it := range arr {
			if it.URI != "" {
				return it.URI, nil
			}
		}
	}
	var obj struct {
		URI string `json:"URI"`
	}
	if err := json.Unmarshal(b, &obj); err == nil && obj.URI != "" {
		return obj.URI, nil
	}
	return "", fmt.Errorf("Nexus 未返回下载链接")
}

// nexusDownloadLinkSigned 用 nxm 链接里的 key/expires 换 CDN 直链（非会员可用）。
func nexusDownloadLinkSigned(apiKey, domain string, modID, fileID int, key string, expires int64) (string, error) {
	q := url.Values{}
	q.Set("key", key)
	if expires > 0 {
		q.Set("expires", strconv.FormatInt(expires, 10))
	}
	u := fmt.Sprintf("%s/v1/games/%s/mods/%d/files/%d/download_link.json?%s",
		nexusBase, domain, modID, fileID, q.Encode())

	b, st, err := nexusDo(apiKey, "GET", u, nil)
	if err != nil {
		return "", err
	}
	if st == 403 {
		msg := strings.TrimSpace(string(b))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", fmt.Errorf("Nexus 拒绝了这次下载（403）：key 可能已失效或不属于该文件，请在页面重新点一次 Mod Manager Download。%s", msg)
	}
	if st != 200 {
		return "", nexusErr(st, b)
	}
	return parseDownloadLinkResponse(b)
}

// nxmDownloadInstall 用 nxm 链接下载 → 解压 → 安装到 Mods\。
func nxmDownloadInstall(gameDir, apiKey string, link *NxmLink, force bool) (*InstallResult, error) {
	domain := link.Game
	if domain == "" {
		domain = "witcher3"
	}
	uri, err := nexusDownloadLinkSigned(apiKey, domain, link.ModID, link.FileID, link.Key, link.Expires)
	if err != nil {
		return nil, err
	}
	ts := time.Now().Format("20060102-150405")
	work := filepath.Join(tempDir(), fmt.Sprintf("nxm-%d-%d-%s", link.ModID, link.FileID, ts))
	if err := os.MkdirAll(work, 0o755); err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)

	archive := filepath.Join(work, "download.archive")
	if err := downloadFile(uri, archive); err != nil {
		return nil, err
	}
	return installFromArchive(gameDir, archive, force)
}

// ---------- 运行期端口（供 nxm 转发找到正在跑的实例）----------

type runtimeInfo struct {
	Port    int   `json:"port"`
	PID     int   `json:"pid"`
	Started int64 `json:"started"`
}

func runtimePath() string { return filepath.Join(configDir(), "runtime.json") }

func writeRuntime(port int) {
	b, _ := json.Marshal(runtimeInfo{Port: port, PID: os.Getpid(), Started: time.Now().Unix()})
	_ = os.WriteFile(runtimePath(), b, 0o644)
}

func clearRuntime() { _ = os.Remove(runtimePath()) }

func readRuntimePort() int {
	b, err := os.ReadFile(runtimePath())
	if err != nil {
		return 0
	}
	var ri runtimeInfo
	if err := json.Unmarshal(b, &ri); err != nil {
		return 0
	}
	return ri.Port
}

// forwardNxm 把链接交给正在运行的实例。返回 true 表示「有实例接手」（成功或失败都算）。
func forwardNxm(port int, uri string) bool {
	if port <= 0 {
		return false
	}
	body, _ := json.Marshal(map[string]string{"uri": uri})
	client := &http.Client{Timeout: 30 * time.Minute}
	resp, err := client.Post(fmt.Sprintf("http://127.0.0.1:%d/api/nxm", port), "application/json", bytes.NewReader(body))
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		fmt.Println("已转交给运行中的 w3modmgr，但处理失败：", strings.TrimSpace(string(b)))
		return true
	}
	fmt.Println("已转交给运行中的 w3modmgr：", strings.TrimSpace(string(b)))
	return true
}

// waitPort 等本机端口开始监听。
func waitPort(port int, timeout time.Duration) bool {
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c, err := (&http.Client{Timeout: 500 * time.Millisecond}).Get("http://" + addr + "/api/state")
		if err == nil {
			c.Body.Close()
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

// ---------- Windows 协议注册 ----------
//
// 只写 HKCU\Software\Classes\nxm，不需要管理员权限。

const nxmKeyRoot = `HKCU\Software\Classes\nxm`

func regRun(args ...string) (string, error) {
	out, err := exec.Command("reg", args...).CombinedOutput()
	return string(out), err
}

// nxmHandlerCommand 读取当前 nxm:// 的处理命令；未注册返回空串。
func nxmHandlerCommand() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	out, err := regRun("query", nxmKeyRoot+`\shell\open\command`, "/ve")
	if err != nil {
		return ""
	}
	// 默认值名会随系统语言变化（(Default) / (默认)），只认 REG_SZ 之后的内容
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "REG_SZ"); i >= 0 {
			return strings.TrimSpace(line[i+len("REG_SZ"):])
		}
	}
	return ""
}

func isOurHandler(cmd string) bool {
	return cmd != "" && strings.Contains(strings.ToLower(cmd), "--nxm")
}

func selfExe() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	return p
}

// nxmRegister 把当前 exe 注册为 nxm:// 处理器。
func nxmRegister(exe string) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("目前只支持在 Windows 上注册 nxm:// 协议")
	}
	if exe == "" {
		return fmt.Errorf("无法获取当前程序路径")
	}
	steps := [][]string{
		{"add", nxmKeyRoot, "/ve", "/d", "URL:Nexus Mods Protocol", "/f"},
		{"add", nxmKeyRoot, "/v", "URL Protocol", "/d", "", "/f"},
		{"add", nxmKeyRoot + `\shell\open\command`, "/ve", "/d", fmt.Sprintf(`"%s" --nxm "%%1"`, exe), "/f"},
	}
	for _, s := range steps {
		if out, err := regRun(s...); err != nil {
			return fmt.Errorf("写入注册表失败：%v（%s）", err, strings.TrimSpace(out))
		}
	}
	return nil
}

// nxmRestore 恢复之前的处理器；没有就删掉注册项。
func nxmRestore(prev string) error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("目前只支持 Windows")
	}
	if prev != "" && !isOurHandler(prev) {
		if out, err := regRun("add", nxmKeyRoot+`\shell\open\command`, "/ve", "/d", prev, "/f"); err != nil {
			return fmt.Errorf("恢复原处理器失败：%v（%s）", err, strings.TrimSpace(out))
		}
		return nil
	}
	if out, err := regRun("delete", nxmKeyRoot, "/f"); err != nil {
		return fmt.Errorf("删除注册表项失败：%v（%s）", err, strings.TrimSpace(out))
	}
	return nil
}
