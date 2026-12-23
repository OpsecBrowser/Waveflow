package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func hidden(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

// openBrowser opens WaveFlow in its own app window (Edge or Chrome app
// mode, no tabs or address bar). Falls back to the default browser.
func openBrowser(url string) {
	prof := filepath.Join(os.Getenv("LOCALAPPDATA"), "UploadPlanner", "window")
	args := []string{"--app=" + url, "--user-data-dir=" + prof, "--window-size=1240,860", "--no-first-run", "--no-default-browser-check", "--autoplay-policy=no-user-gesture-required"}
	pf, pf86, la := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")
	cands := []string{
		filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(pf, `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
		filepath.Join(la, `Google\Chrome\Application\chrome.exe`),
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			if exec.Command(c, args...).Start() == nil {
				return
			}
		}
	}
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

const toastPS = `
$t=$env:UP_TITLE;$m=$env:UP_MSG;$id='WaveFlow.App'
$k="HKCU:\Software\Classes\AppUserModelId\$id"
if(!(Test-Path $k)){New-Item -Path $k -Force | Out-Null}
New-ItemProperty -Path $k -Name DisplayName -Value 'WaveFlow' -PropertyType String -Force | Out-Null
if($env:UP_ICON){New-ItemProperty -Path $k -Name IconUri -Value $env:UP_ICON -PropertyType String -Force | Out-Null}
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$x = New-Object Windows.Data.Xml.Dom.XmlDocument
$x.LoadXml('<toast scenario="reminder"><visual><binding template="ToastGeneric"><text></text><text></text></binding></visual><actions><action content="OK" arguments="ok" activationType="system"/></actions><audio src="ms-winsoundevent:Notification.Reminder"/></toast>')
$n = $x.GetElementsByTagName('text')
$n.Item(0).AppendChild($x.CreateTextNode($t)) | Out-Null
$n.Item(1).AppendChild($x.CreateTextNode($m)) | Out-Null
$toast = [Windows.UI.Notifications.ToastNotification]::new($x)
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($id).Show($toast)
`

// openURL opens a link from a note in the user's default browser.
func openURL(u string) {
	hidden(exec.Command("rundll32", "url.dll,FileProtocolHandler", u)).Start()
}

func desktopNotify(title, msg string) {
	c := hidden(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", toastPS))
	c.Env = append(os.Environ(), "UP_TITLE="+title, "UP_MSG="+msg, "UP_ICON="+toastIcon())
	c.Run()
}

func startupFile() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Startup`, "UploadPlanner.vbs")
}

func autostartSupported() bool { return os.Getenv("APPDATA") != "" }

func autostartOn() bool {
	_, err := os.Stat(startupFile())
	return err == nil
}

func setAutostart(on bool) error {
	if !on {
		err := os.Remove(startupFile())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	p := strings.ReplaceAll(exePath, `"`, `""`)
	vbs := "CreateObject(\"WScript.Shell\").Run \"\"\"" + p + "\"\" -no-browser\", 0, False\r\n"
	return os.WriteFile(startupFile(), []byte(vbs), 0644)
}

func shortcutPaths() []string {
	var out []string
	if h, err := os.UserHomeDir(); err == nil {
		out = append(out, filepath.Join(h, "Desktop", "WaveFlow.lnk"))
	}
	if a := os.Getenv("APPDATA"); a != "" {
		out = append(out, filepath.Join(a, "Microsoft", "Windows", "Start Menu", "Programs", "WaveFlow.lnk"))
	}
	return out
}

func shortcutsOn() bool {
	for _, p := range shortcutPaths() {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return len(shortcutPaths()) > 0
}

// makeShortcuts adds WaveFlow to the desktop and the Start menu (pointing at this exe).
func makeShortcuts() error {
	ps := `$w=New-Object -ComObject WScript.Shell
$d=[Environment]::GetFolderPath('Desktop')
$s=Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
foreach($o in @((Join-Path $d 'Upload Planner.lnk'),(Join-Path $s 'Upload Planner.lnk'),(Join-Path $d 'EveryWave.lnk'),(Join-Path $s 'EveryWave.lnk'))){if(Test-Path $o){Remove-Item $o -Force}}
foreach($p in @((Join-Path $d 'WaveFlow.lnk'),(Join-Path $s 'WaveFlow.lnk'))){
 $l=$w.CreateShortcut($p);$l.TargetPath=$env:UP_EXE;$l.WorkingDirectory=$env:UP_DIR;$l.IconLocation=$env:UP_EXE+',0';$l.Description='WaveFlow';$l.Save()}`
	c := hidden(exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", ps))
	c.Env = append(os.Environ(), "UP_EXE="+exePath, "UP_DIR="+filepath.Dir(exePath))
	return c.Run()
}

func openPath(p string) { exec.Command("explorer", p).Start() }

// toastIcon writes the app icon once so Windows can show it on notifications next to the name "WaveFlow".
func toastIcon() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	p := filepath.Join(dir, "WaveFlow", "icon.png")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	b, err := webFS.ReadFile("web/icon-192.png")
	if err != nil {
		return ""
	}
	os.MkdirAll(filepath.Dir(p), 0755)
	if os.WriteFile(p, b, 0644) != nil {
		return ""
	}
	return p
}

func runSetup(p string) error { return exec.Command(p, "/S").Start() }
