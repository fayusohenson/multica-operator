// Package multicaapi is a client for the Multica REST API, authenticated with
// a personal access token.
package multicaapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const callTimeout = 45 * time.Second

// APIError is a non-2xx response. Message and Code are the server's short
// error text and machine-readable code; the rest of the body and the host are
// omitted.
type APIError struct {
	Status  int
	Method  string
	Path    string
	Message string
	Code    string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("multicaapi: %s %s returned HTTP %d", e.Method, e.Path, e.Status)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// ErrUnreachable wraps a failure to reach the server, e.g. a refused
// connection while its backend rolls out.
var ErrUnreachable = errors.New("server unreachable")

// IsNotFound reports whether err is an HTTP 404.
func IsNotFound(err error) bool { return hasStatus(err, http.StatusNotFound) }

// IsConflict reports whether err is an HTTP 409.
func IsConflict(err error) bool { return hasStatus(err, http.StatusConflict) }

// IsForbidden reports whether err is an HTTP 403.
func IsForbidden(err error) bool { return hasStatus(err, http.StatusForbidden) }

// IsRejected reports an HTTP 4xx response that retrying will not change.
func IsRejected(err error) bool {
	ae, ok := errors.AsType[*APIError](err)
	return ok && ae.Status >= 400 && ae.Status < 500 && ae.Status != http.StatusRequestTimeout && ae.Status != http.StatusTooManyRequests
}

// Refusal names the server's reason for refusing a request: its error code,
// if any, and the error.
func Refusal(err error) string {
	ae, ok := errors.AsType[*APIError](err)
	if !ok || ae.Code == "" {
		return err.Error()
	}
	return ae.Code + ": " + err.Error()
}

// HasCode reports whether err carries the server error code.
func HasCode(err error, code string) bool {
	ae, ok := errors.AsType[*APIError](err)
	return ok && ae.Code == code
}

func hasStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

// Config configures a Client.
type Config struct {
	// BaseURL is the API origin, e.g. https://api.multica.example.com.
	BaseURL string
	// Token is a personal access token (mul_…).
	Token string
	// HTTPClient defaults to a client with bounded dial, TLS, and header timeouts.
	HTTPClient *http.Client
}

// Client calls the Multica API.
type Client struct {
	base  string
	token string
	hc    *http.Client
}

// New returns a Client.
func New(cfg Config) *Client {
	hc := cfg.HTTPClient
	if hc == nil {
		t := &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		}
		hc = &http.Client{Transport: t}
	}
	return &Client{base: strings.TrimRight(cfg.BaseURL, "/"), token: cfg.Token, hc: hc}
}

func (c *Client) do(ctx context.Context, method, path, workspaceID string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return errors.New("multicaapi: invalid request")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "multica-operator")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if workspaceID != "" {
		req.Header.Set("X-Workspace-ID", workspaceID)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Drop the url.Error wrapper, which holds the full URL.
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return fmt.Errorf("multicaapi: %s %s: %w: %w", method, path, ErrUnreachable, err)
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var body struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
		if len(body.Error) > 200 {
			body.Error = body.Error[:200]
		}
		return &APIError{Status: resp.StatusCode, Method: method, Path: path, Message: body.Error, Code: body.Code}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("multicaapi: %s %s returned an invalid body", method, path)
	}
	return nil
}
