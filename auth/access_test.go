package auth

import (
	"fmt"
	"ghproxy/config"
	"os"
	"path/filepath"
	"testing"
)

func writeListFile(t *testing.T, key string, entries []string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, key+".json")
	items := ""
	for i, e := range entries {
		if i > 0 {
			items += ","
		}
		items += fmt.Sprintf("%q", e)
	}
	body := fmt.Sprintf(`{"%s":[%s]}`, key, items)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write list file: %v", err)
	}
	return path
}

func TestBlacklistNormalization(t *testing.T) {
	path := writeListFile(t, "blacklist", []string{"alice/repo"})
	cfg := &config.Config{Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: path}}
	if err := InitBlacklist(cfg); err != nil {
		t.Fatalf("InitBlacklist: %v", err)
	}
	if !CheckBlacklist("Alice", "Repo") {
		t.Fatalf("大小写不敏感匹配失败")
	}
	if !CheckBlacklist("alice", "repo.git") {
		t.Fatalf(".git 后缀匹配失败")
	}
	if CheckBlacklist("alice", "other") {
		t.Fatalf("不应匹配未列入的仓库")
	}
}

func TestWhitelistNormalizationAndEmptyRepo(t *testing.T) {
	path := writeListFile(t, "whitelist", []string{"alice/repo1"})
	cfg := &config.Config{Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: path}}
	if err := InitWhitelist(cfg); err != nil {
		t.Fatalf("InitWhitelist: %v", err)
	}
	if !CheckWhitelist("Alice", "REPO1") {
		t.Fatalf("大小写不敏感匹配失败")
	}
	if CheckWhitelist("alice", "") {
		t.Fatalf("repo 为空时不应因存在任意 repo 条目而放行")
	}
	if CheckWhitelist("alice", "other") {
		t.Fatalf("不应匹配未列入的仓库")
	}
}
