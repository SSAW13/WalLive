package main

import (
	"fmt"
	"golang.org/x/image/bmp"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"image/png"
	"os"
	"unsafe"
)

func autostart(on bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	if !on {
		e = k.DeleteValue("WallLive")
		if e == registry.ErrNotExist {
			return nil
		}
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	return k.SetStringValue("WallLive", fmt.Sprintf(`"%s" --background`, exe))
}

func wallpaper(file string) error {
	// SPI_SETDESKWALLPAPER accepts a bitmap on all supported Windows versions.
	src, e := os.Open(file)
	if e != nil {
		return e
	}
	img, e := png.Decode(src)
	src.Close()
	if e != nil {
		return e
	}
	file = path("desktop.bmp")
	out, e := os.Create(file + ".tmp")
	if e != nil {
		return e
	}
	defer os.Remove(file + ".tmp")
	e = bmp.Encode(out, img)
	closeErr := out.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if e = os.Rename(file+".tmp", file); e != nil {
		return e
	}
	p, e := windows.UTF16PtrFromString(file)
	if e != nil {
		return e
	}
	ok, _, err := windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW").Call(20, 0, uintptr(unsafe.Pointer(p)), 3)
	if ok == 0 {
		return err
	}
	return nil
}

func lockInstance(f *os.File) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}
