// Package spool drains webhooks saved by the reverse proxy while the server was unreachable.
//
// Each request is one JSON file in a directory served by nginx "autoindex_format json":
// GET lists and reads files, DELETE removes one (204, or 404 when already gone).
package spool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/mayswind/ezbookkeeping/pkg/core"
	"github.com/mayswind/ezbookkeeping/pkg/log"
)

const maxResponseBody = 1 << 20

// ErrDiscard means the request can never succeed and its file should be deleted
var ErrDiscard = errors.New("spool: discard request")

// Request is one saved webhook request
type Request struct {
	Time           string      `json:"time"`
	Method         string      `json:"method"`
	URI            string      `json:"uri"`
	Headers        [][2]string `json:"headers"` // [name, value] pairs in original order
	Body           string      `json:"body"`    // raw signed bytes
	UpstreamStatus string      `json:"upstream_status"`
}

// Header returns request headers
func (r Request) Header() http.Header {
	h := make(http.Header, len(r.Headers))

	for _, kv := range r.Headers {
		h.Add(kv[0], kv[1])
	}

	return h
}

// Handler processes one request. Returning ErrDiscard (wrapped) or nil deletes the file,
// any other error keeps it for the next drain.
type Handler func(ctx core.Context, req Request) error

// Client talks to the spool directory
type Client struct {
	baseUrl    string
	httpClient *http.Client
}

// NewClient returns a spool client, baseUrl is the directory url
func NewClient(baseUrl string) *Client {
	if !strings.HasSuffix(baseUrl, "/") {
		baseUrl += "/"
	}

	return &Client{baseUrl: baseUrl, httpClient: &http.Client{Timeout: 10 * time.Second}}
}

// List returns file names sorted by name (nginx names files by time)
func (c *Client) List(ctx context.Context) ([]string, error) {
	raw, err := c.get(ctx, c.baseUrl)

	if err != nil {
		return nil, fmt.Errorf("list spool: %w", err)
	}

	var entries []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}

	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("decode spool listing: %w", err)
	}

	names := make([]string, 0, len(entries))

	for _, e := range entries {
		if e.Type == "file" && !strings.HasPrefix(e.Name, ".") {
			names = append(names, e.Name)
		}
	}

	sort.Strings(names)

	return names, nil
}

// Read returns one saved request; a broken file is ErrDiscard
func (c *Client) Read(ctx context.Context, name string) (Request, error) {
	raw, err := c.get(ctx, c.baseUrl+url.PathEscape(name))

	if err != nil {
		return Request{}, fmt.Errorf("read spool file %s: %w", name, err)
	}

	var r Request

	if err := json.Unmarshal(raw, &r); err != nil {
		return Request{}, fmt.Errorf("%w: decode %s: %w", ErrDiscard, name, err)
	}

	return r, nil
}

// Delete removes one file, an already removed file is not an error
func (c *Client) Delete(ctx context.Context, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.baseUrl+url.PathEscape(name), nil)

	if err != nil {
		return err
	}

	resp, err := c.httpClient.Do(req)

	if err != nil {
		return fmt.Errorf("delete spool file %s: %w", name, err)
	}

	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBody))

	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent, http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("delete spool file %s: status %d", name, resp.StatusCode)
	}
}

func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)

	if err != nil {
		return nil, err
	}

	resp, err := c.httpClient.Do(req)

	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody))

	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	return raw, nil
}

// Drain processes every file once
func Drain(c core.Context, client *Client, handle Handler) error {
	names, err := client.List(c)

	if err != nil {
		return err
	}

	for _, name := range names {
		if c.Err() != nil {
			return c.Err()
		}

		processFile(c, client, handle, name)
	}

	return nil
}

func processFile(c core.Context, client *Client, handle Handler, name string) {
	req, err := client.Read(c, name)

	if err == nil {
		err = handle(c, req)
	}

	switch {
	case err == nil:
		log.Infof(c, "[spool.processFile] spooled request \"%s\" processed (upstream status %s)", name, req.UpstreamStatus)
	case errors.Is(err, ErrDiscard):
		log.Warnf(c, "[spool.processFile] spooled request \"%s\" discarded, because %s", name, err.Error())
	default:
		log.Warnf(c, "[spool.processFile] spooled request \"%s\" kept for retry, because %s", name, err.Error())
		return
	}

	if err := client.Delete(c, name); err != nil {
		log.Warnf(c, "[spool.processFile] failed to delete spooled request \"%s\", because %s", name, err.Error())
	}
}
