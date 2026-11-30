// Package dependencytrack implements a bounded, read-only DT API adapter.
package dependencytrack

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	APIURL, UIURL, APIKey, InstanceID string
	AllowHTTP                         bool
	SyncInterval                      time.Duration
}

func ConfigFromEnv() (Config, error) {
	c := Config{APIURL: os.Getenv("DEPENDENCY_TRACK_API_URL"), UIURL: os.Getenv("DEPENDENCY_TRACK_UI_URL"), APIKey: os.Getenv("DEPENDENCY_TRACK_API_KEY"), InstanceID: os.Getenv("DEPENDENCY_TRACK_INSTANCE_ID")}
	raw := os.Getenv("DEPENDENCY_TRACK_ALLOW_HTTP")
	if raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return c, errors.New("DEPENDENCY_TRACK_ALLOW_HTTP must be boolean")
		}
		c.AllowHTTP = v
	}
	if interval := os.Getenv("DEPENDENCY_TRACK_SYNC_INTERVAL"); interval != "" && interval != "0" {
		v, err := time.ParseDuration(interval)
		if err != nil || v < time.Minute || v > 30*24*time.Hour || v%time.Second != 0 {
			return c, errors.New("DEPENDENCY_TRACK_SYNC_INTERVAL must be 0 or a whole-second duration between 1m and 720h")
		}
		c.SyncInterval = v
	}
	if c.APIURL == "" && c.APIKey == "" && c.InstanceID == "" && c.UIURL == "" && !c.AllowHTTP && c.SyncInterval == 0 {
		return c, nil
	}
	if c.APIURL == "" || strings.TrimSpace(c.APIKey) == "" || strings.TrimSpace(c.InstanceID) == "" {
		return c, errors.New("DT requires API URL, API key and stable instance ID")
	}
	if _, err := validatedURL(c.APIURL, c.AllowHTTP); err != nil {
		return c, errors.New("invalid DT API URL (HTTPS required unless HTTP is explicitly enabled)")
	}
	if c.UIURL != "" {
		if _, err := validatedURL(c.UIURL, c.AllowHTTP); err != nil {
			return c, errors.New("invalid DT UI URL")
		}
	}
	return c, nil
}
func validatedURL(raw string, allowHTTP bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(allowHTTP && u.Scheme == "http")) {
		return nil, errors.New("invalid URL")
	}
	return u, nil
}
func ValidUUID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}

type Project struct {
	UUID    string `json:"uuid"`
	Name    string `json:"name"`
	Version string `json:"version"`
}
type Page struct {
	Projects []Project `json:"projects"`
	Total    int       `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}
type Error struct{ Code string }

func (e *Error) Error() string { return "dependency-track: " + e.Code }
func ErrorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "unavailable"
}

type Client struct {
	base *url.URL
	key  string
	http *http.Client
}

func NewClient(c Config) (*Client, error) {
	u, err := validatedURL(c.APIURL, c.AllowHTTP)
	if err != nil {
		return nil, errors.New("invalid DT API URL")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/api/v1") {
		if strings.HasSuffix(u.Path, "/api") {
			u.Path += "/v1"
		} else {
			u.Path += "/api/v1"
		}
	}
	return &Client{base: u, key: c.APIKey, http: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) get(ctx context.Context, path string, query url.Values, limit int64) ([]byte, http.Header, error) {
	u := *c.base
	u.Path += path
	u.RawQuery = query.Encode()
	for attempt := 0; attempt < 3; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, nil, &Error{"invalid_request"}
		}
		req.Header.Set("X-Api-Key", c.key)
		req.Header.Set("Accept", "application/json, application/vnd.cyclonedx+json")
		response, err := c.http.Do(req)
		retry := err != nil
		var headers http.Header
		var data []byte
		var code string
		if err == nil {
			headers = response.Header
			if response.StatusCode == 200 {
				data, err = io.ReadAll(io.LimitReader(response.Body, limit+1))
				response.Body.Close()
				if err != nil {
					return nil, nil, &Error{"invalid_response"}
				}
				if int64(len(data)) > limit {
					return nil, nil, &Error{"response_too_large"}
				}
				return data, headers, nil
			}
			response.Body.Close()
			switch response.StatusCode {
			case 401:
				code = "unauthorized"
			case 403:
				code = "forbidden"
			case 404:
				code = "not_found"
			case 429:
				code = "rate_limited"
			default:
				code = "upstream_error"
			}
			retry = response.StatusCode == 429 || response.StatusCode >= 500
		} else {
			code = "unavailable"
		}
		if !retry || attempt == 2 {
			return nil, nil, &Error{code}
		}
		delay := time.Duration(200*(1<<attempt)+rand.IntN(100)) * time.Millisecond
		if headers != nil {
			if seconds, e := strconv.Atoi(headers.Get("Retry-After")); e == nil && seconds > 0 {
				delay = time.Duration(min(seconds, 3)) * time.Second
			}
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, nil, &Error{"unavailable"}
		}
	}
	return nil, nil, &Error{"unavailable"}
}
func (c *Client) ListProjects(ctx context.Context, page, size int) (Page, error) {
	result := Page{Projects: make([]Project, 0), Page: page, PageSize: size}
	if page < 1 || size < 1 || size > 100 {
		return result, &Error{"invalid_request"}
	}
	b, h, err := c.get(ctx, "/project", url.Values{"pageNumber": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(size)}, "sortName": {"name"}, "sortOrder": {"asc"}}, 2<<20)
	if err != nil {
		return result, err
	}
	if err = json.Unmarshal(b, &result.Projects); err != nil || result.Projects == nil || len(result.Projects) > size {
		return result, &Error{"invalid_response"}
	}
	total, err := strconv.Atoi(h.Get("X-Total-Count"))
	if err != nil || total < 0 || len(result.Projects) > total {
		return result, &Error{"invalid_response"}
	}
	result.Total = total
	for i, p := range result.Projects {
		if !ValidUUID(p.UUID) || strings.TrimSpace(p.Name) == "" {
			return result, &Error{"invalid_response"}
		}
		result.Projects[i].UUID = strings.ToLower(p.UUID)
	}
	return result, nil
}
func (c *Client) Project(ctx context.Context, id string) (Project, error) {
	var p Project
	if !ValidUUID(id) {
		return p, &Error{"invalid_request"}
	}
	b, _, err := c.get(ctx, "/project/"+id, nil, 1<<20)
	if err != nil {
		return p, err
	}
	if json.Unmarshal(b, &p) != nil || !strings.EqualFold(p.UUID, id) || strings.TrimSpace(p.Name) == "" {
		return p, &Error{"invalid_response"}
	}
	p.UUID = strings.ToLower(p.UUID)
	return p, nil
}
func (c *Client) Export(ctx context.Context, id string) ([]byte, error) {
	if !ValidUUID(id) {
		return nil, &Error{"invalid_request"}
	}
	b, _, err := c.get(ctx, "/bom/cyclonedx/project/"+id, url.Values{"format": {"json"}, "variant": {"inventory"}, "version": {"1.5"}}, 10<<20)
	return b, err
}
func (c Config) ProjectURL(id string) string {
	if c.UIURL == "" || !ValidUUID(id) {
		return ""
	}
	return strings.TrimRight(c.UIURL, "/") + "/projects/" + id
}
