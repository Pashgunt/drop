package utils

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
)

func Notify(ctx context.Context, title, body string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "terminal-notifier", "-title", title, "-message", body)
	case "linux":
		cmd = exec.CommandContext(ctx, "notify-send", title, body)
	case "windows":
		cmd = exec.CommandContext(ctx, "powershell",
			"-NoProfile",
			"-WindowStyle", "Hidden",
			"-Command", windowsToastScript(title, body),
		)
	default:
		return
	}
	_ = cmd.Start()
}

func windowsToastScript(title, body string) string {
	return `Add-Type -AssemblyName System.Windows.Forms | Out-Null;` +
		`$n = New-Object System.Windows.Forms.NotifyIcon;` +
		`$n.Icon = [System.Drawing.SystemIcons]::Information;` +
		`$n.BalloonTipTitle = '` + psEscape(title) + `';` +
		`$n.BalloonTipText  = '` + psEscape(body) + `';` +
		`$n.Visible = $true;` +
		`$n.ShowBalloonTip(5000);` +
		`Start-Sleep -Seconds 5;` +
		`$n.Dispose();`
}

func psEscape(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
