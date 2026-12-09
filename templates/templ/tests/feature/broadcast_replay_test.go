package feature_test

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"app/internal/broadcast"
	"app/services"
	"app/tests"
)

// replayClient is streamClient with the public test channels c, quiet and
// busy registered.
func replayClient(t *testing.T) (*tests.Client, *services.Services) {
	t.Helper()
	var svc *services.Services
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		svc = s
		for _, ch := range []string{"c", "quiet", "busy"} {
			s.Channels.Public(ch)
		}
	}))
	return c, svc
}

// syncHub returns once the hub has delivered every row committed so far: it
// delivers in id order, so a probe published now arriving proves it.
func syncHub(t *testing.T, s *services.Services) {
	t.Helper()
	sub := s.Hub.Subscribe([]string{"hubsync"})
	defer sub.Close()
	send(t, s, "hubsync", "probe", "")
	select {
	case <-sub.C():
	case <-time.After(2 * time.Second):
		t.Fatal("hub did not deliver the probe within 2s")
	}
}

// pruneThrough backdates every row up to id past retention and runs
// broadcast.Prune, as broadcasts:prune would.
func pruneThrough(t *testing.T, s *services.Services, id int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.DB.Exec(ctx, `UPDATE broadcasts SET created_at = now() - interval '2 hours' WHERE id <= $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := broadcast.Prune(ctx, s.DB, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func idOf(t *testing.T, ev tests.Event) int64 {
	t.Helper()
	id, err := strconv.ParseInt(ev.ID, 10, 64)
	if err != nil {
		t.Fatalf("event %+v: bad id: %v", ev, err)
	}
	return id
}

func wantID(t *testing.T, ev tests.Event, id int64) {
	t.Helper()
	if ev.ID != strconv.FormatInt(id, 10) {
		t.Fatalf("event = %+v, want id %d", ev, id)
	}
}

func TestReplayWithHeader(t *testing.T) {
	c, s := replayClient(t)
	id1 := send(t, s, "c", "e", "one")
	id2 := send(t, s, "c", "e", "two")
	id3 := send(t, s, "c", "e", "three")
	st := c.WithHeader("Last-Event-ID", itoa(id1)).Stream("/broadcast?channels=c")
	ev := nextEvent(t, st)
	if ev != (tests.Event{ID: itoa(id2), Event: "e", Data: "two"}) {
		t.Fatalf("first replayed = %+v", ev)
	}
	wantID(t, nextEvent(t, st), id3)
	id4 := send(t, s, "c", "e", "four")
	wantID(t, nextEvent(t, st), id4)
}

func TestReplayWithQuery(t *testing.T) {
	c, s := replayClient(t)
	id1 := send(t, s, "c", "e", "one")
	id2 := send(t, s, "c", "e", "two")
	id3 := send(t, s, "c", "e", "three")
	st := c.Stream("/broadcast?channels=c&last_event_id=" + itoa(id1))
	wantID(t, nextEvent(t, st), id2)
	wantID(t, nextEvent(t, st), id3)
	id4 := send(t, s, "c", "e", "four")
	wantID(t, nextEvent(t, st), id4)
}

func TestReplayCursorIsLargerOfHeaderAndQuery(t *testing.T) {
	c, s := replayClient(t)
	id1 := send(t, s, "c", "e", "one")
	id2 := send(t, s, "c", "e", "two")
	id3 := send(t, s, "c", "e", "three")
	for name, tc := range map[string]struct{ header, query int64 }{
		"header newer": {id2, id1},
		"query newer":  {id1, id2},
	} {
		st := c.WithHeader("Last-Event-ID", itoa(tc.header)).
			Stream("/broadcast?channels=c&last_event_id=" + itoa(tc.query))
		if ev := nextEvent(t, st); ev.ID != itoa(id3) {
			t.Errorf("%s: first event = %+v, want id %d", name, ev, id3)
		}
	}
}

func TestReplayBadCursor400(t *testing.T) {
	c, _ := replayClient(t)
	for name, cl := range map[string]*tests.Client{
		"query abc":           c,
		"header -1":           c.WithHeader("Last-Event-ID", "-1"),
		"bad query, good hdr": c.WithHeader("Last-Event-ID", "1"),
		"bad hdr, good query": c.WithHeader("Last-Event-ID", "x"),
	} {
		path := "/broadcast?channels=c"
		switch name {
		case "header -1":
		case "bad hdr, good query":
			path += "&last_event_id=1"
		default:
			path += "&last_event_id=abc"
		}
		if got := cl.StreamStatus(path); got != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, got)
		}
	}
	if got := c.StreamStatus("/broadcast?channels=c&last_event_id=99999999999999999999"); got != http.StatusBadRequest {
		t.Errorf("overflow: status %d, want 400", got)
	}
}

func TestStreamWithoutCursorDoesNotReplay(t *testing.T) {
	c, s := replayClient(t)
	send(t, s, "c", "e", "old")
	syncHub(t, s) // so the old row cannot reach the stream live
	st := c.Stream("/broadcast?channels=c")
	id := send(t, s, "c", "e", "new")
	wantID(t, nextEvent(t, st), id)
}

func TestHandoffNoDuplicate(t *testing.T) {
	c, s := replayClient(t)
	const n = 5
	ctx := context.Background()
	// Row 1 is already past the hub when the stream subscribes: only replay
	// can deliver it.
	send(t, s, "c", "e", "0")
	syncHub(t, s)
	// Row 2 is committed without a NOTIFY: replay sees it, and the hub
	// delivers it live too at the next notification (row 3's), after the
	// stream subscribed. Live must drop it.
	if _, err := s.DB.Exec(ctx, `INSERT INTO broadcasts (channel, event, data) VALUES ('c', 'e', '1')`); err != nil {
		t.Fatal(err)
	}
	// The stream has subscribed once its headers arrive; its replay runs
	// after that, while rows 3..5 are published.
	st := c.Stream("/broadcast?channels=c&last_event_id=0")
	errc := make(chan error, 1)
	go func() {
		defer close(errc)
		for i := 2; i < n; i++ {
			if err := s.Broadcast.To("c").Send(ctx, "e", strconv.Itoa(i)); err != nil {
				errc <- err
				return
			}
		}
	}()
	var got []int64
	for len(got) < n {
		got = append(got, idOf(t, nextEvent(t, st)))
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	rows, err := s.DB.Query(ctx, `SELECT id FROM broadcasts WHERE channel = 'c' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	want, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v (each once, in order)", got, want)
	}
	if ev, ok := st.Next(200 * time.Millisecond); ok {
		t.Fatalf("extra frame after the last id: %+v", ev)
	}
}

// TestStreamRetryFrames: every stream first sets a 3s reconnect delay,
// which EventSource keeps for later reconnects; only a full replay page
// ends with retry: 0, for an immediate reconnect to the next page.
func TestStreamRetryFrames(t *testing.T) {
	c, s := replayClient(t)
	firstFrame(t, c.Stream("/broadcast?channels=c"), preamble)

	var last int64
	for range 501 {
		last = send(t, s, "c", "e", "x")
	}
	st := c.Stream("/broadcast?channels=c&last_event_id=0")
	firstFrame(t, st, preamble)
	var ev tests.Event
	for n := 0; n <= 500; n++ {
		var ok bool
		if ev, ok = st.Next(2 * time.Second); !ok {
			t.Fatalf("stream ended after %d frames", n)
		}
	}
	if ev != (tests.Event{Retry: "0"}) {
		t.Fatalf("frame after 500 events = %+v, want retry: 0", ev)
	}
	if !st.Closed(time.Second) {
		t.Fatal("stream open after retry: 0")
	}
	// The next page, short, starts with the preamble too and goes live.
	st = c.WithHeader("Last-Event-ID", itoa(last-1)).Stream("/broadcast?channels=c")
	firstFrame(t, st, preamble)
	wantID(t, nextEvent(t, st), last)
}

func TestReplayPagesOver500(t *testing.T) {
	c, s := replayClient(t)
	const total = 1203
	want := make([]int64, 0, total)
	for range total {
		want = append(want, send(t, s, "c", "e", "x"))
	}
	syncHub(t, s) // a lagging hub would deliver the backlog live and drop the stream as slow

	var got []int64
	cursor := int64(0)
	pages := 0
	for len(got) < total {
		if pages++; pages > 5 {
			t.Fatalf("%d ids after %d pages, want %d in 3", len(got), pages-1, total)
		}
		st := c.Stream("/broadcast?channels=c&last_event_id=" + itoa(cursor))
		n := 0
		for len(got) < total {
			ev := nextEvent(t, st)
			if ev.Retry != "" {
				if ev.Retry != "0" || ev.ID != "" || ev.Event != "" {
					t.Fatalf("page %d: bad retry frame %+v", pages, ev)
				}
				if n != 500 {
					t.Fatalf("page %d: retry after %d events, want 500", pages, n)
				}
				if !st.Closed(time.Second) {
					t.Fatalf("page %d: stream open after retry", pages)
				}
				break
			}
			if n++; n > 500 {
				t.Fatalf("page %d: more than 500 events", pages)
			}
			cursor = idOf(t, ev)
			got = append(got, cursor)
		}
		if len(got) == total {
			// The last, short page goes live.
			if n != total%500 {
				t.Fatalf("last page had %d events, want %d", n, total%500)
			}
			id := send(t, s, "c", "e", "live")
			wantID(t, nextEvent(t, st), id)
		}
	}
	if pages != 3 {
		t.Errorf("pages = %d, want 3", pages)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("replayed %d ids, not the %d published in order", len(got), len(want))
	}
}

// TestReplayBrowserReconnectKeepsStaticQuery is what a browser does: the
// page renders a fixed ?last_event_id=0 and EventSource reconnects to the
// same URL, adding Last-Event-ID: <last id seen>. The header, the newer
// cursor, must win, or every reconnect would replay page 1 again.
func TestReplayBrowserReconnectKeepsStaticQuery(t *testing.T) {
	c, s := replayClient(t)
	const total = 1203
	want := make([]int64, 0, total)
	for range total {
		want = append(want, send(t, s, "c", "e", "x"))
	}
	syncHub(t, s)

	const path = "/broadcast?channels=c&last_event_id=0"
	var got []int64
	st := c.Stream(path) // the first connect has no Last-Event-ID
	for conns := 1; len(got) < total; conns++ {
		if conns > 1 {
			if conns > 5 {
				t.Fatalf("%d ids after %d connections, want %d in 3", len(got), conns-1, total)
			}
			st = c.WithHeader("Last-Event-ID", itoa(got[len(got)-1])).Stream(path)
		}
		for n := 0; len(got) < total; n++ {
			ev := nextEvent(t, st)
			if ev.Retry == "0" {
				if !st.Closed(time.Second) {
					t.Fatalf("connection %d: open after retry", conns)
				}
				break
			}
			if n == 500 {
				t.Fatalf("connection %d: more than 500 events", conns)
			}
			got = append(got, idOf(t, ev))
		}
		if len(got) == total && conns != 3 {
			t.Errorf("connections = %d, want 3", conns)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %d ids, not the %d published, each once, in order", len(got), len(want))
	}
	id := send(t, s, "c", "e", "live")
	wantID(t, nextEvent(t, st), id)
}

func TestReplayPrunedCursorResets(t *testing.T) {
	c, s := replayClient(t)
	var ids []int64
	for range 4 {
		ids = append(ids, send(t, s, "c", "e", "x"))
	}
	pruneThrough(t, s, ids[2])
	syncHub(t, s)
	st := c.Stream("/broadcast?channels=c&last_event_id=" + itoa(ids[0]))
	firstFrame(t, st, preamble)
	firstFrame(t, st, tests.Event{Event: "reset", Data: "reset"})
	id := send(t, s, "c", "e", "live")
	wantID(t, nextEvent(t, st), id)
}

func TestReplayCursorZeroNeverResets(t *testing.T) {
	c, s := replayClient(t)
	var ids []int64
	for range 3 {
		ids = append(ids, send(t, s, "c", "e", "x"))
	}
	pruneThrough(t, s, ids[0])
	st := c.Stream("/broadcast?channels=c&last_event_id=0")
	wantID(t, nextEvent(t, st), ids[1])
	wantID(t, nextEvent(t, st), ids[2])
}

func TestReplayQuietChannelNoReset(t *testing.T) {
	c, s := replayClient(t)
	quiet := send(t, s, "quiet", "e", "x")
	for range 50 {
		send(t, s, "busy", "e", "x")
	}
	st := c.Stream("/broadcast?channels=quiet&last_event_id=" + itoa(quiet))
	id := send(t, s, "quiet", "e", "live")
	wantID(t, nextEvent(t, st), id)
}

// An idle dashboard: its cursor is the global last id, its own channel
// stays quiet, and other traffic is pruned past the cursor. It missed
// nothing, so a reconnect replays instead of resetting.
func TestReplayIdleCursorSurvivesOtherChannelPrune(t *testing.T) {
	c, s := replayClient(t)
	send(t, s, "quiet", "e", "x")
	cursor := send(t, s, "busy", "e", "x")
	var last int64
	for range 3 {
		last = send(t, s, "busy", "e", "x")
	}
	pruneThrough(t, s, last)
	syncHub(t, s)
	st := c.Stream("/broadcast?channels=quiet&last_event_id=" + itoa(cursor))
	firstFrame(t, st, preamble)
	id := send(t, s, "quiet", "e", "live")
	wantID(t, nextEvent(t, st), id)
}

// A quiet channel whose own unseen messages were pruned resets.
func TestReplayQuietChannelPrunedPastCursorResets(t *testing.T) {
	c, s := replayClient(t)
	cursor := send(t, s, "quiet", "e", "x")
	missed := send(t, s, "quiet", "e", "x")
	send(t, s, "busy", "e", "x")
	pruneThrough(t, s, missed)
	syncHub(t, s)
	st := c.Stream("/broadcast?channels=quiet&last_event_id=" + itoa(cursor))
	firstFrame(t, st, preamble)
	firstFrame(t, st, tests.Event{Event: "reset", Data: "reset"})
}

func TestReplayCursorAheadResets(t *testing.T) {
	c, s := replayClient(t)
	send(t, s, "c", "e", "x")
	last := send(t, s, "c", "e", "x")
	syncHub(t, s)
	// A cursor from another database (e.g. before migrate:fresh).
	st := c.Stream("/broadcast?channels=c&last_event_id=" + itoa(last+1000))
	firstFrame(t, st, preamble)
	firstFrame(t, st, tests.Event{Event: "reset", Data: "reset"})
	id := send(t, s, "c", "e", "live")
	wantID(t, nextEvent(t, st), id)
}
