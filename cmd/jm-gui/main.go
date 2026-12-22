// jm-gui is the desktop app for jm: contexts, workspaces and sessions of
// this machine and of remote hosts, with the sessions' terminals inside.
package main

import (
	"context"
	"embed"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	loginShellPath()
	app, err := NewApp("")
	if err != nil {
		fmt.Fprintln(os.Stderr, "jm-gui:", err)
		os.Exit(1)
	}
	err = wails.Run(&options.App{
		Title:     "jm",
		Width:     1360,
		Height:    860,
		MinWidth:  900,
		MinHeight: 560,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 24, G: 26, B: 31, A: 1},
		OnStartup:        func(ctx context.Context) { app.startup(ctx) },
		OnShutdown:       func(ctx context.Context) { app.shutdown() },
		Bind:             []any{app},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarDefault(),
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "jm-gui:", err)
		os.Exit(1)
	}
}
