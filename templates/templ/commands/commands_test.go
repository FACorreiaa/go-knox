package commands

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

type fake struct {
	name  string
	calls *[][]string
}

func (f fake) Name() string        { return f.name }
func (f fake) Description() string { return "fake " + f.name }
func (f fake) Run(_ context.Context, args []string) error {
	*f.calls = append(*f.calls, args)
	return nil
}

func TestDispatchDefaultsToServe(t *testing.T) {
	var calls [][]string
	err := Dispatch(context.Background(), []Command{fake{"serve", &calls}}, nil, &bytes.Buffer{})
	if err != nil || len(calls) != 1 {
		t.Fatalf("err=%v calls=%v", err, calls)
	}
}

func TestDispatchPassesArgs(t *testing.T) {
	var calls [][]string
	err := Dispatch(context.Background(), []Command{fake{"x", &calls}}, []string{"x", "a", "b"}, &bytes.Buffer{})
	if err != nil || len(calls) != 1 || strings.Join(calls[0], ",") != "a,b" {
		t.Fatalf("err=%v calls=%v", err, calls)
	}
}

func TestDispatchUnknown(t *testing.T) {
	err := Dispatch(context.Background(), nil, []string{"nope"}, &bytes.Buffer{})
	if err == nil || err.Error() != `unknown command "nope"` {
		t.Fatalf("got %v", err)
	}
}

func TestDispatchList(t *testing.T) {
	var out bytes.Buffer
	var calls [][]string
	all := []Command{fake{"zeta", &calls}, &Inspire{}}
	if err := Dispatch(context.Background(), all, []string{"list"}, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "inspire") || strings.Index(s, "inspire") > strings.Index(s, "zeta") {
		t.Fatalf("bad list: %q", s)
	}
}
