package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// openWindow shows the page in a window of its own. Edge comes with Windows and can do that;
// without Edge or Chrome the page opens in the normal browser.
func openWindow(url string) error {
	args := []string{"--app=" + url, "--window-size=1280,840"}
	switch runtime.GOOS {
	case "windows":
		for _, dir := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
			for _, app := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
				if p := filepath.Join(dir, app); dir != "" && exists(p) {
					return exec.Command(p, args...).Start()
				}
			}
		}
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	}
	for _, app := range []string{"microsoft-edge", "google-chrome", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(app); err == nil {
			return exec.Command(p, args...).Start()
		}
	}
	return exec.Command("xdg-open", url).Start()
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
