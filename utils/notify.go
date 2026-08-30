package utils

import (
	"os/exec"
	"runtime"
)

// Notify пытается послать системную нотификацию. Silent no-op если
// нужный CLI-утилиты нет (terminal-notifier на mac, notify-send на linux).
func Notify(title, body string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("terminal-notifier", "-title", title, "-message", body)
	case "linux":
		cmd = exec.Command("notify-send", title, body)
	default:
		return
	}
	_ = cmd.Start()
}
