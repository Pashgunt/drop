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
		if _, err := exec.LookPath("terminal-notifier"); err == nil {
			cmd = exec.CommandContext(ctx, "terminal-notifier", "-title", title, "-message", body)
		} else {
			// Fallback: AppleScript is shipped with macOS.
			script := `display notification "` + asEscape(body) + `" with title "` + asEscape(title) + `"`
			cmd = exec.CommandContext(ctx, "osascript", "-e", script)
		}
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

func asEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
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
