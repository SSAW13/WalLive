package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func decode(data []byte) (img image.Image, err error) {
	return decodeAt(data, 3840)
}
func decodeAt(data []byte, edge int) (img image.Image, err error) {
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
	if edge == 0 {
		edge = 3840
	}
	scale := float64(edge) / max(v.W, v.H)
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

// Only one full-resolution decoder may hold a source frame at a time.
var decodeMu sync.Mutex

const thumbEdge = 320

func readWithProgress(src io.Reader, name, link string, report func(int64, int64)) (Picture, error) {
	source := name
	if link != "" {
		source = link
	} else {
		abs, e := filepath.Abs(name)
		if e != nil {
			return Picture{}, e
		}
		source = abs
	}
	p := Picture{Name: filepath.Base(name), Source: source, ID: fmt.Sprintf("%x", sha256.Sum256([]byte(source)))}
	if link != "" {
		u, e := url.Parse(link)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return Picture{}, errors.New("Нужна прямая HTTP(S)-ссылка")
		}
		p.Name = filepath.Base(u.Path)
		if p.Name == "." || p.Name == "/" {
			p.Name = u.Host
		}
	}
	if thumbnails.get(p.ID) == nil {
		img, e := p.load(src, thumbEdge, report)
		if e != nil {
			return Picture{}, e
		}
		thumbnails.put(p.ID, img)
	}
	return p, nil
}

func (p Picture) remote() bool {
	return strings.HasPrefix(p.Source, "https://") || strings.HasPrefix(p.Source, "http://")
}
func (p Picture) file() string {
	if p.Source == "" {
		return path(p.ID + ".png")
	}
	return p.Source
}
func (p Picture) load(src io.Reader, edge int, report func(int64, int64)) (image.Image, error) {
	if src == nil {
		if p.remote() {
			res, e := (&http.Client{Timeout: 25 * time.Second}).Get(p.Source)
			if e != nil {
				return nil, errors.New("Не удалось загрузить " + p.Name)
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return nil, errors.New(res.Status)
			}
			src = res.Body
			if report != nil {
				src = &downloadReader{res.Body, 0, res.ContentLength, report}
			}
		} else {
			f, e := os.Open(p.file())
			if e != nil {
				return nil, e
			}
			defer f.Close()
			src = f
		}
	}
	decodeMu.Lock()
	defer decodeMu.Unlock()
	data, e := io.ReadAll(io.LimitReader(src, (32<<20)+1))
	if e != nil {
		return nil, e
	}
	if len(data) > 32<<20 {
		return nil, errors.New("Максимум 32 МиБ")
	}
	if report != nil {
		report(-1, 0)
	}
	img, e := decodeAt(data, edge)
	if e != nil || edge == 0 {
		return img, e
	}
	return reduced(img, edge), nil
}
func reduced(img image.Image, edge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	size := max(w, h)
	if size <= edge {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, w*edge/size), max(1, h*edge/size)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// Bounded FIFO. Canvas widgets never receive the original image.
type thumbnailCache struct {
	sync.Mutex
	items map[string]image.Image
	keys  []string
}

var thumbnails = thumbnailCache{items: make(map[string]image.Image)}

func (c *thumbnailCache) get(id string) image.Image {
	c.Lock()
	defer c.Unlock()
	return c.items[id]
}
func (c *thumbnailCache) put(id string, img image.Image) {
	c.Lock()
	defer c.Unlock()
	if c.items[id] == nil {
		if len(c.keys) >= 48 {
			delete(c.items, c.keys[0])
			c.keys = c.keys[1:]
		}
		c.keys = append(c.keys, id)
	}
	c.items[id] = img
}
