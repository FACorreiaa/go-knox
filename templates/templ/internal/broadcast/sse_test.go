package broadcast_test

import (
	"strings"
	"testing"

	"app/internal/broadcast"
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
