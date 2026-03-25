package main

import (
	"encoding/json"
	"fmt"
	"os"
)

type Config struct {
	Telegram struct {
		APIID   int    `json:"api_id"`
		APIHash string `json:"api_hash"`
		Phone   string `json:"phone"`
		Session string `json:"session"`
	} `json:"telegram"`
	Chatwoot struct {
		URL           string `json:"url"`
		AccessToken   string `json:"access_token"`
		AccountID     string `json:"account_id"`
		InboxID       string `json:"inbox_id"`
		HostHeader    string `json:"host_header"`
		SkipTLSVerify bool   `json:"skip_tls_verify"`
	} `json:"chatwoot"`
	Ngrok struct {
		Authtoken string `json:"authtoken"`
	} `json:"ngrok"`
	Port   string `json:"port"`
	DBPath string `json:"db_path"`
}

func loadConfig(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("open config %s: %w", path, err)
	}
	defer f.Close()

	var cfg Config
	if err := json.NewDecoder(f).Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	if cfg.Telegram.Session == "" {
		cfg.Telegram.Session = "session.json"
	}
	if cfg.Port == "" {
		cfg.Port = "8000"
	}
	if cfg.DBPath == "" {
		cfg.DBPath = "bridge.db"
	}

	return cfg, nil
}
