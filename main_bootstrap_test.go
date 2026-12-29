package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// isolateFlags 把全局 flag 状态切换到独立的 FlagSet。
// readFlag / bootstrap 会往 flag.CommandLine 注册 flag 并覆盖 flag.Usage，
// 在测试里直接调用会污染 testing 包的 flag（重复注册会 panic），
// 因此这里用独立的 FlagSet 并在测试结束后还原。
func isolateFlags(t *testing.T, args []string) {
	t.Helper()
	oldCommandLine := flag.CommandLine
	oldUsage := flag.Usage
	oldArgs := os.Args

	flag.CommandLine = flag.NewFlagSet("ghproxy-test", flag.ContinueOnError)
	flag.Usage = func() {}
	os.Args = args

	t.Cleanup(func() {
		flag.CommandLine = oldCommandLine
		flag.Usage = oldUsage
		os.Args = oldArgs
	})
}

// captureStderr 临时把 stderr 重定向到临时文件，避免刷屏。
func captureStderr(t *testing.T) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatalf("创建临时文件: %v", err)
	}
	old := os.Stderr
	os.Stderr = f
	t.Cleanup(func() {
		os.Stderr = old
		f.Close()
	})
}

func TestReadFlag_RegistersFlags(t *testing.T) {
	isolateFlags(t, []string{"ghproxy"})

	readFlag()

	for _, name := range []string{"c", "cfg", "v", "h"} {
		if flag.CommandLine.Lookup(name) == nil {
			t.Fatalf("flag %q 未注册", name)
		}
	}
	if got := flag.CommandLine.Lookup("v").DefValue; got != "false" {
		t.Fatalf("-v 默认值 = %q, 期望 %q", got, "false")
	}
	if got := flag.CommandLine.Lookup("h").DefValue; got != "false" {
		t.Fatalf("-h 默认值 = %q, 期望 %q", got, "false")
	}
}

func TestReadFlag_UsageAcceptsKnownFlags(t *testing.T) {
	isolateFlags(t, []string{"ghproxy", "-c"})
	captureStderr(t)

	readFlag()

	// readFlag 覆盖了 flag.Usage；传入已注册的 flag 时不应触发 os.Exit(2)。
	flag.Usage()
}

func TestBootstrap(t *testing.T) {
	cases := []struct {
		name        string
		debug       bool
		docker      bool
		wantRunMode string
		wantVersion string
	}{
		{name: "release", debug: false, docker: false, wantRunMode: "release"},
		{name: "dev", debug: true, docker: true, wantRunMode: "dev", wantVersion: "Dev"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "config.toml")
			logPath := filepath.Join(dir, "bootstrap.log")
			content := fmt.Sprintf("[server]\nport = 9091\ndebug = %t\n\n[log]\nlevel = \"error\"\nlogFilePath = %q\n\n[docker]\nenabled = %t\n",
				tc.debug, logPath, tc.docker)
			if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
				t.Fatalf("写入配置文件: %v", err)
			}

			isolateFlags(t, []string{"ghproxy", "-c", cfgPath})

			oldCfgfile, oldCfg, oldLogger, oldHTTPClient := cfgfile, cfg, logger, httpClient
			oldRunMode, oldVersion, oldWcache := runMode, version, wcache
			oldShowVersion, oldShowHelp := showVersion, showHelp
			defer func() {
				if logger != nil && logger != oldLogger {
					logger.Close()
				}
				if wcache != nil && wcache != oldWcache {
					wcache.StopCleanup()
				}
				cfgfile, cfg, logger, httpClient = oldCfgfile, oldCfg, oldLogger, oldHTTPClient
				runMode, version, wcache = oldRunMode, oldVersion, oldWcache
				showVersion, showHelp = oldShowVersion, oldShowHelp
			}()

			cfgfile = cfgPath
			showVersion = false
			showHelp = false

			bootstrap()

			if cfg == nil {
				t.Fatal("bootstrap 后 cfg 应非 nil")
			}
			if cfg.Server.Port != 9091 {
				t.Fatalf("Server.Port = %d, 期望 9091", cfg.Server.Port)
			}
			if runMode != tc.wantRunMode {
				t.Fatalf("runMode = %q, 期望 %q", runMode, tc.wantRunMode)
			}
			if tc.wantVersion != "" && version != tc.wantVersion {
				t.Fatalf("version = %q, 期望 %q", version, tc.wantVersion)
			}
			if httpClient == nil {
				t.Fatal("bootstrap 后 httpClient 应非 nil")
			}
			if tc.docker {
				if wcache == nil {
					t.Fatal("启用 docker 时 bootstrap 应初始化 wcache")
				}
			}
		})
	}
}
