package main

import (
	"context"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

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

func lockInstance(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }

// Desktop environments require a file URI. Use the original when possible.
// Alternate names so the shell notices a change even for two remote images.
func installPicture(pic Picture) error {
	if !pic.remote() {
		file := pic.file()
		if pic.Source == "" {
			return wallpaper(file)
		}
		switch strings.ToLower(filepath.Ext(file)) {
		case ".jpg", ".jpeg", ".png":
			if _, err := os.Stat(file); err != nil {
				return err
			}
			if e := wallpaper(file); e != nil {
				return e
			}
			for _, name := range []string{"current-a.png", "current-b.png"} {
				if file != path(name) {
					os.Remove(path(name))
				}
			}
			return nil
		}
	}
	img, err := pic.load(nil, 0, nil)
	if err != nil {
		return err
	}
	target, old := path("current-a.png"), path("current-b.png")
	if _, e := os.Stat(target); e == nil {
		target, old = old, target
	}
	f, err := os.CreateTemp(dir, "render-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), target); err != nil {
		return err
	}
	if err = wallpaper(target); err != nil {
		os.Remove(target)
		return err
	}
	os.Remove(old)
	return nil
}
