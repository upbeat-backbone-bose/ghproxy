package proxy

import (
	"ghproxy/config"
	"testing"
)

func TestListCheckBypassed(t *testing.T) {
	both := &config.Config{Auth: config.AuthConfig{ForceAllowApi: true, ForceAllowApiPassList: true}}
	if !listCheckBypassed(both, "api") {
		t.Fatalf("api + 两个开关均开启时应绕过名单")
	}
	if listCheckBypassed(both, "raw") {
		t.Fatalf("非 api matcher 不应绕过名单")
	}

	onlyApi := &config.Config{Auth: config.AuthConfig{ForceAllowApi: true, ForceAllowApiPassList: false}}
	if listCheckBypassed(onlyApi, "api") {
		t.Fatalf("任一开关为 false 时不应绕过名单")
	}

	onlyPass := &config.Config{Auth: config.AuthConfig{ForceAllowApi: false, ForceAllowApiPassList: true}}
	if listCheckBypassed(onlyPass, "api") {
		t.Fatalf("任一开关为 false 时不应绕过名单")
	}

	none := &config.Config{}
	if listCheckBypassed(none, "api") {
		t.Fatalf("默认配置不应绕过名单")
	}
}
