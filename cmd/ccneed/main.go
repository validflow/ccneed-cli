// Command ccneed 连接云端 CCNeed 能力；不会在本地运行 Agent loop。
package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/validflow/ccneed-cli/internal/cli"
	"github.com/validflow/ccneed-cli/internal/credential"
	"github.com/validflow/ccneed-cli/internal/update"
	"github.com/validflow/ccneed-cli/internal/version"
)

const productionOrigin = "https://ccneed.ai"

var buildVersion = "dev"
var buildCommit = "unknown"
var buildPackage = ""

// main 将唯一进程退出点与可测试的命令层分开。
func main() { os.Exit(run()) }

// run 建立本地取消上下文、构建身份及非敏感更新缓存。
//
// Returns:
//
//	命令层给出的进程退出码。
func run() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	options := cli.Options{Version: version.Info{Version: buildVersion, Commit: buildCommit}, Stdout: os.Stdout, Stderr: os.Stderr}
	options.Credentials = credential.New(credential.NewSystem(), time.Now)
	if os.Getenv("CCNEED_NO_UPDATE_CHECK") == "" {
		if directory, err := os.UserCacheDir(); err == nil {
			var fallback update.Source = update.NewGitHubSource(nil)
			if buildPackage != "" {
				fallback = update.NewNPMSource(buildPackage, nil)
			}
			source := update.NewFallbackSource(update.NewClubSource(nil), fallback)
			checker := update.New(source, update.NewFileCache(filepath.Join(directory, "ccneed", "update-state.json")), time.Now)
			options.CheckUpdate = checker.Check
			options.OnRelease = func(origin, latest, minimum string) {
				if origin == productionOrigin {
					checker.RecordRelease(buildVersion, latest, minimum)
				}
			}
		}
	}
	return cli.Run(ctx, os.Args[1:], options)
}
