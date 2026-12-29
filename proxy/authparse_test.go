package proxy

import (
	"strings"
	"testing"
)

func TestParseBearerWWWAuthenticateHeader(t *testing.T) {
	tests := []struct {
		name    string
		header  string
		wantErr bool
		realm   string
		service string
		scope   string
	}{
		{
			name:    "标准带引号",
			header:  `Bearer realm="https://auth.docker.io/token",service="registry.docker.io",scope="repository:library/alpine:pull"`,
			realm:   "https://auth.docker.io/token",
			service: "registry.docker.io",
			scope:   "repository:library/alpine:pull",
		},
		{
			name:    "非 Bearer 方案",
			header:  `Basic realm="x"`,
			wantErr: true,
		},
		{
			name:    "空字符串",
			header:  "",
			wantErr: true,
		},
		{
			name:    "缺少参数部分",
			header:  "Bearer",
			wantErr: true,
		},
		{
			name:    "跳过畸形参数项",
			header:  `Bearer realm="x",badpair,service=s`,
			realm:   "x",
			service: "s",
		},
		{
			name:   "未加引号的值原样保留",
			header: `Bearer realm=https://a/t`,
			realm:  "https://a/t",
		},
		{
			name:   "大小写不敏感",
			header: `bearer realm="x"`,
			realm:  "x",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseBearerWWWAuthenticateHeader(tt.header)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("期望错误, 实际得到 %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseBearerWWWAuthenticateHeader: %v", err)
			}
			if got.Realm != tt.realm {
				t.Fatalf("Realm = %q, 期望 %q", got.Realm, tt.realm)
			}
			if got.Service != tt.service {
				t.Fatalf("Service = %q, 期望 %q", got.Service, tt.service)
			}
			if got.Scope != tt.scope {
				t.Fatalf("Scope = %q, 期望 %q", got.Scope, tt.scope)
			}
		})
	}
}

func TestParseBearerWWWAuthenticateHeader_ErrorMessageMentionsValue(t *testing.T) {
	_, err := parseBearerWWWAuthenticateHeader("Basic realm=\"x\"")
	if err == nil {
		t.Fatal("期望错误")
	}
	if !strings.Contains(err.Error(), "Basic") {
		t.Fatalf("错误信息应包含原始 header: %v", err)
	}
}
