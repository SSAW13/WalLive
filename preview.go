package main

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"image"
	"math"
	"sync/atomic"
)

type tileImage struct {
	index      int
	generation atomic.Uint64
	widget.BaseWidget
	img            *canvas.Image
	panel          *panel
	pic            Picture
	loading        bool
	source, target string
}

func newTileImage() *tileImage {
	v := &tileImage{img: canvas.NewImageFromImage(nil)}
	v.ExtendBaseWidget(v)
	v.img.FillMode = canvas.ImageFillCover
	v.img.CornerRadius = 12
	v.img.SetMinSize(fyne.NewSize(184, 96))
	return v
}
func (v *tileImage) CreateRenderer() fyne.WidgetRenderer { return widget.NewSimpleRenderer(v.img) }
func paint(img *canvas.Image, thumb image.Image) {
	img.Resource = nil
	img.Image = thumb
	if thumb == nil {
		img.Resource = theme.MediaPhotoIcon()
	}
	img.Refresh()
}

var previewJobs = make(chan struct{}, 2)

func (v *tileImage) bind(p *panel, index int, pic Picture) {
	p.trackCell(index, v)
	v.panel = p
	if v.pic.ID == pic.ID {
		return
	}
	v.generation.Add(1)
	v.pic = pic
	thumb := thumbnails.get(pic.ID)
	paint(v.img, thumb)
	if thumb == nil && !v.loading {
		v.request()
	}
}
func (v *tileImage) request() {
	pic := v.pic
	gen := v.generation.Load()
	v.loading = true
	go func() {
		previewJobs <- struct{}{}
		img := thumbnails.get(pic.ID)
		if img == nil && v.generation.Load() == gen {
			img, _ = pic.load(nil, thumbEdge, nil)
			if img != nil {
				thumbnails.put(pic.ID, img)
			}
		}
		<-previewJobs
		fyne.Do(func() {
			v.loading = false
			if gen == v.generation.Load() {
				paint(v.img, img)
			} else if v.pic.ID != "" && thumbnails.get(v.pic.ID) == nil {
				v.request()
			}
		})
	}()
}

func (p *panel) showCurrent(pic Picture) {
	if p.shown == pic.ID {
		return
	}
	p.shown = pic.ID
	if pic.ID == "" {
		p.preview.Image = nil
		p.preview.Resource = fyne.NewStaticResource("landscape.svg", []byte(landscape))
		p.preview.Refresh()
		return
	}
	paint(p.preview, thumbnails.get(pic.ID))
	go func() {
		previewJobs <- struct{}{}
		img, err := pic.load(nil, 960, nil)
		<-previewJobs
		if err == nil {
			fyne.Do(func() {
				if p.shown == pic.ID {
					paint(p.preview, img)
				}
			})
		}
	}()
}

func (v *tileImage) Dragged(e *fyne.DragEvent) {
	p := v.panel
	if p == nil {
		return
	}
	if v.source == "" {
		v.source = v.pic.ID
	}
	origin := fyne.CurrentApp().Driver().AbsolutePositionForObject(p.grid)
	x, y := e.AbsolutePosition.X-origin.X, e.AbsolutePosition.Y-origin.Y
	size := p.grid.Size()
	if x < 0 || y < 0 || x >= size.Width || y >= size.Height {
		v.target = ""
		return
	}
	pad := p.grid.Theme().Size(theme.SizeNamePadding)
	step := p.tileSize
	if y < 14 {
		p.grid.ScrollToOffset(max(0, p.grid.GetScrollOffset()-14))
	} else if y > size.Height-14 {
		p.grid.ScrollToOffset(p.grid.GetScrollOffset() + 14)
	}
	columns := p.grid.ColumnCount()
	pos := int((y+p.grid.GetScrollOffset())/(step.Height+pad))*columns + min(columns-1, int(x/(step.Width+pad)))
	pics := p.gallery().Pictures
	if len(pics) == 0 {
		return
	}
	pos = min(pos, len(pics)-1)
	if v.target != pics[pos].ID {
		v.target = pics[pos].ID
		p.status.SetText(fmt.Sprintf("Переместить на место %d · %s", pos+1, pics[pos].Name))
		p.grid.Select(pos)
	}
}
func (v *tileImage) DragEnd() {
	p := v.panel
	if p == nil {
		return
	}
	p.grid.UnselectAll()
	p.status.SetText(p.data.Message)
	if v.target != "" && v.target != v.source {
		p.editAlbum("move", v.source, v.target)
	}
	v.source = ""
	v.target = ""
}

// Fyne caches discarded renderers. Detach their pixel buffers as soon as the
// grid recycles a position instead of waiting for the renderer cache to expire.
func (v *tileImage) release() {
	v.generation.Add(1)
	v.pic = Picture{}
	v.img.Image = nil
}
func (p *panel) trackCell(index int, v *tileImage) {
	if p.cells[v.index] == v {
		delete(p.cells, v.index)
	}
	if old := p.cells[index]; old != nil && old != v {
		old.release()
	}
	v.index = index
	p.cells[index] = v
	cols := p.grid.ColumnCount()
	height := p.tileSize.Height + p.grid.Theme().Size(theme.SizeNamePadding)
	first := int(p.grid.GetScrollOffset() / height)
	last := first + int(math.Ceil(float64(p.grid.Size().Height/height))) + 2
	for i, cell := range p.cells {
		if i/cols < first-1 || i/cols > last {
			cell.release()
			delete(p.cells, i)
		}
	}
}
