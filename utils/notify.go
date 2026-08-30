package utils

import (
	"os/exec"
	"runtime"
)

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
