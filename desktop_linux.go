package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func openURL(url string) {
	go func() {
		if e := exec.Command("xdg-open", url).Run(); e != nil {
			log.Print(e)
		}
	}()
}

func autostart(on bool) error {
	folder := filepath.Join(filepath.Dir(dir), "autostart")
	file := filepath.Join(folder, "walllive.desktop")
	if !on {
		e := os.Remove(file)
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	if e = os.MkdirAll(folder, 0700); e != nil {
		return e
	}
	return os.WriteFile(file, []byte(fmt.Sprintf("[Desktop Entry]\nType=Application\nName=WallLive\nExec=%q --background\n", strings.ReplaceAll(exe, "%", "%%"))), 0600)
}

func run(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	b, e := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("%s: %w %s", args[0], e, b)
	}
	return string(b), nil
}

func wallpaper(file string) error {
	d := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP"))
	uri := (&url.URL{Scheme: "file", Path: file}).String()
	switch {
	case strings.Contains(d, "kde"):
		b, _ := json.Marshal(uri)
		_, e := run("gdbus", "call", "--session", "--dest", "org.kde.plasmashell", "--object-path", "/PlasmaShell", "--method", "org.kde.PlasmaShell.evaluateScript", `desktops().forEach(function(d){d.wallpaperPlugin="org.kde.image";d.currentConfigGroup=["Wallpaper","org.kde.image","General"];d.writeConfig("Image",`+string(b)+`);});`)
		return e
	case strings.Contains(d, "gnome"), strings.Contains(d, "cinnamon"):
		schema := "org.gnome.desktop.background"
		if strings.Contains(d, "cinnamon") {
			schema = "org.cinnamon.desktop.background"
		}
		keys, e := run("gsettings", "list-keys", schema)
		if e != nil {
			return e
		}
		if _, e = run("gsettings", "set", schema, "picture-uri", uri); e == nil && strings.Contains(keys, "picture-uri-dark") {
			_, e = run("gsettings", "set", schema, "picture-uri-dark", uri)
		}
		return e
	case strings.Contains(d, "xfce"):
		keys, e := run("xfconf-query", "-c", "xfce4-desktop", "-l")
		if e != nil {
			return e
		}
		found := false
		for _, k := range strings.Fields(keys) {
			if strings.HasSuffix(k, "/last-image") {
				found = true
				if _, e = run("xfconf-query", "-c", "xfce4-desktop", "-p", k, "-s", file); e != nil {
					return e
				}
			}
		}
		if found {
			return nil
		}
	}
	return fmt.Errorf("Не удалось определить рабочий стол (%s). Нужен GNOME, Cinnamon, Plasma или Xfce", d)
}
