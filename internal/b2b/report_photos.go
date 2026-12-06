package b2b

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxReportPhotoBytes = 6 << 20

var reportPhotoClient = &http.Client{Timeout: 6 * time.Second}

// fetchEvidencePhotos downloads up to limit JPEG evidence photos for the PDF
// report. It is best effort: photos that are missing, too large, slow or not
// JPEG are skipped, and the report simply shows fewer pictures.
func fetchEvidencePhotos(ctx context.Context, evidences []MediaEvidenceDTO, limit int) map[string][]byte {
	out := map[string][]byte{}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for _, ev := range evidences {
		if len(out) >= limit || ctx.Err() != nil {
			break
		}
		url := strings.TrimSpace(ev.MediaURL)
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			continue
		}
		resp, err := reportPhotoClient.Do(req)
		if err != nil {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxReportPhotoBytes+1))
		_ = resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK || len(data) > maxReportPhotoBytes {
			continue
		}
		if !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
			continue
		}
		out[ev.ID] = data
	}
	return out
}
