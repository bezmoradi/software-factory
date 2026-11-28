package session

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bezmoradi/software-factory/internal/core/shared"
)

const (
	ScreenshotsFolder    = "screenshots"
	ScreenshotsVariable  = "SF_SCREENSHOTS"
	MaxScreenshot        = 10 << 20
	MaxScreenshotSide    = 8192
	MaxScreenshotsShown  = 50
	maxScreenshotDecoded = 256 << 20
	maxScreenshotPNG     = 24 << 20
)

var (
	ErrScreenshotTooBig = errors.New("screenshot too big")
	screenshotName      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,119}\.(?i:png|jpe?g|gif)$`)
)

type ScreenshotFile struct {
	Name string
	Size int64
	At   time.Time
}

type ScreenshotFiles interface {
	List(box, sid string) ([]ScreenshotFile, error)
	Read(box, sid, name string, limit int64) ([]byte, error)
	Drop(box, sid string) error
	Make(box, sid string) error
	Entries(box string) ([]string, error)
}

type Screenshot struct {
	Name   string
	Width  int
	Height int
	PNG    []byte
}

type screenshotBook struct {
	files    ScreenshotFiles
	logger   shared.Logger
	decoding sync.Mutex
}

func ScreenshotName(name string) bool {
	return screenshotName.MatchString(name)
}

func ScreenshotFolder(workspace, sid string) string {
	if workspace == "" || !sidPattern.MatchString(sid) {
		return ""
	}
	return path.Join(workspace, ScreenshotsFolder, sid) + "/"
}

func (r *Registry) UseScreenshots(files ScreenshotFiles, logger shared.Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shots.files = files
	r.shots.logger = logger
}

func (r *Registry) shotFiles() (ScreenshotFiles, shared.Logger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shots.files, r.shots.logger
}

func (r *Registry) makeScreenshots(docs, box string) {
	files, logger := r.shotFiles()
	if files == nil || !sidPattern.MatchString(docs) || !ValidBox(box) {
		return
	}
	if err := files.Make(box, docs); err != nil && logger != nil {
		logger.Warn("screenshots", "event", "folder-not-made", "docs", docs)
	}
}

func removeScreenshots(files ScreenshotFiles, logger shared.Logger, box, docs string) bool {
	err := files.Drop(box, docs)
	if err != nil && logger != nil {
		logger.Warn("screenshots", "event", "not-removed", "docs", docs)
	}
	return err == nil
}

func (r *Registry) boxOf(sid string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a := r.admitted[sid]; a != nil && ValidBox(a.Box) {
		return a.Box
	}
	return ""
}

func (r *Registry) hasFolder(docs string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for sid, a := range r.admitted {
		if a.docsFolder(sid) == docs {
			return true
		}
	}
	return false
}

func (d *Dispatcher) hasFolder(docs string) bool {
	d.mu.Lock()
	for _, r := range d.runs {
		if r.docsID() == docs {
			d.mu.Unlock()
			return true
		}
	}
	d.mu.Unlock()
	return d.hasRun(docs) || d.reg.hasFolder(docs)
}

func (d *Dispatcher) DropStrayScreenshots(ctx context.Context, files ScreenshotFiles) int {
	_, logger := d.reg.shotFiles()
	if files == nil {
		return 0
	}
	d.mu.Lock()
	boxes := map[string]bool{}
	for _, r := range d.runs {
		if r.box != "" {
			boxes[r.box] = true
		}
	}
	d.mu.Unlock()
	dropped, failed := 0, 0
	for box := range boxes {
		if ctx.Err() != nil {
			break
		}
		names, err := files.Entries(box)
		if err != nil {
			continue
		}
		for _, name := range names {
			if ctx.Err() != nil {
				if logger != nil {
					shared.For(ctx, logger).Warn("screenshots", "event", "sweep-stopped")
				}
				break
			}
			switch {
			case !sidPattern.MatchString(name):
				if files.Drop(box, name) == nil {
					dropped++
				} else {
					failed++
				}
			case !d.hasFolder(name) && removeScreenshots(files, logger, box, name):
				dropped++
			}
		}
	}
	if failed > 0 && logger != nil {
		shared.For(ctx, logger).Warn("screenshots", "event", "strays-not-removed", "entries", failed)
	}
	return dropped
}

func (r *Registry) screenshotFiles(sid string) (ScreenshotFiles, string, string, error) {
	if !sidPattern.MatchString(sid) {
		return nil, "", "", invalid("sid", "The engine knows no session by that id. Reload the page and pick the session again.")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shots.files == nil {
		return nil, "", "", conflict("no screenshots", "This engine has no workspace folder, so it shows no screenshots.")
	}
	a := r.admitted[sid]
	if a == nil {
		return nil, "", "", notFound("session", "Only a session this engine started shows screenshots.")
	}
	if !ValidBox(a.Box) {
		return nil, "", "", oldLayout()
	}
	return r.shots.files, a.Box, a.docsFolder(sid), nil
}

func (a *Admission) docsFolder(sid string) string {
	if sidPattern.MatchString(a.Docs) {
		return a.Docs
	}
	return sid
}

func (r *Registry) Screenshots(sid string) ([]ScreenshotFile, error) {
	files, box, folder, err := r.screenshotFiles(sid)
	if err != nil {
		return nil, err
	}
	list, err := files.List(box, folder)
	if err != nil {
		return []ScreenshotFile{}, nil
	}
	out := make([]ScreenshotFile, 0, len(list))
	for _, f := range list {
		if ScreenshotName(f.Name) && f.Size >= 0 {
			out = append(out, f)
		}
	}
	slices.SortFunc(out, func(a, b ScreenshotFile) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	if len(out) > MaxScreenshotsShown {
		out = out[:MaxScreenshotsShown]
	}
	return out, nil
}

func (r *Registry) Screenshot(sid, name string) (Screenshot, error) {
	files, box, folder, err := r.screenshotFiles(sid)
	if err != nil {
		return Screenshot{}, err
	}
	if !ScreenshotName(name) {
		return Screenshot{}, invalid("name", "A screenshot is a .png, .jpg, .jpeg or .gif file directly in the session's screenshots folder.")
	}
	if !r.shots.decoding.TryLock() {
		return Screenshot{}, limited("busy", "Another screenshot is being read. Try again in a moment.")
	}
	defer r.shots.decoding.Unlock()
	data, err := files.Read(box, folder, name, MaxScreenshot)
	if errors.Is(err, ErrScreenshotTooBig) {
		return Screenshot{}, invalid("too big", "A screenshot may be at most 10 MiB.")
	}
	if err != nil {
		return Screenshot{}, notFound("screenshot", "That screenshot isn't in the session's screenshots folder.")
	}
	if len(data) > MaxScreenshot {
		return Screenshot{}, invalid("too big", "A screenshot may be at most 10 MiB.")
	}
	w, h, out, bad := reencoded(data)
	if bad != nil {
		return Screenshot{}, bad
	}
	return Screenshot{Name: name, Width: w, Height: h, PNG: out}, nil
}

func (r *Registry) dropScreenshots(box, docs string) {
	files, logger := r.shots.files, r.shots.logger
	if files == nil || !sidPattern.MatchString(docs) || !ValidBox(box) {
		return
	}
	go func() { _ = removeScreenshots(files, logger, box, docs) }()
}

func screenshotKind(data []byte) string {
	for _, kind := range []string{"image/png", "image/jpeg", "image/gif"} {
		if imageMatches(kind, data) {
			return kind
		}
	}
	return ""
}

func notImage() *Error {
	return invalid("not image", "That file isn't a PNG, JPEG or GIF image the engine can read.")
}

func decodedBytes(kind string, cfg image.Config) int64 {
	per := int64(4)
	switch {
	case kind == "image/jpeg":
		per = 16
	case kind == "image/png" && (cfg.ColorModel == color.RGBA64Model || cfg.ColorModel == color.NRGBA64Model || cfg.ColorModel == color.Gray16Model):
		per = 8
	}
	return int64(cfg.Width) * int64(cfg.Height) * per
}

func reencoded(data []byte) (int, int, []byte, *Error) {
	kind := screenshotKind(data)
	var cfg image.Config
	var err error
	switch kind {
	case "image/png":
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case "image/gif":
		cfg, err = gif.DecodeConfig(bytes.NewReader(data))
	default:
		return 0, 0, nil, notImage()
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, nil, notImage()
	}
	if cfg.Width > MaxScreenshotSide || cfg.Height > MaxScreenshotSide {
		return 0, 0, nil, invalid("too large", "A screenshot may be at most 8,192 pixels wide and 8,192 pixels high.")
	}
	if decodedBytes(kind, cfg) > maxScreenshotDecoded {
		return 0, 0, nil, invalid("too large", "That screenshot would take more than 256 MiB to decode. Save a smaller one, or save it as a PNG with 8 bits per channel.")
	}
	var img image.Image
	switch kind {
	case "image/png":
		img, err = png.Decode(bytes.NewReader(data))
	case "image/jpeg":
		img, err = jpeg.Decode(bytes.NewReader(data))
	case "image/gif":
		img, err = gif.Decode(bytes.NewReader(data))
	}
	if err != nil || img == nil {
		return 0, 0, nil, notImage()
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > cfg.Width || b.Dy() > cfg.Height {
		return 0, 0, nil, notImage()
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.DefaultCompression}).Encode(&out, img); err != nil {
		return 0, 0, nil, notImage()
	}
	if out.Len() > maxScreenshotPNG {
		return 0, 0, nil, invalid("too large", "That screenshot is more than 24 MiB as a PNG. Save a smaller one.")
	}
	return b.Dx(), b.Dy(), out.Bytes(), nil
}
