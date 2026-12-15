// Package tmdb is a minimal client for the TMDB v3 API.
package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/taichijma/mget/internal/apperr"
	"github.com/taichijma/mget/internal/httpx"
)

// DefaultBaseURL is the TMDB v3 API root.
const DefaultBaseURL = "https://api.themoviedb.org/3"

const maxBodyBytes = 32 << 20

// MediaType selects what a search looks for.
type MediaType string

const (
	MediaMovie MediaType = "movie"
	MediaTV    MediaType = "tv"
)

// MediaTypes lists every valid MediaType, for flag validation and help.
var MediaTypes = []MediaType{MediaMovie, MediaTV}

// ParseMediaType validates s as a MediaType.
func ParseMediaType(s string) (MediaType, error) {
	for _, t := range MediaTypes {
		if string(t) == s {
			return t, nil
		}
	}
	return "", apperr.New(apperr.KindUsage, "invalid media type %q (valid: movie, tv)", s)
}

// Settings configures a Client.
type Settings struct {
	// APIKey is a v3 API key (sent as a query parameter) or a v4 read access
	// token (a JWT starting with "eyJ", sent as a bearer header).
	APIKey string
	// FallbackLanguage fills empty overviews; "" disables the fallback.
	FallbackLanguage string
	// ImageLanguages are preferred image languages, most preferred first.
	ImageLanguages []string
	// BaseURL overrides DefaultBaseURL (used by tests).
	BaseURL string
}

// Client calls TMDB. It is safe for concurrent use.
type Client struct {
	http     *http.Client
	settings Settings
}

func New(hc *http.Client, s Settings) *Client {
	if s.BaseURL == "" {
		s.BaseURL = DefaultBaseURL
	}
	s.BaseURL = strings.TrimRight(s.BaseURL, "/")
	return &Client{http: hc, settings: s}
}

func (c *Client) isBearer() bool { return strings.HasPrefix(c.settings.APIKey, "eyJ") }

// get fetches path and decodes the JSON body into out. 404 maps to a
// not-found error; other non-2xx statuses carry TMDB's status_message.
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	if query == nil {
		query = url.Values{}
	}
	if !c.isBearer() {
		query.Set("api_key", c.settings.APIKey)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.settings.BaseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return apperr.Wrap(apperr.KindNetwork, httpx.Redact(err))
	}
	req.Header.Set("Accept", "application/json")
	if c.isBearer() {
		req.Header.Set("Authorization", "Bearer "+c.settings.APIKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return apperr.Wrap(apperr.KindNetwork, httpx.Redact(err))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return apperr.New(apperr.KindNotFound, "Resource not found on TMDB: %s", path)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return apperr.Wrap(apperr.KindNetwork, httpx.Redact(err))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apperr.New(apperr.KindAPI, "TMDB API error %s: %s", resp.Status, errorMessage(body))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return &apperr.Error{Kind: apperr.KindAPI, Msg: "Unexpected TMDB response for " + path, Err: err}
	}
	return nil
}

// Search finds movies or shows. year filters by release year (movies) or
// first air year (TV); 0 means no filter.
func (c *Client) Search(ctx context.Context, query string, mediaType MediaType, year int, language string) (*SearchResults, error) {
	path, yearParam := "/search/movie", "year"
	if mediaType == MediaTV {
		path, yearParam = "/search/tv", "first_air_date_year"
	}
	q := url.Values{"query": {query}, "language": {language}}
	if year > 0 {
		q.Set(yearParam, strconv.Itoa(year))
	}
	var out SearchResults
	if err := c.get(ctx, path, q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Movie returns full movie details with credits, videos, images, release
// dates and keywords. An empty overview and tagline are filled from the
// fallback language when one is configured.
func (c *Client) Movie(ctx context.Context, id int64, language string) (*Movie, error) {
	path := fmt.Sprintf("/movie/%d", id)
	var m Movie
	if err := c.get(ctx, path, c.detailQuery(language, "credits,videos,images,release_dates,keywords"), &m); err != nil {
		return nil, err
	}
	if fallback, ok := c.fallbackFor(language); ok && isBlank(m.Overview) {
		var alt Movie
		if c.get(ctx, path, url.Values{"language": {fallback}}, &alt) == nil {
			fillBlank(&m.Overview, alt.Overview)
			fillBlank(&m.Tagline, alt.Tagline)
		}
	}
	return &m, nil
}

func (c *Client) Collection(ctx context.Context, id int64, language string) (*Collection, error) {
	var out Collection
	if err := c.get(ctx, fmt.Sprintf("/collection/%d", id), url.Values{"language": {language}}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TVShow returns full show details; the overview falls back like Movie.
func (c *Client) TVShow(ctx context.Context, id int64, language string) (*TVShow, error) {
	path := fmt.Sprintf("/tv/%d", id)
	var s TVShow
	if err := c.get(ctx, path, c.detailQuery(language, "credits,videos,images,content_ratings,external_ids,keywords"), &s); err != nil {
		return nil, err
	}
	if fallback, ok := c.fallbackFor(language); ok && isBlank(s.Overview) {
		var alt TVShow
		if c.get(ctx, path, url.Values{"language": {fallback}}, &alt) == nil {
			fillBlank(&s.Overview, alt.Overview)
		}
	}
	return &s, nil
}

// Season returns one season's episodes and images.
func (c *Client) Season(ctx context.Context, tvID int64, season int, language string) (*Season, error) {
	q := url.Values{
		"language":               {language},
		"append_to_response":     {"images"},
		"include_image_language": {c.imageFilter(language)},
	}
	var out Season
	if err := c.get(ctx, fmt.Sprintf("/tv/%d/season/%d", tvID, season), q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EpisodeTitles maps episode number to title for one season in language.
func (c *Client) EpisodeTitles(ctx context.Context, tvID int64, season int, language string) (map[int]string, error) {
	var detail Season
	if err := c.get(ctx, fmt.Sprintf("/tv/%d/season/%d", tvID, season), url.Values{"language": {language}}, &detail); err != nil {
		return nil, err
	}
	titles := make(map[int]string, len(detail.Episodes))
	for _, ep := range detail.Episodes {
		if ep.Name != "" {
			titles[ep.EpisodeNumber] = ep.Name
		}
	}
	return titles, nil
}

func (c *Client) detailQuery(language, appends string) url.Values {
	return url.Values{
		"language":               {language},
		"append_to_response":     {appends},
		"include_image_language": {c.imageFilter(language)},
		"include_video_language": {videoFilter(language)},
	}
}

func (c *Client) fallbackFor(language string) (string, bool) {
	f := c.settings.FallbackLanguage
	return f, f != "" && f != language
}

// imageFilter is the include_image_language value: preferred image
// languages, the request language, then language-neutral images.
func (c *Client) imageFilter(language string) string {
	langs := append(append([]string(nil), c.settings.ImageLanguages...), PrimarySubtag(language), "null")
	return dedupJoin(langs)
}

// videoFilter is the include_video_language value: trailers are often only
// published in English.
func videoFilter(language string) string {
	return dedupJoin([]string{PrimarySubtag(language), "en", "null"})
}

// PrimarySubtag returns the language part of a BCP 47 tag: "zh-CN" → "zh".
func PrimarySubtag(language string) string {
	primary, _, _ := strings.Cut(language, "-")
	return primary
}

func dedupJoin(items []string) string {
	seen := make(map[string]bool, len(items))
	out := items[:0:0]
	for _, item := range items {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return strings.Join(out, ",")
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

func fillBlank(target *string, alt string) {
	if isBlank(*target) && !isBlank(alt) {
		*target = alt
	}
}

func errorMessage(body []byte) string {
	var e struct {
		StatusMessage string `json:"status_message"`
	}
	if json.Unmarshal(body, &e) == nil && e.StatusMessage != "" {
		return e.StatusMessage
	}
	return strings.TrimSpace(string(body))
}
