package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStartScripts(t *testing.T) {
	for _, service := range services {
		file := "../../app/" + service + "/start.sh"
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("bash", "-n", file).CombinedOutput(); err != nil {
			t.Fatal(file, err, string(out))
		}
		script := string(data)
		if strings.Contains(script, "nohup") || strings.Contains(script, " -f ") {
			t.Error(file, "obsolete invocation")
		}
		if service == "gateway" || service == "review" {
			if !strings.Contains(script, "exec ./"+service) {
				t.Error(file, "missing exec")
			}
			continue
		}
		for _, want := range []string{"set -euo pipefail", "TERM INT", "wait -n", `wait "$api_pid"`, "rpc_pids"} {
			if !strings.Contains(script, want) {
				t.Errorf("%s missing %s", file, want)
			}
		}
	}
}

// 用真实子进程记录退出顺序。容器使用支持 wait -n 的 Bash 4.3+。
func TestContainerShutdown(t *testing.T) {
	for _, event := range []string{"TERM", "INT", "rpc exit", "api exit"} {
		t.Run(event, func(t *testing.T) {
			dir := t.TempDir()
			script, err := filepath.Abs("../../app/userauth/start.sh")
			if err != nil {
				t.Fatal(err)
			}
			const child = `#!/bin/bash
name=${0##*/}
trap 'echo "$name" >> stopped; exit 0' TERM
echo "$$" > "$name.pid"
while [[ ! -f "$name.exit" ]]; do sleep 0.02; done
exit 0
`
			for _, name := range []string{"accountCenter", "user-auth"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(child), 0755); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "bash", script)
			cmd.Dir = dir
			cmd.Stderr = os.Stderr
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			for _, name := range []string{"accountCenter", "user-auth"} {
				for {
					if _, err := os.Stat(filepath.Join(dir, name+".pid")); err == nil {
						break
					}
					if ctx.Err() != nil {
						t.Fatal("child failed to start")
					}
					time.Sleep(10 * time.Millisecond)
				}
			}
			want := "user-auth\naccountCenter\n"
			switch event {
			case "TERM":
				err = cmd.Process.Signal(syscall.SIGTERM)
			case "INT":
				err = cmd.Process.Signal(syscall.SIGINT)
			case "rpc exit":
				err = os.WriteFile(filepath.Join(dir, "accountCenter.exit"), nil, 0600)
				want = "user-auth\n"
			case "api exit":
				err = os.WriteFile(filepath.Join(dir, "user-auth.exit"), nil, 0600)
				want = "accountCenter\n"
			}
			if err != nil {
				t.Fatal(err)
			}
			err = cmd.Wait()
			if ctx.Err() != nil || (err != nil) != strings.HasSuffix(event, "exit") {
				t.Fatal(event, err, ctx.Err())
			}
			data, err := os.ReadFile(filepath.Join(dir, "stopped"))
			if err != nil || string(data) != want {
				t.Fatalf("got %q, want %q, err=%v", data, want, err)
			}
		})
	}
}
