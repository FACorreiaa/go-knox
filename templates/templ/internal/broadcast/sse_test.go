package broadcast_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"app/internal/broadcast"
	"app/tests"
)

func TestWriteEventFraming(t *testing.T) {
	for _, tc := range []struct {
		data, want string
	}{
		{"a\nb\r\nc", "id: 5\nevent: e\ndata: a\ndata: b\ndata: c\n\n"},
		{"a\rb", "id: 5\nevent: e\ndata: a\ndata: b\n\n"},
		{"", "id: 5\nevent: e\ndata: \n\n"},
		{"a\n", "id: 5\nevent: e\ndata: a\ndata: \n\n"},
	} {
		var b strings.Builder
		if err := broadcast.WriteEvent(&b, broadcast.Message{ID: 5, Channel: "c", Event: "e", Data: tc.data}); err != nil {
			t.Fatal(err)
		}
		if b.String() != tc.want {
			t.Errorf("WriteEvent(Data %q) = %q, want %q", tc.data, b.String(), tc.want)
		}
	}
}

func TestWriteComment(t *testing.T) {
	var b strings.Builder
	if err := broadcast.WriteComment(&b, "ping"); err != nil {
		t.Fatal(err)
	}
	if b.String() != ": ping\n\n" {
		t.Fatalf("WriteComment = %q", b.String())
	}
}

func TestWriteResetAndRetry(t *testing.T) {
	var b strings.Builder
	if err := broadcast.WriteReset(&b); err != nil {
		t.Fatal(err)
	}
	if b.String() != "event: reset\ndata: reset\n\n" {
		t.Fatalf("WriteReset = %q", b.String())
	}
	for d, want := range map[time.Duration]string{0: "retry: 0\n\n", 3 * time.Second: "retry: 3000\n\n"} {
		b.Reset()
		if err := broadcast.WriteRetry(&b, d); err != nil {
			t.Fatal(err)
		}
		if b.String() != want {
			t.Errorf("WriteRetry(%v) = %q, want %q", d, b.String(), want)
		}
	}
}

func TestParseCursor(t *testing.T) {
	for _, tc := range []struct {
		header, query string
		last          int64
		ok, err       bool
	}{
		{"", "", 0, false, false},
		{"0", "", 0, true, false},
		{"42", "", 42, true, false},
		{"", "42", 42, true, false},
		// Both set: the larger, the newer (ids are monotonic).
		{"7", "42", 42, true, false},
		{"9", "3", 9, true, false},
		{"3", "9", 9, true, false},
		{"0", "0", 0, true, false},
		{"abc", "42", 0, false, true}, // either one malformed is an error
		{"x", "3", 0, false, true},
		{"42", "", 42, true, false},
		{"9223372036854775807", "", 9223372036854775807, true, false},
		{"abc", "", 0, false, true},
		{"", "abc", 0, false, true},
		{"42", "abc", 0, false, true}, // a bad query is not rescued by a good header
		{"-1", "", 0, false, true},
		{"", "-1", 0, false, true},
		{"+5", "", 0, false, true},
		{" 5", "", 0, false, true},
		{"1.5", "", 0, false, true},
		{"99999999999999999999", "", 0, false, true},
		{"9223372036854775808", "", 0, false, true},
	} {
		last, ok, err := broadcast.ParseCursor(tc.header, tc.query)
		if (err != nil) != tc.err || ok != tc.ok || last != tc.last {
			t.Errorf("ParseCursor(%q, %q) = %d, %v, %v; want %d, %v, err %v",
				tc.header, tc.query, last, ok, err, tc.last, tc.ok, tc.err)
		}
	}
}

// publish sends n messages to channel and returns their ids.
func publish(t *testing.T, db *pgxpool.Pool, channel string, n int) []int64 {
	t.Helper()
	ctx := context.Background()
	b := broadcast.New(db, nil)
	var ids []int64
	for range n {
		if err := b.To(channel).Send(ctx, "e", "d"); err != nil {
			t.Fatal(err)
		}
		id, err := broadcast.LastID(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

// pruneThrough backdates every row up to id past retention and prunes,
// as broadcasts:prune would: rows up to id go, the watermarks move.
func pruneThrough(t *testing.T, db *pgxpool.Pool, id int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Exec(ctx, `UPDATE broadcasts SET created_at = now() - interval '2 hours' WHERE id <= $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := broadcast.Prune(ctx, db, time.Hour); err != nil {
		t.Fatal(err)
	}
}

func checkCursor(t *testing.T, db *pgxpool.Pool, channels []string, last int64, want bool) {
	t.Helper()
	got, err := broadcast.CursorState(context.Background(), db, channels, last)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("CursorState(%v, %d) = %v, want %v", channels, last, got, want)
	}
}

func TestCursorState(t *testing.T) {
	db := tests.DB(t)
	a, b := []string{"a"}, []string{"b"}
	check := func(ch []string, last int64, want bool) {
		t.Helper()
		checkCursor(t, db, ch, last, want)
	}

	// Empty table, sequence never used: any cursor > 0 is from elsewhere.
	check(a, 0, false)
	check(a, 1, true)

	ids := publish(t, db, "a", 4) // 1..4
	check(a, 0, false)
	check(a, ids[0], false)
	check(a, ids[3], false)
	check(a, ids[3]+1, true) // ahead of the sequence

	pruneThrough(t, db, ids[1]) // 1..2 gone; a's watermark is 2
	check(a, 0, false)          // 0 never resets
	check(a, ids[0], true)      // id 2 on a was pruned
	check(a, ids[1], false)     // next is 3, still there
	check(a, ids[3], false)
	check(b, ids[0], false) // nothing on b was pruned
	check([]string{"b", "a"}, ids[0], true)

	pruneThrough(t, db, ids[3]) // everything gone
	check(a, ids[2], true)
	check(a, ids[3], false)
	check(a, ids[3]+1, true)
}

// An idle tab's cursor on a quiet channel stays valid however far pruning
// of other channels moves past it.
func TestCursorStateQuietChannelSurvivesOtherPrunes(t *testing.T) {
	db := tests.DB(t)
	quiet := publish(t, db, "quiet", 1)
	busy := publish(t, db, "busy", 3)
	cursor := busy[2] // the dashboard seeds the global last id
	busy = append(busy, publish(t, db, "busy", 3)...)
	pruneThrough(t, db, busy[4]) // quiet's own row and busy past the cursor
	checkCursor(t, db, []string{"quiet"}, cursor, false)
	checkCursor(t, db, []string{"quiet"}, quiet[0], false)
	checkCursor(t, db, []string{"busy"}, cursor, true)
	checkCursor(t, db, []string{"quiet", "busy"}, cursor, true)
}

// A quiet channel that is itself pruned past the cursor resets.
func TestCursorStateQuietChannelPrunedPastCursor(t *testing.T) {
	db := tests.DB(t)
	cursor := publish(t, db, "quiet", 1)[0]
	later := publish(t, db, "quiet", 1)[0]
	publish(t, db, "busy", 2)
	pruneThrough(t, db, later)
	checkCursor(t, db, []string{"quiet"}, cursor, true)
	checkCursor(t, db, []string{"quiet"}, later, false)
}

func TestReplay(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	a := publish(t, db, "a", 3)
	publish(t, db, "x", 2)
	c := publish(t, db, "c", 2)

	got, err := broadcast.Replay(ctx, db, []string{"a", "c"}, a[0], 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{a[1], a[2], c[0], c[1]}
	if len(got) != len(want) {
		t.Fatalf("Replay = %+v, want ids %v", got, want)
	}
	for i, m := range got {
		if m.ID != want[i] || m.Event != "e" || m.Data != "d" {
			t.Fatalf("Replay[%d] = %+v, want id %d", i, m, want[i])
		}
	}

	got, err = broadcast.Replay(ctx, db, []string{"a", "c"}, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != a[0] || got[1].ID != a[1] || got[0].Channel != "a" {
		t.Fatalf("Replay limit 2 = %+v", got)
	}
}

// A prune that lands between the cursor check and the replay must not cost
// the client messages: it gets either the messages or a reset.
func TestReplayAfterSurvivesPruneBetweenItsReads(t *testing.T) {
	db := tests.DB(t)
	ids := publish(t, db, "a", 3)
	broadcast.SetBeforeReplay(t, func() { pruneThrough(t, db, ids[2]) })
	reset, page, err := broadcast.ReplayAfter(context.Background(), db, []string{"a"}, ids[0], 10)
	if err != nil {
		t.Fatal(err)
	}
	if !reset && len(page) != 2 {
		t.Fatalf("no reset and %d of the 2 missed messages", len(page))
	}
}
