//go:build !darwin

package main

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// pickFolders lets the user choose a folder; Wails offers no way to choose
// several at once here.
func pickFolders(ctx context.Context, title string) ([]string, error) {
	dir, err := runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{Title: title})
	if err != nil || dir == "" {
		return nil, err
	}
	return []string{dir}, nil
}
