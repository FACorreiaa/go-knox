package database

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestConnectUnreachable(t *testing.T) {
	start := time.Now()
	pool, err := Connect(context.Background(), "postgres://x:y@127.0.0.1:1/db?connect_timeout=2")
	if err == nil {
		pool.Close()
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "connect to database") {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v", d)
	}
}
