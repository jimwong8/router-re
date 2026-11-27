package exitpool

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const storeSection = "exitpool"
const storeKeyConfig = "config"
const storeKeyExits = "exits"

// Fetcher 从 vgpool exit API 拉取出口列表。
type Fetcher struct {
	SourceURL string
	Client    *http.Client
}

func NewFetcher(sourceURL string) *Fetcher {
	return &Fetcher{
		SourceURL: strings.TrimSpace(sourceURL),
		Client:    &http.Client{Timeout: 10 * time.Second},
	}
}

func (f *Fetcher) endpoint(path string) string {
	u := strings.TrimSpace(f.SourceURL)
	if !strings.HasSuffix(u, "/") {
		u += "/"
	}
	return u + path
}

// Fetch 从 source URL 的 /api/exits 拉取出口列表。
func (f *Fetcher) Fetch() ([]Exit, error) {
	if f.SourceURL == "" {
		return nil, fmt.Errorf("source_url is empty")
	}
	u := f.endpoint("api/exits")
	resp, err := f.Client.Get(u)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch %s: HTTP %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	exits, err := ParseAPIResponse(body)
	if err != nil {
		return nil, err
	}
	for i := range exits {
		exits[i].Health = HealthUnknown
	}
	return exits, nil
}

// FetchPool 从 source URL 的 /api/pool 拉取池汇总。
func (f *Fetcher) FetchPool() (map[string]interface{}, error) {
	if f.SourceURL == "" {
		return nil, fmt.Errorf("source_url is empty")
	}
	u := f.endpoint("api/pool")
	resp, err := f.Client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var out map[string]interface{}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}
