package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

func decode(data []byte) (img image.Image, err error) {
	defer func() {
		if recover() != nil {
			img = nil
			err = errors.New("Ошибка декодирования изображения")
		}
	}()
	c, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e == nil {
		if c.Width <= 0 || c.Height <= 0 || int64(c.Width)*int64(c.Height) > 40000000 {
			return nil, errors.New("Максимум 40 Мп")
		}
		img, _, err = image.Decode(bytes.NewReader(data))
		return
	}
	if len(data) > 4<<20 || !bytes.Contains(data, []byte("<svg")) {
		return nil, errors.New("Неподдерживаемое изображение или SVG больше 4 МиБ")
	}
	icon, e := oksvg.ReadIconStream(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	v := icon.ViewBox
	if !(v.W > 0 && v.H > 0) {
		return nil, errors.New("SVG без размеров")
	}
	scale := 3840 / max(v.W, v.H)
	w, h := max(1, int(v.W*scale)), max(1, int(v.H*scale))
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	icon.SetTarget(0, 0, float64(w), float64(h))
	icon.Draw(rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, out, out.Bounds())), 1)
	return out, nil
}

func readPicture(src io.Reader, name string, link string) (Picture, error) {
	return readWithProgress(src, name, link, nil)
}

type downloadReader struct {
	io.Reader
	done, total int64
	report      func(int64, int64)
}

func (r *downloadReader) Read(b []byte) (int, error) {
	n, e := r.Reader.Read(b)
	r.done += int64(n)
	r.report(r.done, r.total)
	return n, e
}

func readWithProgress(src io.Reader, name, link string, report func(int64, int64)) (Picture, error) {
	p := Picture{Name: filepath.Base(name)}
	if link != "" {
		u, e := url.Parse(link)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return p, errors.New("Нужна прямая HTTP(S)-ссылка")
		}
		res, e := (&http.Client{Timeout: 25 * time.Second}).Get(u.String())
		if e != nil {
			return p, e
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return p, errors.New(res.Status)
		}
		src = res.Body
		if report != nil {
			src = &downloadReader{res.Body, 0, res.ContentLength, report}
		}
		p.Name = filepath.Base(u.Path)
		if p.Name == "." || p.Name == "/" {
			p.Name = u.Host
		}
	}
	data, e := io.ReadAll(io.LimitReader(src, (32<<20)+1))
	if e != nil {
		return p, e
	}
	if len(data) > 32<<20 {
		return p, errors.New("Максимум 32 МиБ")
	}
	if report != nil {
		report(-1, 0)
	}
	img, e := decode(data)
	if e != nil {
		return p, e
	}
	p.ID = fmt.Sprintf("%x", sha256.Sum256(data))
	target := path(p.ID + ".png")
	f, e := os.CreateTemp(dir, "image-")
	if e != nil {
		return p, e
	}
	defer os.Remove(f.Name())
	e = png.Encode(f, img)
	closeErr := f.Close()
	if e != nil {
		return p, e
	}
	if closeErr != nil {
		return p, closeErr
	}
	return p, os.Rename(f.Name(), target)
}
