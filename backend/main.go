package main

import (
	"flag"
	"fmt"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

func openBrowser(url string) {
	time.Sleep(400 * time.Millisecond)
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}

func main() {
	port := flag.Int("port", 0, "HTTP 端口（默认读配置，初始 8787）")
	open := flag.Bool("open", true, "启动后自动打开浏览器")
	game := flag.String("game", "", "指定游戏目录")
	nxmURI := flag.String("nxm", "", "处理 nxm:// 链接（浏览器通过协议调用时传入）")
	flag.Parse()

	cfg := loadConfig()
	if *port > 0 {
		cfg.Port = *port
	}
	if *game != "" {
		cfg.GameDir = *game
	}

	// 被浏览器当作 nxm:// 处理器拉起来时：优先把链接转交给已经在跑的实例，
	// 否则本实例启动后自己处理。
	pendingNxm := ""
	if *nxmURI != "" {
		if forwardNxm(readRuntimePort(), *nxmURI) || forwardNxm(cfg.Port, *nxmURI) {
			return
		}
		pendingNxm = *nxmURI
	}

	_ = saveConfig(cfg)

	app := NewApp(cfg)
	srv := &http.Server{
		Addr:              fmt.Sprintf("127.0.0.1:%d", cfg.Port),
		Handler:           app.Routes(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	url := fmt.Sprintf("http://127.0.0.1:%d/", cfg.Port)
	fmt.Println("==============================================")
	fmt.Println(" w3modmgr - 巫师3 模组管理器")
	fmt.Println(" 界面地址:", url)
	fmt.Println(" 配置文件:", configPath())
	if cfg.GameDir != "" {
		fmt.Println(" 游戏目录:", cfg.GameDir)
	} else {
		fmt.Println(" 游戏目录: 未设置（打开界面后扫描/选择）")
	}
	fmt.Println("==============================================")

	writeRuntime(cfg.Port)
	defer clearRuntime()

	if pendingNxm != "" {
		go func() {
			if waitPort(cfg.Port, 15*time.Second) {
				forwardNxm(cfg.Port, pendingNxm)
			} else {
				fmt.Println("服务未能在 15 秒内启动，无法处理 nxm 链接")
			}
		}()
	}

	if *open {
		go openBrowser(url)
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Println("启动失败:", err)
	}
}
