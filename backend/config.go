package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config 保存在 %APPDATA%\w3modmgr\config.json
type Config struct {
	GameDir     string `json:"gameDir"`
	NexusAPIKey string `json:"nexusApiKey"`
	NexusDomain string `json:"nexusDomain"`
	Port        int    `json:"port"`
	// NxmPrevCommand 记录注册 nxm:// 之前是谁在处理（通常是 Vortex），取消注册时还原。
	NxmPrevCommand string `json:"nxmPrevCommand,omitempty"`
}

func configDir() string {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.Getenv("APPDATA")
	}
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "w3modmgr")
}

func configPath() string { return filepath.Join(configDir(), "config.json") }

func loadConfig() *Config {
	cfg := &Config{Port: 8787, NexusDomain: "witcher3"}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, cfg)
	}
	if cfg.Port == 0 {
		cfg.Port = 8787
	}
	if cfg.NexusDomain == "" {
		cfg.NexusDomain = "witcher3"
	}
	return cfg
}

func saveConfig(cfg *Config) error {
	if err := os.MkdirAll(configDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), b, 0o644)
}

func backupsDir() string     { return filepath.Join(configDir(), "backups") }
func patchBackupDir() string { return filepath.Join(configDir(), "patch-backups") }
func tempDir() string        { return filepath.Join(configDir(), "tmp") }
func logPath() string        { return filepath.Join(configDir(), "w3modmgr.log") }

// ensureDirs 创建运行期需要的目录。
func ensureDirs() {
	for _, d := range []string{backupsDir(), patchBackupDir(), tempDir()} {
		_ = os.MkdirAll(d, 0o755)
	}
}
