package plan

import (
	"context"
	"errors"
	"net/http"

	"github.com/taichijma/mget/internal/apperr"
	"github.com/taichijma/mget/internal/fsutil"
	"github.com/taichijma/mget/internal/httpx"
)

// HTTPDownloader streams images straight to disk without buffering them.
type HTTPDownloader struct {
	Client *http.Client
}

func (d HTTPDownloader) Download(ctx context.Context, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return apperr.Wrap(apperr.KindNetwork, err)
	}
	resp, err := d.Client.Do(req)
	if err != nil {
		return apperr.Wrap(apperr.KindNetwork, httpx.Redact(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apperr.New(apperr.KindAPI, "HTTP %s", resp.Status)
	}
	if _, err := fsutil.WriteAtomic(path, resp.Body, FilePerm); err != nil {
		if errors.Is(err, fsutil.ErrEmpty) {
			return apperr.New(apperr.KindAPI, "empty response body")
		}
		return apperr.Wrap(apperr.KindFS, httpx.Redact(err))
	}
	return nil
}
