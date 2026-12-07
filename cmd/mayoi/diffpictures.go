package main

import (
	"strconv"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"mayoi/internal/vfs"
	"mayoi/locales"
)

// diffImageMode is how a diff shows the two versions of a picture: side
// by side, one over the other with a line between them that the pointer
// moves, or one fading over the other as far as the pointer is across.
type diffImageMode uint8

const (
	imageSides diffImageMode = iota
	imageSwipe
	imageOnion
)

// diffPicture is a version of a picture a diff shows, decoded: nil for a
// side that has no such file, and err what went wrong decoding one.
type diffPicture struct {
	bm   *ui.Bitmap
	w, h int
	err  string
}

// diffPictureLines is how many lines high the row of a file's pictures
// stands.
const diffPictureLines = 20

// readPictures decodes the versions of a picture a diff compares, from
// the text of each side, or, for a side read from the disk, from the
// file, whose line endings reading text changed.
func readPictures(old, new diffSide, oldDisk, newDisk string) [2]*diffPicture {
	var out [2]*diffPicture
	for i, s := range [2]diffSide{old, new} {
		if !s.ok {
			continue
		}
		data := []byte(s.text)
		if disk := [2]string{oldDisk, newDisk}[i]; disk != "" {
			b, err := vfs.ReadFile(disk)
			if err != nil {
				out[i] = &diffPicture{err: errorLine(err)}
				continue
			}
			data = b
		}
		bm, w, h, err := decodeImageData(data)
		if err != nil {
			out[i] = &diffPicture{err: errorLine(err)}
			continue
		}
		out[i] = &diffPicture{bm: bm, w: w, h: h}
	}
	return out
}

// hasPictures reports whether a file of the diff shows as pictures.
func (v *diffView) hasPictures() bool {
	for _, f := range v.files {
		if f.pictures[0] != nil || f.pictures[1] != nil {
			return true
		}
	}
	return false
}

// paintDiffPictures paints the versions of a picture in the row r of a
// diff, as its mode shows them, each with its size under it. Swiping and
// onion skin follow the pointer across the picture, (px, py) where over
// says it is.
func (a *app) paintDiffPictures(pt *ui.Painter, v *diffView, f *diffFile, r ui.Rect, px, py float32, over bool) {
	const pad, gap, captionH = 12, 16, 24
	area := ui.Rect{X: r.X + pad, Y: r.Y + pad, W: r.W - 2*pad, H: r.H - 2*pad - captionH}
	if area.W <= 0 || area.H <= 0 {
		return
	}
	pics := f.pictures
	size := func(pic *diffPicture) string { return locales.DiffImageSize(strconv.Itoa(pic.w), strconv.Itoa(pic.h)) }
	if v.imageMode == imageSides || pics[0] == nil || pics[1] == nil || pics[0].bm == nil || pics[1].bm == nil {
		half := (area.W - gap) / 2
		for side := range 2 {
			box := ui.Rect{X: area.X + float32(side)*(half+gap), Y: area.Y, W: half, H: area.H}
			pic := pics[side]
			switch {
			case pic == nil:
				a.pictureCaption(pt, box.X, box.X+box.W, box.Y+box.H/2, locales.DiffImageAbsent(), side)
			case pic.bm == nil:
				a.pictureCaption(pt, box.X, box.X+box.W, box.Y+box.H/2, pic.err, side)
			default:
				s := min(box.W/float32(pic.w), box.H/float32(pic.h), 1)
				at := a.paintDiffPicture(pt, pic, box, s, ui.Rect{}, 1)
				a.pictureCaption(pt, box.X, box.X+box.W, at.Y+at.H+6, size(pic), side)
			}
		}
		return
	}
	// One over the other, at one scale, so that what did not move stays
	// put between them.
	w, h := float32(max(pics[0].w, pics[1].w)), float32(max(pics[0].h, pics[1].h))
	s := min(area.W/w, area.H/h, 1)
	both := ui.Rect{X: area.X + (area.W-w*s)/2, Y: area.Y + (area.H-h*s)/2, W: w * s, H: h * s}
	if over && px >= both.X && px <= both.X+both.W && py >= r.Y && py <= r.Y+r.H {
		v.imageMix = (px - both.X) / both.W
	}
	mix := clamp(v.imageMix, 0, 1)
	if v.imageMode == imageSwipe {
		at := both.X + mix*both.W
		a.paintDiffPicture(pt, pics[0], area, s, ui.Rect{X: both.X, Y: both.Y, W: at - both.X, H: both.H}, 1)
		a.paintDiffPicture(pt, pics[1], area, s, ui.Rect{X: at, Y: both.Y, W: both.X + both.W - at, H: both.H}, 1)
		pt.Fill(ui.Rect{X: at - 1, Y: both.Y - 6, W: 2, H: both.H + 12}, a.pal.accent, 1)
	} else {
		a.paintDiffPicture(pt, pics[0], area, s, ui.Rect{}, 1)
		a.paintDiffPicture(pt, pics[1], area, s, ui.Rect{}, mix)
	}
	y := both.Y + both.H + 6
	a.pictureCaption(pt, both.X, both.X, y, size(pics[0]), 0)
	a.pictureCaption(pt, both.X+both.W, both.X+both.W, y, size(pics[1]), 1)
}

// paintDiffPicture paints a picture at scale s in the middle of box, on
// checks where it is clear, within clip unless it is empty, alpha of it
// showing, and returns where it stands.
func (a *app) paintDiffPicture(pt *ui.Painter, pic *diffPicture, box ui.Rect, s float32, clip ui.Rect, alpha float32) ui.Rect {
	w, h := float32(pic.w)*s, float32(pic.h)*s
	at := ui.Rect{X: box.X + (box.W-w)/2, Y: box.Y + (box.H-h)/2, W: w, H: h}
	if clip.W == 0 && clip.H == 0 {
		clip = at
	}
	// Not past the picture, whose checks reach past it by a tile.
	x0, y0 := max(clip.X, at.X), max(clip.Y, at.Y)
	clip = ui.Rect{X: x0, Y: y0, W: min(clip.X+clip.W, at.X+at.W) - x0, H: min(clip.Y+clip.H, at.Y+at.H) - y0}
	if clip.W <= 0 || clip.H <= 0 {
		return at
	}
	pt.Clip(clip, 0, func() {
		if alpha >= 1 {
			tile := checkers(a.pal.dark)
			for y := at.Y; y < at.Y+at.H; y += checkTile {
				for x := at.X; x < at.X+at.W; x += checkTile {
					pt.Image(tile, ui.Rect{X: x, Y: y, W: checkTile, H: checkTile}, ui.FillBox)
				}
			}
		}
		pt.ImageRegion(pic.bm, ui.Rect{}, at, ui.ImageOptions{Tint: style.RGBA(255, 255, 255, alpha)})
	})
	if alpha >= 1 {
		pt.Border(ui.Rect{X: at.X - 1, Y: at.Y - 1, W: at.W + 2, H: at.H + 2}, a.pal.border, 1, 0)
	}
	return at
}

// pictureCaption says what a side of a picture is at y, in the color of
// a side removed or added: centered between x0 and x1, or, where they
// are one, starting there for the old side and ending there for the new.
func (a *app) pictureCaption(pt *ui.Painter, x0, x1, y float32, s string, side int) {
	col := a.pal.removed
	if side == 1 {
		col = a.pal.added
	}
	w, _ := spanSize(ui.Span{Text: s, Style: style.FontSize(11.5)})
	x := x0 + (x1-x0-w)/2
	if x0 == x1 {
		x = x0
		if side == 1 {
			x = x1 - w
		}
	}
	uiText(pt, x, y, 18, s, 11.5, 400, col)
}
