package main

import (
	"os"

	"github.com/season-studio/net-proxy/cmd"
	"github.com/season-studio/net-proxy/common/alog"
)

// 主入口
func main() {
	defer alog.Sync()
	alog.SetLevel("info")
	if err := cmd.RootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
