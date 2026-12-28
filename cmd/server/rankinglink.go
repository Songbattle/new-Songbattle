package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Ranking links (/r/{albumID}/{code}) carry the whole result in the URL, so the
// server doesn't have to store anything to show it:
//
//	/r/{albumID}/{code}      page with link preview tags
//	/r/{albumID}/{code}.jpg  1200x630 preview for link cards
//	/r/{albumID}/{code}.png  full ranking image
//
// The code only holds the order of the album's tracks: "CADB" means track 3 won,
// followed by 1, 4 and 2. Title, artist, cover and
// track names are looked up on Spotify, so a link can't show made-up content.

const (
	// base64url digits: up to 64 tracks take one character each, longer albums
	// two, high digit first.
	rankingAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

	// A link always shows the same ranking, so Cloudflare and browsers may keep
	// images for a while. One day also limits how long outdated titles stay.
	rankingImageCache = "public, max-age=86400"

	// Rendering is the expensive part. At most this many images are rendered at
	// the same time; other requests wait briefly and then get a 503.
	maxParallelRenders = 2
	renderWait         = 5 * time.Second

	// Links to albums that aren't cached need a Spotify request. This caps them,
	// so opening many different links can't use up the rate limit that search
	// and battles depend on.
	maxLinkLookupsPerMinute = 30
)

var (
	errInvalidRankingCode = errors.New("invalid ranking code")
	errTooBusy            = errors.New("too many requests")

	// Checked before anything is requested from Spotify.
	rankingCodePattern = regexp.MustCompile(fmt.Sprintf(`^[A-Za-z0-9_-]{1,%d}$`, 2*maxRankingImageItems))

	renderSlots = make(chan struct{}, maxParallelRenders)
	linkLookups = &minuteLimiter{max: maxLinkLookupsPerMinute}
)

// minuteLimiter allows max events per calendar minute.
type minuteLimiter struct {
	mu     sync.Mutex
	max    int
	minute int64
	count  int
}

func (l *minuteLimiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if m := now.Unix() / 60; m != l.minute {
		l.minute, l.count = m, 0
	}
	if l.count >= l.max {
		return false
	}
	l.count++
	return true
}

// rankingCodeWidth is the number of characters per track.
func rankingCodeWidth(tracks int) int {
	if tracks > len(rankingAlphabet) {
		return 2
	}
	return 1
}

// encodeRanking turns ranked track IDs into the code of a ranking link: the
// position of each track in the album, best track first. Every track of the
// album must be ranked exactly once.
func encodeRanking(src *rankingSource, trackIDs []string) (string, error) {
	if len(trackIDs) != len(src.Order) {
		return "", errInvalidRankingCode
	}
	pos := make(map[string]int, len(src.Order))
	for i, id := range src.Order {
		pos[id] = i
	}
	width := rankingCodeWidth(len(src.Order))
	code := make([]byte, 0, width*len(trackIDs))
	for _, id := range trackIDs {
		p, ok := pos[id]
		if !ok {
			return "", errInvalidRankingCode
		}
		delete(pos, id) // a second use of the same track is an error
		if width == 2 {
			code = append(code, rankingAlphabet[p/64])
		}
		code = append(code, rankingAlphabet[p%64])
	}
	return string(code), nil
}

// decodeRanking returns the ranked tracks of a code. The code must rank every
// track exactly once, so it also stops working if Spotify adds or removes one.
func decodeRanking(src *rankingSource, code string) ([]resultItem, error) {
	width := rankingCodeWidth(len(src.Order))
	if len(code) != width*len(src.Order) {
		return nil, errInvalidRankingCode
	}
	trackIDs := make([]string, 0, len(src.Order))
	for i := 0; i < len(code); i += width {
		p := 0
		for _, c := range []byte(code[i : i+width]) {
			v := strings.IndexByte(rankingAlphabet, c)
			if v < 0 {
				return nil, errInvalidRankingCode
			}
			p = p*64 + v
		}
		if p >= len(src.Order) {
			return nil, errInvalidRankingCode
		}
		trackIDs = append(trackIDs, src.Order[p])
	}
	items, err := buildRankingItems(src, trackIDs)
	if err != nil {
		return nil, errInvalidRankingCode
	}
	return items, nil
}

// rankingLinkHandler serves /r/{albumID}/{code}[.jpg|.png].
func rankingLinkHandler(w http.ResponseWriter, r *http.Request) {
	// Keep rankings out of search results. Don't block /r/ in robots.txt instead:
	// crawlers would never see this header, and link previews could lose the image.
	w.Header().Set("X-Robots-Tag", "noindex")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	albumID, code, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/r/"), "/")
	ext := ""
	for _, e := range []string{".jpg", ".png"} {
		if strings.HasSuffix(code, e) {
			code, ext = strings.TrimSuffix(code, e), e
		}
	}
	if !rankingCodePattern.MatchString(code) || !spotifyIDPattern.MatchString(albumID) {
		rankingLinkError(w, errInvalidRankingCode)
		return
	}
	// Cloudflare caches every query string separately, so an image must have
	// only one URL. Otherwise ?1, ?2, ... would each render it again.
	path := "/r/" + albumID + "/" + code
	if ext != "" && (r.URL.RawQuery != "" || r.URL.ForceQuery) {
		http.Redirect(w, r, path+ext, http.StatusMovedPermanently)
		return
	}

	src, ok := cachedRankingSource(albumID)
	if !ok {
		if !linkLookups.allow(time.Now()) {
			rankingLinkError(w, errTooBusy)
			return
		}
		var err error
		if src, err = loadRankingSource(albumID); err != nil {
			rankingLinkError(w, err)
			return
		}
	}
	items, err := decodeRanking(src, code)
	if err != nil {
		rankingLinkError(w, err)
		return
	}

	if ext != "" {
		serveRankingImage(w, r, src, items, ext)
		return
	}
	base := baseURL(r)
	page := sharePage{
		PageTitle:   sharePageTitle(src.Title),
		Description: sharePageDescription(items[0].Name),
		PageURL:     base + path,
		ImageURL:    base + path + ".jpg",
		AppURL:      base + "/#album=" + albumID,
		Album:       src.Title,
		Artist:      src.Artist,
		Items:       items,
	}
	if isSpotifyImageURL(src.CoverURL) {
		page.CoverURL = src.CoverURL
	}
	writeSharePage(w, r, page)
}

// rankingLinkError answers with a status that fits err. Temporary errors must
// not be cached, or a link would stay broken after the cause is gone.
func rankingLinkError(w http.ResponseWriter, err error) {
	status, msg, cache := http.StatusBadGateway, "This ranking can't be loaded right now. Please try again later.", "no-store"
	switch {
	case errors.Is(err, errInvalidRankingCode), errors.Is(err, errSourceNotFound):
		status, msg, cache = http.StatusNotFound, "Ranking not found. The link is incomplete, or the album has changed on Spotify.", "public, max-age=300"
	case errors.Is(err, errTooBusy):
		status, msg = http.StatusServiceUnavailable, "Songbattle is busy. Please try again in a minute."
		w.Header().Set("Retry-After", "60")
	default:
		log.Printf("ranking link: %v", err)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", cache)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(msg + "\n"))
}

// acquireRenderSlot waits until an image may be rendered.
func acquireRenderSlot(ctx context.Context) (release func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, renderWait)
	defer cancel()
	select {
	case renderSlots <- struct{}{}:
		return func() { <-renderSlots }, nil
	case <-ctx.Done():
		return nil, errTooBusy
	}
}

// serveRankingImage renders the preview (.jpg) or the full image (.png) and
// sends it without storing it.
func serveRankingImage(w http.ResponseWriter, r *http.Request, src *rankingSource, items []resultItem, ext string) {
	contentType := "image/png"
	if ext == ".jpg" {
		contentType = "image/jpeg"
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", contentType)
		return
	}
	body, complete, err := renderRankingImage(r.Context(), src, items, ext)
	if err != nil {
		rankingLinkError(w, err)
		return
	}
	cache := rankingImageCache
	if !complete {
		cache = "public, max-age=60"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", cache)
	_, _ = w.Write(body)
}

// renderRankingImage returns the encoded image. complete is false if the cover
// is missing because it could not be downloaded.
func renderRankingImage(ctx context.Context, src *rankingSource, items []resultItem, ext string) (body []byte, complete bool, err error) {
	release, err := acquireRenderSlot(ctx)
	if err != nil {
		return nil, false, err
	}
	defer release()

	var cover image.Image
	hasCover := isSpotifyImageURL(src.CoverURL)
	if hasCover {
		cover = fetchCoverImage(src.CoverURL)
	}
	shareURL := os.Getenv("SHARE_URL")
	var buf bytes.Buffer
	if ext == ".jpg" {
		img := renderResultPreview(src.Title, src.Artist, items, cover, shareURL)
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
	} else {
		err = png.Encode(&buf, renderResultImage(src.Title, src.Artist, items, cover, shareURL))
	}
	return buf.Bytes(), cover != nil || !hasCover, err
}
