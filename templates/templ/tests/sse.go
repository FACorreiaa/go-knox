package tests

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

// connectTimeout bounds how long Stream and StreamStatus wait for headers.
const connectTimeout = 5 * time.Second

// sharedServer is the client's one httptest.Server, shared by its clones
// (which share the Echo instance).
type sharedServer struct {
	once sync.Once
	srv  *httptest.Server
}

// Server returns a real HTTP server over the client's Echo instance,
// started on first use and closed when the test ends. Event streams need
// it: they are read while the handler is still running. Add test routes
// (Echo, LoginAs) before first use; the router is not safe to change while
// the server runs.
func (c *Client) Server() *httptest.Server {
	c.srv.once.Do(func() {
		c.srv.srv = httptest.NewServer(c.e)
		// Report a redirect as is, like do, instead of following it.
		c.srv.srv.Client().CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		// Registered before any stream's cleanup, so it runs after them:
		// Close waits for running handlers, which end once their stream's
		// body is closed.
		c.t.Cleanup(c.srv.srv.Close)
	})
	return c.srv.srv
}

// Event is one parsed server-sent event frame. A frame of comment lines
// only has just Comment set.
type Event struct {
	ID, Event, Data, Comment, Retry string
}

// Stream is an open event stream.
type Stream struct {
	// Header holds the response headers.
	Header http.Header

	frames chan Event    // closed at EOF or read error
	done   chan struct{} // closed at cleanup; unblocks the reader
}

// open sends GET path to Server() with the client's headers and the jar's
// cookies. The response body stays open until cancel is called.
func (c *Client) open(path string) (*http.Response, context.CancelFunc) {
	c.t.Helper()
	srv := c.Server()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
	if err != nil {
		cancel()
		c.t.Fatalf("stream %s: %v", path, err)
	}
	// The jar is keyed by baseURL, as in do; the request goes to the server.
	jarURL, _ := url.Parse(baseURL + path)
	req.Host = jarURL.Host
	for k, vs := range c.headers {
		req.Header[k] = append([]string(nil), vs...)
	}
	for _, ck := range c.jar.Cookies(jarURL) {
		req.AddCookie(ck)
	}

	timer := time.AfterFunc(connectTimeout, cancel)
	res, err := srv.Client().Do(req)
	if !timer.Stop() && err == nil {
		err = errors.New("no headers within " + connectTimeout.String())
	}
	if err != nil {
		cancel()
		if res != nil {
			res.Body.Close()
		}
		c.t.Fatalf("stream %s: %v", path, err)
	}
	c.jar.SetCookies(jarURL, res.Cookies())
	return res, func() { cancel(); res.Body.Close() }
}

// StreamStatus sends the same request as Stream and returns the status,
// closing the response.
func (c *Client) StreamStatus(path string) int {
	c.t.Helper()
	res, closeRes := c.open(path)
	closeRes()
	return res.StatusCode
}

// Stream opens an event stream at path and fails the test unless the status
// is 200. The stream is closed when the test ends.
func (c *Client) Stream(path string) *Stream {
	c.t.Helper()
	res, closeRes := c.open(path)
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		closeRes()
		c.t.Fatalf("stream %s: status %d, want 200\n%s", path, res.StatusCode, b)
	}
	s := &Stream{Header: res.Header, frames: make(chan Event), done: make(chan struct{})}
	c.t.Cleanup(func() {
		close(s.done)
		closeRes()
	})
	go s.read(res.Body)
	return s
}

// read parses frames until EOF, an error or cleanup.
func (s *Stream) read(body io.Reader) {
	defer close(s.frames)
	r := bufio.NewReader(body)
	var ev Event
	var data []string
	var has bool // a field or comment was seen since the last frame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return // a partial frame at EOF is dropped, as browsers do
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			if !has {
				continue
			}
			ev.Data = strings.Join(data, "\n")
			select {
			case s.frames <- ev:
			case <-s.done:
				return
			}
			ev, data, has = Event{}, nil, false
			continue
		}
		has = true
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "":
			if ev.Comment != "" {
				ev.Comment += "\n"
			}
			ev.Comment += value
		case "id":
			ev.ID = value
		case "event":
			ev.Event = value
		case "data":
			data = append(data, value)
		case "retry":
			ev.Retry = value
		}
	}
}

// Next returns the next frame, or false if the stream ended or nothing
// arrived within timeout.
func (s *Stream) Next(timeout time.Duration) (Event, bool) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case ev, ok := <-s.frames:
		return ev, ok
	case <-timer.C:
		return Event{}, false
	}
}

// Closed reports whether the server ends the stream within timeout,
// discarding any frames that arrive first.
func (s *Stream) Closed(timeout time.Duration) bool {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case _, ok := <-s.frames:
			if !ok {
				return true
			}
		case <-timer.C:
			return false
		}
	}
}
