package system

import (
	"context"
	"fmt"
	"html"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"
)

// The title and message reach PowerShell through the environment: titles come
// from web sites, and as part of the script a $(...) in one would be run.
const (
	toastText = `$template = '<toast><visual><binding template="ToastGeneric"><text>' + $env:ANPAN_TITLE + '</text><text>' + $env:ANPAN_MESSAGE + '</text></binding></visual></toast>'
`
	toastShow = `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($template)
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier("anpan").Show($toast)
`
)

var pendingNotifications sync.WaitGroup

// WaitNotifications blocks until notifications already sent have been handed to the OS (5s max each).
func WaitNotifications() {
	pendingNotifications.Wait()
}

// SendNotification sends a non-blocking desktop notification.
func SendNotification(title, message string) {
	pendingNotifications.Add(1)
	go func() {
		defer pendingNotifications.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		switch runtime.GOOS {
		case "linux":
			if bin, err := exec.LookPath("notify-send"); err == nil {
				args := []string{"-a", "anpan", "-i", "anpan", title, message}
				_ = exec.CommandContext(ctx, bin, args...).Run()
			}

		case "darwin":
			script := fmt.Sprintf(`display notification %q with title %q sound name "default"`, message, title)
			_ = exec.CommandContext(ctx, "osascript", "-e", script).Run()

		case "windows":
			cmd := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", toastText+toastShow)
			cmd.Env = append(os.Environ(), "ANPAN_TITLE="+html.EscapeString(title), "ANPAN_MESSAGE="+html.EscapeString(message))
			_ = cmd.Run()
		}
	}()
}
