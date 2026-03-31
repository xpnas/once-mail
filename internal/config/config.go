package config

import (
	"encoding/json"
	"log"
	"os"
	"strings"
)

type Config struct {
	SMTPHost         string   `json:"smtpHost"`
	SMTPPort         int      `json:"smtpPort"`
	HTTPPort         int      `json:"httpPort"`
	Domain           string   `json:"domain"`
	PublicDir        string   `json:"publicDir"`
	KeywordBlackList []string `json:"keywordBlackList"`
	lowerBlackList   []string
}

var defaultConfig = Config{
	SMTPHost:         "0.0.0.0",
	SMTPPort:         25,
	HTTPPort:         3000,
	Domain:           "localhost",
	PublicDir:        "public",
	KeywordBlackList: []string{"admin", "postmaster", "system", "webmaster", "administrator", "hostmaster", "service", "server", "root"},
}

func (c *Config) initBlackList() {
	c.lowerBlackList = make([]string, len(c.KeywordBlackList))
	for i, kw := range c.KeywordBlackList {
		c.lowerBlackList[i] = strings.ToLower(kw)
	}
}

func Load(path string) Config {
	cfg := defaultConfig

	data, err := os.ReadFile(path)
	if err != nil {
		log.Printf("Config file not found (%s), using defaults", path)
		cfg.initBlackList()
		return cfg
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("Failed to parse config: %v, using defaults", err)
		cfg.initBlackList()
		return cfg
	}

	if mailinRaw, ok := raw["mailin"]; ok {
		var mailin struct {
			Host string `json:"host"`
			Port int    `json:"port"`
		}
		if err := json.Unmarshal(mailinRaw, &mailin); err == nil {
			if mailin.Host != "" {
				cfg.SMTPHost = mailin.Host
			}
			if mailin.Port > 0 {
				cfg.SMTPPort = mailin.Port
			}
		}
	}

	if hostRaw, ok := raw["host"]; ok {
		var host string
		if err := json.Unmarshal(hostRaw, &host); err == nil && host != "" {
			cfg.Domain = host
		}
	}

	if blRaw, ok := raw["keywordBlackList"]; ok {
		var bl []string
		if err := json.Unmarshal(blRaw, &bl); err == nil {
			cfg.KeywordBlackList = bl
		}
	}

	if v, ok := raw["smtpHost"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil && s != "" {
			cfg.SMTPHost = s
		}
	}
	if v, ok := raw["smtpPort"]; ok {
		var p int
		if json.Unmarshal(v, &p) == nil && p > 0 {
			cfg.SMTPPort = p
		}
	}
	if v, ok := raw["httpPort"]; ok {
		var p int
		if json.Unmarshal(v, &p) == nil && p > 0 {
			cfg.HTTPPort = p
		}
	}
	if v, ok := raw["domain"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil && s != "" {
			cfg.Domain = s
		}
	}
	if v, ok := raw["publicDir"]; ok {
		var s string
		if json.Unmarshal(v, &s) == nil && s != "" {
			cfg.PublicDir = s
		}
	}

	if v := os.Getenv("SMTP_HOST"); v != "" {
		cfg.SMTPHost = v
	}
	if v := os.Getenv("DOMAIN"); v != "" {
		cfg.Domain = v
	}
	if v := os.Getenv("PUBLIC_DIR"); v != "" {
		cfg.PublicDir = v
	}
	if v := os.Getenv("PORT"); v != "" {
		var p int
		if json.Unmarshal([]byte(v), &p) == nil && p > 0 {
			cfg.HTTPPort = p
		}
	}

	cfg.initBlackList()
	return cfg
}

// CheckBlackList returns true if the given id contains any blacklisted keyword.
func (c *Config) CheckBlackList(id string) bool {
	lower := strings.ToLower(id)
	for _, kw := range c.lowerBlackList {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}
