package broadcast_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"app/internal/broadcast"
	"app/tests"
)

func TestSendInsertsRowPerChannelAndNotifies(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)

	conn, err := pgx.Connect(ctx, tests.DatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `LISTEN broadcasts`); err != nil {
		t.Fatal(err)
	}

	if err := broadcast.New(db, nil).To("a", "b").Send(ctx, "note", "hi"); err != nil {
		t.Fatal(err)
	}

	rows, err := db.Query(ctx, `SELECT id, channel, event, data FROM broadcasts ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowToStructByPos[broadcast.Message])
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Channel != "a" || got[1].Channel != "b" {
		t.Fatalf("rows = %+v, want channels a,b", got)
	}
	for _, m := range got {
		if m.Event != "note" || m.Data != "hi" {
			t.Fatalf("row = %+v", m)
		}
	}

	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := conn.WaitForNotification(waitCtx)
	if err != nil {
		t.Fatalf("no notification: %v", err)
	}
	if n.Payload != itoa(got[1].ID) {
		t.Fatalf("payload = %q, want %d", n.Payload, got[1].ID)
	}
	// Exactly one notification.
	shortCtx, cancel2 := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel2()
	if n, err := conn.WaitForNotification(shortCtx); err == nil {
		t.Fatalf("second notification %q", n.Payload)
	}
}

func itoa(n int64) string {
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestSendValidates(t *testing.T) {
	ctx := context.Background()
	b := broadcast.New(tests.DB(t), nil)
	if err := b.To().Send(ctx, "e", "x"); err == nil {
		t.Error("zero channels accepted")
	}
	if err := b.To("bad name").Send(ctx, "e", "x"); err == nil {
		t.Error("invalid channel accepted")
	}
	if err := b.To("a").Send(ctx, "", "x"); err == nil {
		t.Error("empty event accepted")
	}
	if err := b.To("a").Send(ctx, "a\nb", "x"); err == nil {
		t.Error("event with LF accepted")
	}
	if err := b.To("a").Send(ctx, "a\rb", "x"); err == nil {
		t.Error("event with CR accepted")
	}
	var n int
	if err := tests.DB(t).QueryRow(ctx, `SELECT count(*) FROM broadcasts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows = %d, err %v; want none", n, err)
	}
}

func TestValidName(t *testing.T) {
	ok := []string{"a", "chat.room-1", "A_b.c"}
	bad := []string{"", ".a", "a.", "a..b", "a b", "a:b", string(make([]byte, 101))}
	for _, s := range ok {
		if !broadcast.ValidName(s) {
			t.Errorf("%q rejected", s)
		}
	}
	long := make([]byte, 101)
	for i := range long {
		long[i] = 'a'
	}
	bad[len(bad)-1] = string(long)
	for _, s := range bad {
		if broadcast.ValidName(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestConcurrentPublishersCommitInIdOrder(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	b := broadcast.New(db, nil)

	var pub sync.WaitGroup
	for range 2 {
		pub.Add(1)
		go func() {
			defer pub.Done()
			for range 50 {
				if err := b.To("c").Send(ctx, "e", "d"); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}

	var seen []int64
	var last int64
	poll := func() {
		rows, err := db.Query(ctx, `SELECT id FROM broadcasts WHERE id > $1 ORDER BY id`, last)
		if err != nil {
			t.Error(err)
			return
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			t.Error(err)
			return
		}
		if len(ids) > 0 {
			seen = append(seen, ids...)
			last = ids[len(ids)-1]
		}
	}
	done := make(chan struct{})
	go func() { pub.Wait(); close(done) }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
			poll()
		}
	}
	poll()

	var all []int64
	rows, err := db.Query(ctx, `SELECT id FROM broadcasts ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	if all, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
		t.Fatal(err)
	}
	if len(all) != 100 || len(seen) != 100 {
		t.Fatalf("rows = %d, polled = %d, want 100 each", len(all), len(seen))
	}
	for i := range all {
		if all[i] != seen[i] {
			t.Fatalf("poller skipped ids: seen[%d] = %d, want %d", i, seen[i], all[i])
		}
	}
}

func TestPruneDeletesContiguousPrefix(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	for _, r := range []struct{ channel, age string }{
		{"c", "2 hours"}, {"d", "30 minutes"}, {"c", "2 hours"}, {"e", "0 seconds"},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO broadcasts (channel, event, data, created_at)
			VALUES ($1, 'e', 'd', now() - $2::interval)`, r.channel, r.age); err != nil {
			t.Fatal(err)
		}
	}
	// Watermarks from earlier prunes: c's is above anything deleted now.
	if _, err := db.Exec(ctx, `INSERT INTO broadcast_prunes (channel, max_id) VALUES ('c', 99), ('d', 1), ('x', 7)`); err != nil {
		t.Fatal(err)
	}
	n, err := broadcast.Prune(ctx, db, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("pruned %d, want 3", n)
	}
	var min, count int64
	if err := db.QueryRow(ctx, `SELECT min(id), count(*) FROM broadcasts`).Scan(&min, &count); err != nil {
		t.Fatal(err)
	}
	if count != 1 || min != 4 {
		t.Fatalf("left min id %d, count %d; want id 4 only", min, count)
	}
	last, err := broadcast.LastID(ctx, db)
	if err != nil || last != 4 {
		t.Fatalf("LastID = %d, %v", last, err)
	}

	// Each channel that lost rows keeps the highest id it lost, never lower.
	rows, err := db.Query(ctx, `SELECT channel || '=' || max_id FROM broadcast_prunes ORDER BY channel`)
	if err != nil {
		t.Fatal(err)
	}
	marks, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"c=99", "d=2", "x=7"}; !slices.Equal(marks, want) {
		t.Fatalf("watermarks = %v, want %v", marks, want)
	}

	// Nothing old enough: nothing deleted, no watermark moves.
	if n, err := broadcast.Prune(ctx, db, time.Hour); err != nil || n != 0 {
		t.Fatalf("second Prune = %d, %v; want 0", n, err)
	}
}

// A fresh watermark row is the highest id deleted on its channel.
func TestPruneRecordsWatermark(t *testing.T) {
	ctx := context.Background()
	db := tests.DB(t)
	for range 3 {
		if _, err := db.Exec(ctx, `INSERT INTO broadcasts (channel, event, data, created_at)
			VALUES ('c', 'e', 'd', now() - interval '2 hours')`); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := broadcast.Prune(ctx, db, time.Hour); err != nil {
		t.Fatal(err)
	}
	var mark int64
	if err := db.QueryRow(ctx, `SELECT max_id FROM broadcast_prunes WHERE channel = 'c'`).Scan(&mark); err != nil {
		t.Fatal(err)
	}
	if mark != 3 {
		t.Fatalf("watermark = %d, want 3", mark)
	}
}
