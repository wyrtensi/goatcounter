package handlers

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/pkg/log"
	"zgo.at/guru"
	"zgo.at/zcache/v2"
	"zgo.at/zdb"
	"zgo.at/zhttp"
	"zgo.at/zstd/zfilepath"
	"zgo.at/zstd/zfs"
	"zgo.at/zstd/ztime"
	"zgo.at/ztpl/tplfunc"
)

type vcounter struct{ files fs.FS }

func (h vcounter) mount(r chi.Router) {
	// This relies on e.g. Varnish for more extended caching.
	c := r.With(middleware.Compress(2))

	c.Get("/counter/*", zhttp.Wrap(h.counter))
}

var (
	loadVCFilesOnce                          sync.Once
	html, htmlNoBranding, svg, svgNoBranding string
	pngImg                                   image.Image
	pngImgTotal                              image.Image
	fontFace                                 font.Face
	fontColor                                *image.Uniform
)

func loadVCFiles(fsys fs.FS) {
	html = string(zfs.MustReadFile(fsys, "vcounter/vcounter.html"))
	svg = string(zfs.MustReadFile(fsys, "vcounter/vcounter.svg"))

	htmlNoBranding = strings.NewReplacer(
		`<br><span id="gcvc-by">stats by GoatCounter</span>`, "",
		"76px", "56px").Replace(html)
	svgNoBranding = strings.NewReplacer(
		`<text id="gcvc-by" x="50%%" y="70">stats by GoatCounter</text>`, "",
		`height="80" viewBox="0 0 200 80"`, `height="60" viewBox="0 0 200 60"`,
		`height="78"`, `height="58"`).Replace(svg)

	// Image
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		panic(err)
	}
	fontFace, err = opentype.NewFace(f, &opentype.FaceOptions{
		Size:    22,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		panic(err)
	}
	fontColor = image.NewUniform(color.RGBA{R: 0x9a, G: 0x15, B: 0xa4, A: 255})

	pngImg, _, err = image.Decode(bytes.NewReader(zfs.MustReadFile(fsys, "vcounter/vcounter.png")))
	if err != nil {
		panic(err)
	}

	pngImgTotal, _, err = image.Decode(bytes.NewReader(zfs.MustReadFile(fsys, "vcounter/vcounter-total.png")))
	if err != nil {
		panic(err)
	}
}

type vcache struct {
	out      []byte
	ct       string
	notfound bool

	// TODO: GetStale() gets stale entries (we want this), and GetWithExpired()
	// also gets the expiration date (we want this too), but there is no way to
	// have both.
	//
	// I think we want GetWithExpired() to just return stale content, too?
	// Anyway, for now waste a bit of memory.
	created time.Time
	expires time.Time
}

var (
	vcounterTTL         = 4 * time.Hour
	vcounterNotFoundTTL = 5 * time.Minute
	vcounterCache       = zcache.New[string, vcache](vcounterTTL, 15*time.Minute)
	vcounterUpdate      = zcache.New[string, struct{}](zcache.NoExpiration, zcache.NoExpiration)
	vcounterUpdateMu    sync.Mutex
)

func (h vcounter) get(ctx context.Context, path, ext string, q url.Values, total bool) (bool, []byte, string, error) {
	var (
		site       = Site(ctx)
		noBranding = q.Get("no_branding") != ""
		style      = q.Get("style")
	)
	if strings.ContainsAny(style, "<>") {
		return false, nil, "", guru.New(400, "style parameter cannot contain '<' or '>'")
	}

	var (
		rng      ztime.Range
		err      error
		startArg = q.Get("start")
	)
	if startArg != "" {
		switch startArg {
		case "week":
			rng.Start = ztime.Now(ctx).Add(-7 * 24 * time.Hour)
		case "month":
			rng.Start = ztime.Now(ctx).Add(-30 * 24 * time.Hour)
		case "year":
			rng.Start = ztime.Now(ctx).Add(-365 * 24 * time.Hour)
		default:
			rng.Start, err = time.Parse("2006-01-02", startArg)
		}
		if err != nil {
			return false, nil, "", guru.WithCode(400, err)
		}
	}
	if s := q.Get("end"); s != "" {
		rng.End, err = time.Parse("2006-01-02", s)
		if err != nil {
			return false, nil, "", guru.WithCode(400, err)
		}
		rng.End = rng.End.Add(24*time.Hour - time.Second)
	}

	var hl goatcounter.HitList
	if total {
		err = hl.SiteTotalUTC(ctx, rng)
	} else {
		err = hl.PathCount(ctx, path, rng)
	}
	if err != nil && !zdb.ErrNoRows(err) {
		return false, nil, "", err
	}
	var notfound bool
	if zdb.ErrNoRows(err) {
		notfound = true
	}

	count := tplfunc.Number(hl.Count, site.UserDefaults.NumberFormat)
	switch ext {
	default:
		return false, nil, "", guru.Errorf(400, "unknown extension: %q", ext)
	case "json":
		return notfound, []byte(`{"count_unique":"` + count + `", "count":"` + count + `"}`), "application/json", nil
	case "html":
		s := html
		if noBranding {
			s = htmlNoBranding
		}
		if total {
			s = strings.Replace(s, "page", "site", 1)
		}
		return notfound, fmt.Appendf(nil, s, style, count), "text/html;charset=utf-8", nil
	case "svg":
		s := svg
		if noBranding {
			s = svgNoBranding
		}
		if total {
			s = strings.Replace(s, "page", "site", 1)
		}
		return notfound, fmt.Appendf(nil, s, style, count), "image/svg+xml", nil
	case "png":
		src := pngImg
		if total {
			src = pngImgTotal
		}

		bounds := src.Bounds()
		if noBranding {
			bounds.Max.Y = 60
		}
		img := image.NewRGBA(bounds)
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				img.Set(x, y, src.At(x, y))
			}
		}
		if noBranding { // Copy bottom border.
			for y := 58; y <= 59; y++ {
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					img.Set(x, y, src.At(x, y+20))
				}
			}
		}

		// Draw to temporary image first, so we know the size of the result.
		// Then copy that in the destination.
		tmp := image.NewRGBA(bounds)
		drw := font.Drawer{
			Dst:  tmp,
			Src:  fontColor,
			Face: fontFace,
			Dot:  fixed.P(0, 22),
		}

		// TODO: the PNG doesn't seem to draw the thin space, so just use a
		// regular space.
		count = strings.ReplaceAll(count, "\u202f", " ")
		drw.DrawString(count)

		start := 100 - drw.Dot.X.Round()/2
		bounds = tmp.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := tmp.At(x, y)
				if _, _, _, a := c.RGBA(); a != 0 {
					img.Set(start+x, y+24, c)
				}
			}
		}

		buf := new(bytes.Buffer)
		err = png.Encode(buf, img)
		if err != nil {
			return false, nil, "", err
		}
		return notfound, buf.Bytes(), "image/png", nil
	}
}

func (h vcounter) counter(w http.ResponseWriter, r *http.Request) error {
	loadVCFilesOnce.Do(func() { loadVCFiles(h.files) })

	site := Site(r.Context())
	if !site.Settings.AllowCounter {
		return guru.New(http.StatusForbidden, "Need to enable the ‘allow using the visitor counter’ setting")
	}

	var (
		q           = r.URL.Query()
		path, ext   = zfilepath.SplitExt(r.URL.Path[9:])
		total       = path == "TOTAL"
		noBranding  = q.Get("no_branding") != ""
		style       = q.Get("style")
		customStyle = style != "" && (ext == "html" || ext == "svg")
	)
	if strings.ContainsAny(style, "<>") {
		return guru.New(400, "style parameter cannot contain '<' or '>'")
	}
	// Sanitize slashes, but only if we can't find the path (so events work).
	if !total {
		var p goatcounter.Path
		err := p.ByPath(r.Context(), path)
		if err != nil {
			if !zdb.ErrNoRows(err) {
				return err
			}
			path = "/" + strings.Trim(path, "/")
		}
	}

	// Don't need to take arbitrary options in to account for cache (people use
	// "cache buster" URL params). Include no_branding for rendered formats, and
	// skip the shared cache when custom style is supplied to prevent cache
	// poisoning and unbounded cache growth.
	nb := ""
	if noBranding && ext != "json" {
		nb = "-nb"
	}
	cachekey := strconv.FormatInt(int64(site.ID), 10) + "-" + path + "." + ext + "-" + q.Get("start") + "-" + q.Get("end") + nb

	getcount := func(ctx context.Context) (vcache, error) {
		notfound, out, ct, err := h.get(ctx, path, ext, q, total)
		if err != nil {
			return vcache{}, err
		}
		ttl := vcounterTTL
		if notfound {
			ttl = vcounterNotFoundTTL
		}
		now := time.Now()
		c := vcache{out: out, ct: ct, created: now, expires: now.Add(ttl), notfound: notfound}

		if !customStyle {
			vcounterCache.SetWithExpire(cachekey, c, ttl)
		}
		return c, nil
	}
	send := func(c vcache) error {
		w.Header().Set("Content-Type", c.ct)
		if c.ct == "application/json" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Cache-Control", "public")
		w.Header().Set("Expires", c.expires.UTC().Format(time.RFC1123Z))
		w.Header().Set("Age", strconv.Itoa(max(0, int(time.Since(c.created).Seconds()))))
		if c.notfound {
			w.WriteHeader(404)
		}
		w.Write(c.out)
		return nil
	}

	if !customStyle {
		cached, expired, ok := vcounterCache.GetStale(cachekey)
		if ok {
			// Cache expired: still use the old cache, but start a goroutine to update it.
			if expired {
				vcounterUpdateMu.Lock()
				_, updating := vcounterUpdate.Get(cachekey)
				if !updating {
					vcounterUpdate.Set(cachekey, struct{}{})
				}
				vcounterUpdateMu.Unlock()
				if !updating {
					bgCtx := context.WithoutCancel(r.Context())
					go func() {
						defer vcounterUpdate.Delete(cachekey)
						defer log.Recover(bgCtx)
						ctx, cancel := context.WithTimeout(bgCtx, time.Minute)
						defer cancel()
						if _, err := getcount(ctx); err != nil {
							log.Error(ctx, err, "cachekey", cachekey)
						}
					}()
				}
			}
			return send(cached)
		}
	}

	c, err := getcount(r.Context())
	if err != nil {
		return err
	}
	return send(c)
}
