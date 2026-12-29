// Package httpx is the HTTP layer shared by both adapters: typed errors,
// bounded bodies, no redirects, and retries only for requests that are safe
// to repeat.
package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// Kind classifies a failure by what the caller should do about it.
type Kind string

const (
	Auth        Kind = "auth"         // credentials rejected
	Forbidden   Kind = "forbidden"    // valid credentials, not allowed
	Invalid     Kind = "invalid"      // the request is wrong; do not repeat
	RateLimited Kind = "rate_limited" // short burst limit
	Quota       Kind = "quota"        // daily quota spent or client blocked
	Server      Kind = "server"
	Network     Kind = "network"
	Contract    Kind = "contract" // the response does not match the documented shape
)

// Error never carries URLs, headers or bodies, so it is safe to log.
type Error struct {
	Service    string
	Op         string
	Kind       Kind
	Status     int
	Code       string
	RetryAfter time.Duration
	Err        error
}

func (e *Error) Error() string {
	s := fmt.Sprintf("%s %s: %s", e.Service, e.Op, e.Kind)
	if e.Status != 0 {
		s += " http=" + strconv.Itoa(e.Status)
	}
	if e.Code != "" {
		s += " code=" + e.Code
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// IsKind reports whether err is an *Error of the given kind.
func IsKind(err error, k Kind) bool {
	var e *Error
	return errors.As(err, &e) && e.Kind == k
}

// RetryAfter returns how long the service asked us to stay away, if it did.
func RetryAfter(err error) time.Duration {
	var e *Error
	if errors.As(err, &e) {
		return e.RetryAfter
	}
	return 0
}

// Request is one call. Idempotent allows automatic retries.
type Request struct {
	Op          string
	Method      string
	URL         string
	Header      http.Header
	Body        []byte
	ContentType string
	Idempotent  bool
}

// Response is a fully read reply with status below 400.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Client sends requests for one service.
type Client struct {
	Service   string
	UserAgent string
	// Classify may override the default classification of a status >= 400.
	Classify func(status int, code string, h http.Header, e *Error)
	// Gate, when set, paces requests before they are sent.
	Gate func(ctx context.Context, method string) error

	http     *http.Client
	attempts int
	Sleep    func(ctx context.Context, d time.Duration) error
}

const maxBody = 32 << 20

// New builds a client with the given per-request timeout.
func New(service, userAgent string, timeout time.Duration) *Client {
	return &Client{
		Service:   service,
		UserAgent: userAgent,
		attempts:  4,
		Sleep:     Sleep,
		http: &http.Client{
			Timeout: timeout,
			// Redirects are never followed: they could carry credentials to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Sleep waits for d or until ctx ends.
func Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Do sends the request, retrying transient failures when it is idempotent.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	for attempt := 1; ; attempt++ {
		resp, err := c.once(ctx, r)
		if err == nil {
			return resp, nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s %s: %w", c.Service, r.Op, ctx.Err())
		}
		transient := IsKind(err, Network) || IsKind(err, Server) || IsKind(err, RateLimited)
		wait := Backoff(attempt, time.Second, 30*time.Second)
		if ra := RetryAfter(err); ra > wait {
			wait = ra
		}
		if !r.Idempotent || !transient || attempt >= c.attempts || wait > time.Minute {
			return nil, err
		}
		if err := c.Sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// Backoff is exponential with jitter: between half and all of base*2^(n-1), capped.
func Backoff(n int, base, limit time.Duration) time.Duration {
	d := limit
	if n < 20 {
		d = min(base<<(n-1), limit)
	}
	return d/2 + rand.N(d/2+1)
}

func (c *Client) once(ctx context.Context, r Request) (*Response, error) {
	if c.Gate != nil {
		if err := c.Gate(ctx, r.Method); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, bytes.NewReader(r.Body))
	if err != nil {
		return nil, &Error{Service: c.Service, Op: r.Op, Kind: Invalid, Err: errors.New("requisição inválida")}
	}
	for k, v := range r.Header {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")
	if r.ContentType != "" {
		req.Header.Set("Content-Type", r.ContentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL
		}
		return nil, &Error{Service: c.Service, Op: r.Op, Kind: Network, Err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, &Error{Service: c.Service, Op: r.Op, Kind: Network, Status: resp.StatusCode, Err: errors.New("corpo interrompido")}
	}
	if len(body) > maxBody {
		return nil, &Error{Service: c.Service, Op: r.Op, Kind: Contract, Status: resp.StatusCode, Err: errors.New("resposta grande demais")}
	}
	if resp.StatusCode >= 400 {
		return nil, c.failure(r.Op, resp, body)
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
}

var safeCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

func (c *Client) failure(op string, resp *http.Response, body []byte) error {
	var envelope struct {
		Error     any `json:"error"`
		ErrorCode any `json:"error_code"`
		Code      any `json:"code"`
	}
	_ = json.Unmarshal(body, &envelope) // non-JSON error pages simply have no code
	code := ""
	for _, v := range []any{envelope.Error, envelope.ErrorCode, envelope.Code} {
		if s, ok := v.(string); ok && safeCode.MatchString(s) {
			code = s
			break
		}
	}
	e := &Error{Service: c.Service, Op: op, Status: resp.StatusCode, Code: code}
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		e.RetryAfter = time.Duration(n) * time.Second
	}
	switch s := resp.StatusCode; {
	case s == 401:
		e.Kind = Auth
	case s == 403:
		e.Kind = Forbidden
	case s == 408 || s >= 500:
		e.Kind = Server
	case s == 429:
		e.Kind = RateLimited
	default:
		e.Kind = Invalid
	}
	if c.Classify != nil {
		c.Classify(resp.StatusCode, code, resp.Header, e)
	}
	return e
}

// ContractError reports a response that does not match the documented shape.
func (c *Client) ContractError(op, detail string) error {
	return &Error{Service: c.Service, Op: op, Kind: Contract, Err: errors.New(detail)}
}

// Decode parses a JSON body. The parser's message is dropped because it can
// quote response data.
func (c *Client) Decode(op string, body []byte, into any) error {
	if err := json.Unmarshal(body, into); err != nil {
		return c.ContractError(op, "JSON fora do formato esperado")
	}
	return nil
}
