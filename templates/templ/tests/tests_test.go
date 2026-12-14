package tests_test

import (
	"context"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"app/config"
	"app/database/factories"
	"app/internal/broadcast"
	"app/jobs"
	"app/services"
	"app/tests"
)

// A table the app adds later is truncated too (with its identity reset),
// while the migration bookkeeping tables keep their rows.
func TestDBTruncatesEveryTable(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)
	if _, err := pool.Exec(ctx, `CREATE TABLE truncate_probe (id bigserial PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP TABLE IF EXISTS truncate_probe`) })

	t.Run("writes", func(t *testing.T) {
		if _, err := tests.DB(t).Exec(ctx, `INSERT INTO truncate_probe DEFAULT VALUES`); err != nil {
			t.Fatal(err)
		}
	})

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM truncate_probe`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("truncate_probe has %d rows after the test, want 0", n)
	}
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO truncate_probe DEFAULT VALUES RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Errorf("identity not restarted: id = %d", id)
	}
	for _, tbl := range []string{"goose_db_version", "river_migration"} {
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("%s was truncated", tbl)
		}
	}
}

// DBOS's system tables are emptied too, but its migration bookkeeping stays.
func TestTruncateClearsDBOS(t *testing.T) {
	ctx := context.Background()
	pool := tests.DB(t)

	t.Run("writes", func(t *testing.T) {
		if _, err := tests.DB(t).Exec(ctx, `INSERT INTO dbos.workflow_status (workflow_uuid, status, name) VALUES ('truncate-probe', 'SUCCESS', 'probe')`); err != nil {
			t.Fatal(err)
		}
	})

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM dbos.workflow_status`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("dbos.workflow_status has %d rows after the test, want 0", n)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM dbos.dbos_migrations`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Error("dbos.dbos_migrations was truncated")
	}
}

func TestDrainJobsRunsInsertedJobs(t *testing.T) {
	ctx := context.Background()
	c := tests.New(t)
	pool := tests.DB(t)
	ins, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ins.Insert(ctx, jobs.ExampleArgs{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.DrainJobs()
	var state string
	if err := pool.QueryRow(ctx, `SELECT state FROM river_job WHERE id = $1`, res.Job.ID).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "completed" {
		t.Fatalf("state = %q, want completed", state)
	}
}

// Workers get the client's own config, so WithServices changes reach them.
func TestDrainJobsUsesTheClientsConfig(t *testing.T) {
	ctx := context.Background()
	const name = "Drained Config App"
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		s.Config.AppName = name
		s.Config.AppURL = "http://drained.test"
	}))
	u, err := factories.CreateUser(ctx, tests.DB(t))
	if err != nil {
		t.Fatal(err)
	}
	ins, err := river.NewClient(riverpgxv5.New(tests.DB(t)), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ins.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: u.ID}, nil); err != nil {
		t.Fatal(err)
	}
	c.DrainJobs()
	sent := c.Mail().Sent()
	if len(sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sent))
	}
	if !strings.Contains(sent[0].Text, name) || !strings.Contains(sent[0].Text, "http://drained.test/verify-email/") {
		t.Fatalf("mail does not use the client's config:\n%s", sent[0].Text)
	}
}

// River stamps scheduled_at with the inserting process's clock, but runs a job
// only once the database's now() reaches it. A database clock behind the host
// (a Docker VM drifting under load) leaves a fresh job available but not yet
// due; DrainJobs must wait for it instead of reporting the queue drained.
func TestDrainJobsWaitsForAJobNotYetDueByTheDatabaseClock(t *testing.T) {
	ctx := context.Background()
	c := tests.New(t)
	u, err := factories.CreateUser(ctx, tests.DB(t))
	if err != nil {
		t.Fatal(err)
	}
	ins, err := river.NewClient(riverpgxv5.New(tests.DB(t)), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ins.Insert(ctx, jobs.SendVerificationEmailArgs{UserID: u.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tests.DB(t).Exec(ctx, `UPDATE river_job SET scheduled_at = now() + interval '1 second'`); err != nil {
		t.Fatal(err)
	}
	c.DrainJobs()
	if n := len(c.Mail().Sent()); n != 1 {
		t.Fatalf("sent %d messages, want 1", n)
	}
}

// tests.New starts a hub; StopHub ends its subscriptions, waits for it and
// may be called again before cleanup stops it too.
func TestClientStopHub(t *testing.T) {
	var svc *services.Services
	c := tests.New(t, tests.WithServices(func(s *services.Services) { svc = s }))
	if svc.Hub == nil {
		t.Fatal("tests.New did not start the hub")
	}
	sub := svc.Hub.Subscribe([]string{"c"})
	c.StopHub()
	c.StopHub()
	select {
	case _, ok := <-sub.C():
		if ok {
			t.Fatal("got a message, want the subscription closed")
		}
	default:
		t.Fatal("subscription still open after StopHub returned")
	}
	if sub.Err() != broadcast.ErrHubStopped {
		t.Fatalf("Err() = %v, want ErrHubStopped", sub.Err())
	}
}

func TestStartHubNeedsDatabase(t *testing.T) {
	s := services.New(config.Config{}, nil, nil, nil)
	defer s.Close()
	if err := s.StartHub(context.Background()); err == nil {
		t.Fatal("StartHub with no database returned nil")
	}
}
