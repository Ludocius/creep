package gateway

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// releaseHosts are the only hosts creep update and the update check reach
// (ADR 0047): the GitHub API for the latest release tag, github.com for the
// release assets and the hosts GitHub redirects asset downloads to. They
// are code, not config, so no file can point an update elsewhere (threat
// model U5).
var releaseHosts = []string{"api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}

// releaseUserAgent is the only identifying header a release request
// carries: no version, platform, user or repository (threat model U4).
const releaseUserAgent = "creep-update"

var (
	// ErrReleaseURL means a release request named a host off the release
	// allowlist or a scheme other than https; nothing was logged or sent.
	ErrReleaseURL = errors.New("not a release URL")
	// ErrReleaseStatus means the release host answered with a status other
	// than 200.
	ErrReleaseStatus = errors.New("release host answered with an error status")
)

// OutcomeStatus is the result line of a release request answered with a
// status other than 200.
const OutcomeStatus = "status_error"

// ReleaseClient reaches only releaseHosts over https, through the same
// pinning dialer, address checks and body time limits as the model client.
// Redirects are followed only to a release host, at most maxRedirects.
// Like Client it is opaque: the only way to use it is
// EgressLog.FetchRelease.
type ReleaseClient struct {
	hc    *http.Client
	allow allowlist
}

// NewReleaseClient returns the client creep update uses.
func NewReleaseClient() (*ReleaseClient, error) {
	return newReleaseClient(Options{})
}

// newReleaseClient takes the test seams of opts; its Allow is ignored.
func newReleaseClient(opts Options) (*ReleaseClient, error) {
	opts.Allow = releaseHosts
	hc, err := newHTTPClient(opts)
	if err != nil {
		return nil, err
	}
	allow, err := parseAllowlist(releaseHosts)
	if err != nil {
		return nil, err
	}
	c := &ReleaseClient{hc: hc, allow: allow}
	hc.CheckRedirect = c.checkRedirect
	return c, nil
}

// checkRedirect allows a hop only to an https release host; the transport
// guard checks it again before any lookup.
func (c *ReleaseClient) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("gateway: stopped after %d redirects", maxRedirects)
	}
	if err := c.checkURL(req.URL); err != nil {
		return fmt.Errorf("gateway: redirect to %q: %w", withoutCredentials(req.URL), ErrRedirect)
	}
	// net/http adds the previous URL as Referer; the next host needs none.
	req.Header.Del("Referer")
	return nil
}

func (c *ReleaseClient) checkURL(u *url.URL) error {
	if u.Scheme != "https" || u.User != nil {
		return ErrReleaseURL
	}
	if err := c.allow.checkURL(u); err != nil {
		return fmt.Errorf("%w: %w", ErrReleaseURL, err)
	}
	return nil
}

// CloseIdleConnections closes idle keep-alive connections.
func (c *ReleaseClient) CloseIdleConnections() {
	c.hc.CloseIdleConnections()
}

// fetchLine records one release GET before it is sent; the URL is logged
// without query or credentials. A fetch line with no fetch_result line
// means creep stopped mid-request.
type fetchLine struct {
	V       int    `json:"v"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Time    string `json:"time"`
	URL     string `json:"url"`
	Purpose string `json:"purpose"`
}

// fetchResultLine follows a fetch line once the request ends: the outcome,
// the status, the host that served the body after redirects and its size.
type fetchResultLine struct {
	V       int    `json:"v"`
	Type    string `json:"type"`
	ID      string `json:"id"`
	Time    string `json:"time"`
	Outcome string `json:"outcome"`
	Status  int    `json:"status,omitempty"`
	Host    string `json:"host,omitempty"`
	Bytes   int    `json:"bytes"`
}

// FetchRelease GETs rawURL from a release host and returns at most max
// bytes of its body. Write-ahead like Send: the URL is checked against the
// release allowlist first (a refused URL is neither logged nor sent), then
// the request is logged, sent with only the fixed User-Agent, and its
// result logged. A status other than 200, a body over max, a body cut
// short and a redirect off the allowlist are errors, and a body is
// returned only after its result line is written.
func (l *EgressLog) FetchRelease(ctx context.Context, c *ReleaseClient, rawURL, purpose string, max int64) ([]byte, error) {
	if c == nil || max <= 0 || !validLogField(purpose) {
		return nil, notSent(errors.New("gateway release: nil client, no size limit or no purpose"))
	}
	u, err := url.Parse(rawURL)
	if err != nil || !u.IsAbs() {
		return nil, notSent(fmt.Errorf("gateway release: %w", ErrReleaseURL))
	}
	if err := c.checkURL(u); err != nil {
		return nil, notSent(fmt.Errorf("gateway release %q: %w", withoutCredentials(u), err))
	}
	id := rand.Text()
	if err := l.writeLine(fetchLine{V: logVersion, Type: "fetch", ID: id, Time: now(), URL: withoutCredentials(u), Purpose: purpose}); err != nil {
		return nil, notSent(err)
	}
	status, host, body, getErr := c.get(ctx, u, max)
	if err := l.writeLine(fetchResult(id, status, host, len(body), getErr)); err != nil {
		return nil, errors.Join(getErr, err)
	}
	if getErr != nil {
		return nil, fmt.Errorf("gateway release %s %q: %w", id, withoutCredentials(u), getErr)
	}
	return body, nil
}

func fetchResult(id string, status int, host string, n int, err error) fetchResultLine {
	line := fetchResultLine{V: logVersion, Type: "fetch_result", ID: id, Time: now(), Outcome: OutcomeResponse, Status: status, Host: host, Bytes: n}
	switch {
	case errors.Is(err, ErrResponseTooLarge):
		line.Outcome = OutcomeTooLarge
	case errors.Is(err, ErrReleaseStatus):
		line.Outcome = OutcomeStatus
	case errors.Is(err, ErrRedirect):
		line.Outcome = OutcomeRedirect
	case err != nil:
		line.Outcome = OutcomeTransport
	}
	return line
}

// get sends one GET and reads at most max bytes of a 200 answer. A body
// shorter than its Content-Length fails in the read (io.ErrUnexpectedEOF).
func (c *ReleaseClient) get(ctx context.Context, u *url.URL, max int64) (status int, host string, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, "", nil, errors.New("build request: invalid release URL")
	}
	req.Header.Set("User-Agent", releaseUserAgent)
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, "", nil, scrubURLError(err)
	}
	defer resp.Body.Close()
	host = resp.Request.URL.Hostname()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, host, nil, fmt.Errorf("status %d: %w", resp.StatusCode, ErrReleaseStatus)
	}
	if resp.ContentLength > max {
		return resp.StatusCode, host, nil, ErrResponseTooLarge
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return resp.StatusCode, host, nil, fmt.Errorf("read body: %w", err)
	}
	if int64(len(body)) > max {
		return resp.StatusCode, host, nil, ErrResponseTooLarge
	}
	return resp.StatusCode, host, body, nil
}

// OpenReleaseLog opens the user-level egress.log of creep update in dir,
// with the checks OpenEgressLog makes; it carries no consent or budget,
// since FetchRelease reaches only the fixed release hosts and sends no
// payload.
func OpenReleaseLog(dir string) (*EgressLog, error) {
	return OpenEgressLog(dir, nil, nil)
}
