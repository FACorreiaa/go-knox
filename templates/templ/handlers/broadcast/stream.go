// Package broadcast serves broadcast channels as server-sent event streams.
package broadcast

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/jackc/pgx/v5"
	"github.com/labstack/echo/v5"

	"app/internal/auth"
	bcast "app/internal/broadcast"
	"app/models"
	"app/services"
)

// maxChannels is how many distinct channels one stream may subscribe to.
const maxChannels = 20

// reconnectDelay is the retry every stream starts with. EventSource keeps a
// retry for the rest of its life, so the retry: 0 that ends a full replay
// page would otherwise make every later reconnect immediate: a tight loop
// while the database is down.
const reconnectDelay = 3 * time.Second

// replayPage is how many missed messages one connection replays; a client
// further behind reconnects at once for the next page.
const replayPage = 500

// Stream subscribes to ?channels=a,b,... and streams their messages as
// server-sent events. Guests may subscribe to public channels. A client
// with a cursor (Last-Event-ID or ?last_event_id=) first gets what it
// missed on its channels, or a reset event if some of that was pruned. A
// session stream ends when its session is logged out or expires or the
// user's session_version changes, and a token stream when its token is
// revoked or expires, checked at every heartbeat. After connecting it
// never touches the session.
func Stream(s *services.Services) echo.HandlerFunc {
	return func(c *echo.Context) error {
		channels, ok := parseChannels(c.QueryParam("channels"))
		if !ok {
			return echo.NewHTTPError(http.StatusBadRequest, "The channels parameter must list 1 to 20 channels.")
		}
		last, hasCursor, err := bcast.ParseCursor(c.Request().Header.Get("Last-Event-ID"), c.QueryParam("last_event_id"))
		if err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "The last event id must be a non-negative integer.")
		}
		ctx := c.Request().Context()
		u, _ := models.CurrentUser(ctx)
		for _, ch := range channels {
			if !s.Channels.Authorize(ctx, u, ch) {
				return echo.NewHTTPError(http.StatusForbidden, "This action is unauthorized.")
			}
		}
		if s.Hub == nil {
			return echo.NewHTTPError(http.StatusServiceUnavailable, "Broadcasting is not running.")
		}
		still := stillAuthorised(s, ctx, u)

		// Subscribe before replaying, so nothing committed in between is
		// lost; live then drops what replay already sent.
		sub := s.Hub.Subscribe(channels)
		defer sub.Close()

		w := c.Response()
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
		w.WriteHeader(http.StatusOK) // the session, if any, is committed here, once
		rc := http.NewResponseController(w)
		if bcast.WriteRetry(w, reconnectDelay) != nil || rc.Flush() != nil {
			return nil
		}

		var lastSent int64
		if hasCursor {
			var more bool
			lastSent, more, err = replay(ctx, s, w, channels, last)
			if err != nil {
				if ctx.Err() == nil {
					s.Log.Warn("broadcast stream: replay failed; closing", "err", err)
				}
				return nil
			}
			if rc.Flush() != nil || more {
				return nil
			}
		}

		// Positive: config.Load rejects anything else.
		live(ctx, s, w, rc, sub, s.Config.BroadcastHeartbeat, still, lastSent)
		// Headers are sent: whatever ended the stream, there is no error
		// response left to write. The client reconnects.
		return nil
	}
}

// parseChannels splits a comma-separated list, trimming names and dropping
// empty ones and duplicates. ok is false unless 1 to maxChannels remain.
func parseChannels(raw string) ([]string, bool) {
	seen := map[string]bool{}
	var out []string
	for name := range strings.SplitSeq(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) > maxChannels {
			return nil, false
		}
	}
	return out, len(out) > 0
}

// stillAuthorised returns the check run at every heartbeat: a token stream
// needs its token active, a session stream its session still in the store
// and unexpired (logout deletes it) and its user's session_version
// unchanged since connect. The session check reads the store directly, so
// it never renews, touches or commits the session. A guest stream has
// nothing to lose.
func stillAuthorised(s *services.Services, ctx context.Context, u *models.User) func(context.Context) (bool, error) {
	if t, ok := auth.CurrentToken(ctx); ok {
		return func(ctx context.Context) (bool, error) { return models.TokenActive(ctx, s.DB, t.ID) }
	}
	if u != nil {
		id, version := u.ID, u.SessionVersion
		token := s.Sessions.Token(ctx)
		return func(ctx context.Context) (bool, error) {
			if ok, err := sessionExists(ctx, s.Sessions.Store, token); !ok || err != nil {
				return false, err
			}
			v, err := models.SessionVersionOf(ctx, s.DB, id)
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			return err == nil && v == version, err
		}
	}
	return func(context.Context) (bool, error) { return true, nil }
}

// sessionExists reports whether token names a stored, unexpired session.
// Stores report a missing and an expired session alike as not found.
func sessionExists(ctx context.Context, store scs.Store, token string) (bool, error) {
	if token == "" {
		return false, nil
	}
	var found bool
	var err error
	if cs, ok := store.(scs.CtxStore); ok {
		_, found, err = cs.FindCtx(ctx, token)
	} else {
		_, found, err = store.Find(token)
	}
	return found, err
}

// replay writes what the client missed after last on channels: a reset
// event if part of that was pruned or the cursor was never issued here
// (bcast.CursorState; lastSent is then 0: live delivers everything), else up to
// replayPage messages. lastSent is the highest id the client now has: the
// last one replayed, or the cursor itself when nothing was. The cursor
// counts because the client already has every id up to it, and the hub may
// still deliver some of those live after the subscribe. If more is true it
// also wrote retry: 0 and the stream should end, so the client reconnects
// for the next page.
func replay(ctx context.Context, s *services.Services, w http.ResponseWriter,
	channels []string, last int64) (lastSent int64, more bool, err error) {
	reset, err := bcast.CursorState(ctx, s.DB, channels, last)
	if err != nil {
		return 0, false, err
	}
	if reset {
		return 0, false, bcast.WriteReset(w)
	}
	page, err := bcast.Replay(ctx, s.DB, channels, last, replayPage+1)
	if err != nil {
		return 0, false, err
	}
	more = len(page) > replayPage
	lastSent = last
	for _, m := range page[:min(len(page), replayPage)] {
		if err := bcast.WriteEvent(w, m); err != nil {
			return 0, false, err
		}
		lastSent = m.ID
	}
	if more {
		// Immediately, for this reconnect only: the next stream's first
		// frame sets reconnectDelay again.
		return lastSent, true, bcast.WriteRetry(w, 0)
	}
	return lastSent, false, nil
}

// live writes each message of sub as it arrives and a ping at every
// heartbeat, skipping any with an id up to lastSent (already replayed),
// until the subscription ends (hub stopped, slow reader), the
// client goes away, a write fails or still reports false.
func live(ctx context.Context, s *services.Services, w http.ResponseWriter, rc *http.ResponseController,
	sub *bcast.Subscription, heartbeat time.Duration, still func(context.Context) (bool, error), lastSent int64) {
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-sub.C():
			if !ok {
				return
			}
			if m.ID <= lastSent {
				continue
			}
			if bcast.WriteEvent(w, m) != nil || rc.Flush() != nil {
				return
			}
		case <-ticker.C:
			if bcast.WriteComment(w, "ping") != nil || rc.Flush() != nil {
				return
			}
			// A recheck gets one heartbeat: a stalled database must not hold
			// the stream (and hub shutdown) open; the client reconnects.
			checkCtx, cancel := context.WithTimeout(ctx, heartbeat)
			ok, err := still(checkCtx)
			cancel()
			if err != nil && ctx.Err() == nil {
				s.Log.Warn("broadcast stream: recheck failed; closing", "err", err)
			}
			if !ok {
				return
			}
		}
	}
}
