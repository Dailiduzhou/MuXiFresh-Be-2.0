// 从仓库根目录运行。自动模式读取 git diff --name-only -z 的输出，手动模式接受服务列表。
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
)

var services = []string{"form", "gateway", "intro", "review", "schedule", "task", "test", "user", "userauth"}

func main() {
	manual := flag.String("services", "", "all 或逗号分隔的服务名")
	flag.Parse()
	selected, err := selectServices(*manual, os.Stdin)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(selected); err != nil {
		log.Fatal(err)
	}
}

func selectServices(manual string, diff io.Reader) ([]string, error) {
	if manual == "all" {
		return services, nil
	}
	selected := map[string]bool{}
	if manual != "" {
		for _, name := range strings.Split(manual, ",") {
			name = strings.TrimSpace(name)
			if !slices.Contains(services, name) {
				return nil, fmt.Errorf("未知服务 %q", name)
			}
			selected[name] = true
		}
	} else {
		raw, err := io.ReadAll(diff)
		if err != nil {
			return nil, err
		}
		changed := map[string]bool{}
		for _, file := range strings.Split(string(raw), "\x00") {
			switch file {
			case "go.mod", "go.sum", ".github/workflows/deploy.yaml", "deploy/script/select-services.go":
				return services, nil
			}
			if strings.HasPrefix(file, "common/") {
				return services, nil
			}
			if rest, ok := strings.CutPrefix(file, "app/"); ok {
				// Dockerfile、启动脚本等非 Go 文件也要触发所属服务。
				name, _, _ := strings.Cut(rest, "/")
				selected[name] = true
				changed[path.Dir(file)] = true
			}
		}
		if len(changed) > 0 {
			if err := addDependents(changed, selected); err != nil {
				return nil, err
			}
		}
	}

	result := []string{}
	for _, name := range services {
		if selected[name] {
			result = append(result, name)
		}
	}
	return result, nil
}

// .Deps 包含传递依赖。一次列出 app 下所有包，按导入路径精确匹配变更目录。
// 依赖解析失败时让 job 失败，避免把漏部署的提交标记为成功基线。
func addDependents(changed, selected map[string]bool) error {
	cmd := exec.Command("go", "list", "-f", `{{.Module.Path}} {{.ImportPath}} {{join .Deps " "}}`, "./app/...")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Fields(line)
		prefix := fields[0] + "/"
		service, _, _ := strings.Cut(strings.TrimPrefix(fields[1], prefix+"app/"), "/")
		for _, dep := range fields[2:] {
			if dir, ok := strings.CutPrefix(dep, prefix); ok && changed[dir] {
				selected[service] = true
				break
			}
		}
	}
	return nil
}
