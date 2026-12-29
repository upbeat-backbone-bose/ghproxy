package proxy

import (
	"net/url"
	"testing"
)

func TestUpstreamURLFromPath(t *testing.T) {
	u, err := upstreamURLFromPath("/github.com/u/r/raw/main/f", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://github.com/u/r/raw/main/f"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	u, err = upstreamURLFromPath("/api.github.com/repos/u/r/x", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://api.github.com/repos/u/r/x"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	u, err = upstreamURLFromPath("/github.com/u/r/releases/download/v1/a.zip", "a=1&b=2")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://github.com/u/r/releases/download/v1/a.zip?a=1&b=2"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	if _, err := upstreamURLFromPath("/evil.com/x", ""); err == nil {
		t.Fatalf("期望拒绝非白名单主机")
	}
	if _, err := upstreamURLFromPath("/@evil.com/x", ""); err == nil {
		t.Fatalf("期望拒绝带 userinfo 形式的主机段")
	}
	if _, err := upstreamURLFromPath("/github.com", ""); err == nil {
		t.Fatalf("期望拒绝缺少路径的 URL")
	}
}

func TestBlobUpstreamURL(t *testing.T) {
	u, err := blobUpstreamURL("blob", "victim", "/main/f", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://raw.githubusercontent.com/blob/victim/main/f"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	u, err = blobUpstreamURL("alice", "repo", "main/f", "x=1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://raw.githubusercontent.com/alice/repo/main/f?x=1"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	if _, err := blobUpstreamURL("", "repo", "main/f", ""); err == nil {
		t.Fatalf("期望拒绝空 user")
	}
	if _, err := blobUpstreamURL("alice", "", "main/f", ""); err == nil {
		t.Fatalf("期望拒绝空 repo")
	}
}

func TestAllowedUpstreamRedirect(t *testing.T) {
	base, _ := url.Parse("https://github.com/a/b")

	u, err := allowedUpstreamRedirect(base, "/foo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, want := u.String(), "https://github.com/foo"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	if _, err := allowedUpstreamRedirect(base, "https://codeload.github.com/x"); err != nil {
		t.Fatalf("期望允许 codeload.github.com: %v", err)
	}

	if _, err := allowedUpstreamRedirect(base, "http://codeload.github.com/x"); err == nil {
		t.Fatalf("期望拒绝 http scheme")
	}
	if _, err := allowedUpstreamRedirect(base, "https://evil.com/x"); err == nil {
		t.Fatalf("期望拒绝 evil.com")
	}
	if _, err := allowedUpstreamRedirect(base, "https://codeload.github.com:8443/x"); err == nil {
		t.Fatalf("期望拒绝非 443 端口")
	}
	if _, err := allowedUpstreamRedirect(base, "//evil.com/x"); err == nil {
		t.Fatalf("期望拒绝协议相对 URL 指向 evil.com")
	}
}
