//go:build windows

package service

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows/registry"
)

const scheduleToastAppID = "LSDB.Server.Schedules"

// The script is constant; all display content arrives as UTF-8 XML on stdin.
const scheduleToastScript = `
$ErrorActionPreference = 'Stop'
[Console]::InputEncoding = New-Object System.Text.UTF8Encoding
if ([System.Diagnostics.Process]::GetCurrentProcess().SessionId -eq 0) {
  throw 'System notifications require a logged-in Windows desktop session.'
}
$null = [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime]
$null = [Windows.UI.Notifications.ToastNotification, Windows.UI.Notifications, ContentType = WindowsRuntime]
$null = [Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime]
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml([Console]::In.ReadToEnd())
$notifier = [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('LSDB.Server.Schedules')
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
$notifier.Show($toast)
`

type windowsScheduleNotifier struct {
	registration sync.Once
	registerErr  error
	register     func() error
	run          func(context.Context, string) error
}

func newScheduleNotifier() ScheduleNotifier {
	return &windowsScheduleNotifier{register: registerScheduleToastIdentity, run: runScheduleToast}
}

func (n *windowsScheduleNotifier) Notify(ctx context.Context, notification ScheduleNotification) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n.registration.Do(func() { n.registerErr = n.register() })
	if n.registerErr != nil {
		return n.registerErr
	}
	return n.run(ctx, scheduleToastXML(notification))
}

func registerScheduleToastIdentity() error {
	// Register only this application's current-user identity. No elevation,
	// Start Menu shortcut, desktop controller, or activation callback is needed.
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\`+scheduleToastAppID, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("register LSDB notification identity: %w", err)
	}
	defer key.Close()
	if err := key.SetStringValue("DisplayName", "LSDB Server"); err != nil {
		return fmt.Errorf("register LSDB notification name: %w", err)
	}
	if err := key.SetDWordValue("ShowInSettings", 1); err != nil {
		return fmt.Errorf("register LSDB notification settings: %w", err)
	}
	return nil
}

func runScheduleToast(ctx context.Context, payload string) error {
	cmd := scheduleToastCommand(ctx, payload)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("send Windows toast: %w: %s", err, notificationText(string(output), 400))
	}
	return nil
}

func scheduleToastCommand(ctx context.Context, payload string) *exec.Cmd {
	// Use the system copy, not an executable found in the command's working directory.
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powershell, "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encodedPowerShellCommand(scheduleToastScript))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	cmd.Stdin = strings.NewReader(payload)
	return cmd
}

func encodedPowerShellCommand(script string) string {
	units := utf16.Encode([]rune(script))
	data := make([]byte, 2*len(units))
	for i, unit := range units {
		binary.LittleEndian.PutUint16(data[i*2:], unit)
	}
	return base64.StdEncoding.EncodeToString(data)
}
