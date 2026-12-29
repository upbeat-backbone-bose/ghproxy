package proxy

import (
	"ghproxy/config"
	"net/url"
	"testing"
)

func TestRegistryTargetAllowlist(t *testing.T) {
	cfg := &config.Config{
		Docker: config.DockerConfig{
			Target:            "ghcr",
			AllowedRegistries: []string{"registry.local:5000"},
		},
	}

	for _, host := range []string{"evil.com", "127.0.0.1:8443", "127.0.0.1", "", "a..b", "evil.com/x", "evil.com:bad"} {
		if registryTargetAllowed(cfg, host) {
			t.Errorf("registryTargetAllowed(%q) = true, 期望 false", host)
		}
	}
	for _, host := range []string{"docker.io", "registry-1.docker.io", "ghcr.io", "registry.local:5000"} {
		if !registryTargetAllowed(cfg, host) {
			t.Errorf("registryTargetAllowed(%q) = false, 期望 true", host)
		}
	}

	custom := &config.Config{Docker: config.DockerConfig{Target: "registry.example.com"}}
	if !registryTargetAllowed(custom, "registry.example.com") {
		t.Errorf("host 形态的 docker.target 应被允许")
	}
	if registryTargetAllowed(custom, "evil.com") {
		t.Errorf("未配置的 host 不应被允许")
	}
}

func TestDockerRedirectAllowlist(t *testing.T) {
	cfg := &config.Config{
		Docker: config.DockerConfig{
			Target:            "dockerhub",
			AllowedRegistries: []string{"registry.local:5000"},
		},
	}
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://production.cloudfront.docker.com/x", true},
		{"http://production.cloudfront.docker.com/x", false},
		{"https://evil.com/x", false},
		{"https://production.cloudfront.docker.com:8443/x", false},
		{"https://registry.local:5000/x", true},
		{"https://registry-1.docker.io/x", true},
		{"https://pkg-containers.githubusercontent.com/x", true},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := dockerRedirectAllowed(cfg, u); got != tc.want {
			t.Errorf("dockerRedirectAllowed(%q) = %v, 期望 %v", tc.raw, got, tc.want)
		}
	}
}

func TestDockerAuthRealmAllowlist(t *testing.T) {
	cfg := &config.Config{
		Docker: config.DockerConfig{
			Target:            "dockerhub",
			AllowedRegistries: []string{"registry.local:5000"},
		},
	}
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://auth.docker.io/token", true},
		{"https://ghcr.io/token", true},
		{"http://auth.docker.io/token", false},
		{"https://evil.com/token", false},
		{"https://registry.local:5000/token", true},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.raw, err)
		}
		if got := dockerAuthRealmAllowed(cfg, u); got != tc.want {
			t.Errorf("dockerAuthRealmAllowed(%q) = %v, 期望 %v", tc.raw, got, tc.want)
		}
	}
}

func TestDockerTokenCacheKey(t *testing.T) {
	img := &imageInfo{Image: "library/alpine"}
	k1 := dockerTokenCacheKey("registry-1.docker.io", img)
	k2 := dockerTokenCacheKey("ghcr.io", img)
	if k1 == k2 {
		t.Fatalf("同 image 不同 target 的缓存键不应相同: %q", k1)
	}
	if k1 != dockerTokenCacheKey("Registry-1.Docker.IO", img) {
		t.Fatalf("target 比较应大小写不敏感")
	}
}
