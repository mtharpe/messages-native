package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"

	"messages-native/internal/config"
	"messages-native/internal/ui"
)

const (
	benchmarkGeometryWait = 5 * time.Second
	benchmarkGeometryPoll = 25 * time.Millisecond
)

// benchmarkFirstRowGeometry writes only numeric bounds of the synthetic first
// row into the private click-debug file created by bench-memory.sh.
func benchmarkFirstRowGeometry(path string) ui.Option {
	return ui.WithBenchmarkFirstRow(func(row fyne.CanvasObject) {
		if !syntheticClickDebugName(filepath.Base(path)) || row == nil {
			return
		}
		appendPrivateClickTrace(path, "ui_hook_status=callback\n")
		go captureBenchmarkRow(path, row)
	})
}

func syntheticClickDebugName(name string) bool {
	if !strings.HasPrefix(name, "run") || !strings.HasSuffix(name, "-click-debug.txt") {
		return false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "run"), "-click-debug.txt"))
	return err == nil && n > 0
}

func captureBenchmarkRow(path string, row fyne.CanvasObject) {
	deadline := time.Now().Add(benchmarkGeometryWait)
	for time.Now().Before(deadline) {
		var bounds string
		fyne.DoAndWait(func() {
			app := fyne.CurrentApp()
			if app == nil || !row.Visible() {
				return
			}
			driver := app.Driver()
			canvas := driver.CanvasForObject(row)
			if canvas == nil {
				for _, window := range driver.AllWindows() {
					if window.Title() == config.WindowTitle {
						canvas = window.Canvas()
						break
					}
				}
			}
			if canvas == nil || canvas.Scale() <= 0 {
				return
			}
			pos, size := driver.AbsolutePositionForObject(row), row.Size()
			if size.Width <= 0 || size.Height <= 0 {
				return
			}
			bounds = fmt.Sprintf("ui_bounds_status=ready\nui_first_row_x=%.2f\nui_first_row_y=%.2f\nui_first_row_width=%.2f\nui_first_row_height=%.2f\nui_scale=%.2f\n",
				pos.X, pos.Y, size.Width, size.Height, canvas.Scale())
		})
		if bounds != "" {
			appendPrivateClickTrace(path, bounds)
			return
		}
		time.Sleep(benchmarkGeometryPoll)
	}
	appendPrivateClickTrace(path, "ui_bounds_status=unavailable\n")
}

func appendPrivateClickTrace(path, data string) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return
	}
	defer func() { _ = file.Close() }()
	_, _ = file.WriteString(data)
}
