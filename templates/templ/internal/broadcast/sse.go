package broadcast

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// lineBreaks turns every SSE line ending (CRLF, CR, LF) into LF.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// WriteEvent writes m as one server-sent event frame in a single Write: its
// id, event, one data line per line of Data and a blank line. An empty Data
// still writes one empty data line, since browsers drop events with an
// empty data buffer. m.Event must not contain CR or LF (Send and SendTx
// reject such events).
func WriteEvent(w io.Writer, m Message) error {
	var b bytes.Buffer
	b.WriteString("id: ")
	b.WriteString(strconv.FormatInt(m.ID, 10))
	b.WriteString("\nevent: ")
	b.WriteString(m.Event)
	b.WriteByte('\n')
	for line := range strings.SplitSeq(lineBreaks.Replace(m.Data), "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	_, err := w.Write(b.Bytes())
	return err
}

// WriteComment writes a comment frame, ": text" and a blank line, which
// clients ignore. text must not contain CR or LF.
func WriteComment(w io.Writer, text string) error {
	_, err := io.WriteString(w, ": "+text+"\n\n")
	return err
}

// WriteReset writes the reset event: the client's cursor cannot be replayed
// from, so it should reload its state. Data is non-empty, or browsers drop
// the event.
func WriteReset(w io.Writer) error {
	_, err := io.WriteString(w, "event: reset\ndata: reset\n\n")
	return err
}

// WriteRetry sets how long the client waits before reconnecting, in whole
// milliseconds. EventSource keeps the value for every later reconnect, not
// only the next one.
func WriteRetry(w io.Writer, d time.Duration) error {
	_, err := io.WriteString(w, "retry: "+strconv.FormatInt(d.Milliseconds(), 10)+"\n\n")
	return err
}

// ErrBadCursor is returned by ParseCursor for a cursor that is not a
// non-negative int64.
var ErrBadCursor = errors.New("broadcast: last event id must be a non-negative integer")

// ParseCursor reads the replay cursor from the Last-Event-ID header and the
// last_event_id query parameter. ok is false when neither is set (no
// replay, live only). When both are set the cursor is the larger: ids are
// monotonic, so it is the newer one. A browser keeps the page's static
// query on every reconnect and sends the id it last saw in the header.
// Either one malformed is ErrBadCursor.
func ParseCursor(header, query string) (last int64, ok bool, err error) {
	for _, raw := range []string{header, query} {
		if raw == "" {
			continue
		}
		// Base 10, at most 63 bits: exactly the non-negative int64s, no sign.
		n, err := strconv.ParseUint(raw, 10, 63)
		if err != nil {
			return 0, false, ErrBadCursor
		}
		last, ok = max(last, int64(n)), true
	}
	return last, ok, nil
}

// CursorState reports whether a client whose last seen id is last must get
// a reset instead of a replay. Ids are global: with oldest the lowest id
// still stored (or the next id when none are) and seqLast the sequence's
// last value, last > 0 resets iff rows after it were pruned
// (last+1 < oldest) or it was never issued here (last > seqLast, e.g. a
// cursor from before migrate:fresh). A cursor of 0 never resets.
func CursorState(ctx context.Context, db *pgxpool.Pool, last int64) (reset bool, err error) {
	if last == 0 {
		return false, nil
	}
	var oldest, seqLast int64
	err = db.QueryRow(ctx, `SELECT coalesce((SELECT min(id) FROM broadcasts), q.last + 1), q.last
		FROM (SELECT coalesce(pg_sequence_last_value('broadcasts_id_seq'), 0) AS last) q`).Scan(&oldest, &seqLast)
	if err != nil {
		return false, fmt.Errorf("broadcast: cursor state: %w", err)
	}
	return last+1 < oldest || last > seqLast, nil
}

// Replay returns up to limit messages on channels with id after after, in
// id order.
func Replay(ctx context.Context, db *pgxpool.Pool, channels []string, after int64, limit int) ([]Message, error) {
	rows, err := db.Query(ctx, `SELECT id, channel, event, data FROM broadcasts
		WHERE channel = ANY($1) AND id > $2 ORDER BY id LIMIT $3`, channels, after, limit)
	if err != nil {
		return nil, fmt.Errorf("broadcast: replay: %w", err)
	}
	msgs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Message])
	if err != nil {
		return nil, fmt.Errorf("broadcast: replay: %w", err)
	}
	return msgs, nil
}
