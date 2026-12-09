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

func TestCursorState(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)

	check := func(last int64, want bool) {
		t.Helper()
		got, err := broadcast.CursorState(ctx, db, last)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("CursorState(%d) = %v, want %v", last, got, want)
		}
	}

	// Empty table, sequence never used: any cursor > 0 is from elsewhere.
	check(0, false)
	check(1, true)

	ids := publish(t, db, "a", 4) // 1..4
	check(0, false)
	check(ids[0], false)
	check(ids[3], false)
	check(ids[3]+1, true) // ahead of the sequence

	// Prune 1..2, as Prune does: everything below min(id) is gone.
	if _, err := db.Exec(ctx, `DELETE FROM broadcasts WHERE id <= $1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	check(0, false)      // 0 never resets
	check(ids[0], true)  // id 2 was pruned
	check(ids[1], false) // next is 3, still there
	check(ids[3], false)

	// Everything pruned: oldest is seqLast+1.
	if _, err := db.Exec(ctx, `DELETE FROM broadcasts`); err != nil {
		t.Fatal(err)
	}
	check(ids[2], true)
	check(ids[3], false)
	check(ids[3]+1, true)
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
