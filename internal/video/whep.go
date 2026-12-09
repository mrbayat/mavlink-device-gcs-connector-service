package video

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

const maxBodyLog = 256

// ErrStreamOffline means the publisher path is not ready (HTTP 404).
var ErrStreamOffline = fmt.Errorf("stream offline")

// WHEPClient performs non-trickle WHEP POST/DELETE against MediaMTX.
type WHEPClient struct {
	HTTP   *http.Client
	tokens *TokenClient
	path   string
}

func newWHEPClient(cfg *File, log *logger) (*WHEPClient, error) {
	httpClient, err := whepHTTPClient(cfg.Auth, cfg.WHEPBaseURL)
	if err != nil {
		return nil, err
	}
	c := &WHEPClient{HTTP: httpClient, path: cfg.StreamPath}
	if cfg.Auth.Mode == AuthModeToken {
		c.tokens = newTokenClient(cfg.Auth, log)
	}
	return c, nil
}

// PostResult is a successful WHEP POST.
type PostResult struct {
	AnswerSDP string
	Location  string
	Token     string // last token used for this session (may be empty in mode none)
}

// PostOffer posts an SDP offer to whepURL. Returns ErrStreamOffline on 404.
func (c *WHEPClient) PostOffer(ctx context.Context, whepURL, offerSDP string) (*PostResult, error) {
	var token string
	if c.tokens != nil && c.tokens.Mode() == AuthModeToken {
		tok, err := c.tokens.Fetch(ctx, tokenActionRead, c.path)
		if err != nil {
			return nil, err
		}
		token = tok
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, whepURL, bytes.NewReader([]byte(offerSDP)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/sdp")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrStreamOffline
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrUnauthorized
	}
	if resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("whep POST status %d: %s", resp.StatusCode, truncate(string(body), maxBodyLog))
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return nil, fmt.Errorf("whep POST missing Location header")
	}
	abs, err := resolveLocation(whepURL, loc)
	if err != nil {
		return nil, err
	}
	return &PostResult{AnswerSDP: string(body), Location: abs, Token: token}, nil
}

// DeleteSession best-effort DELETE of the WHEP resource.
// When bearer is non-empty it is sent; MediaMTX may or may not require it.
func (c *WHEPClient) DeleteSession(ctx context.Context, location, bearer string) error {
	if location == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, location, nil)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("whep DELETE status %d", resp.StatusCode)
	}
	return nil
}

func resolveLocation(postURL, loc string) (string, error) {
	base, err := url.Parse(postURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(loc)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
