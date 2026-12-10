package workflows_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
	"app/workflows"
)

const (
	verifySubject   = "Verify your email address"
	reminderSubject = "Reminder: verify your email address"
)

// newClient builds a test client whose onboarding reminder fires after delay,
// and returns its services too.
func newClient(t *testing.T, delay time.Duration) (*tests.Client, *services.Services) {
	t.Helper()
	var svc *services.Services
	c := tests.New(t, tests.WithServices(func(s *services.Services) {
		s.Config.OnboardingReminderAfter = delay
		svc = s
	}))
	return c, svc
}

// The helpers take s.DB rather than calling tests.DB, which would register
// another truncation, run before the workers' shutdown.

func createUser(t *testing.T, s *services.Services, verified bool) *models.User {
	t.Helper()
	u, err := factories.CreateUser(context.Background(), s.DB, func(u *models.User) {
		if verified {
			now := time.Now()
			u.EmailVerifiedAt = &now
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// subjectsTo returns the sorted subjects of the mail sent to email.
func subjectsTo(c *tests.Client, email string) []string {
	var out []string
	for _, m := range c.Mail().Sent() {
		if m.To == email {
			out = append(out, m.Subject)
		}
	}
	slices.Sort(out)
	return out
}

// verificationJobs counts send_verification_email rows for userID, split by
// whether they are reminders.
func verificationJobs(t *testing.T, s *services.Services, userID int64) (first, reminders int) {
	t.Helper()
	err := s.DB.QueryRow(context.Background(), `SELECT
			count(*) FILTER (WHERE NOT coalesce((args->>'reminder')::boolean, false)),
			count(*) FILTER (WHERE coalesce((args->>'reminder')::boolean, false))
		FROM river_job WHERE kind = 'send_verification_email' AND (args->>'user_id')::bigint = $1`, userID).Scan(&first, &reminders)
	if err != nil {
		t.Fatal(err)
	}
	return first, reminders
}

// waitFor polls cond every 20ms and fails the test after 10s.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func startOnboarding(t *testing.T, s *services.Services, userID int64) {
	t.Helper()
	if err := workflows.StartOnboarding(s.Workflows, s.Config.WorkflowVersion, userID); err != nil {
		t.Fatalf("StartOnboarding: %v", err)
	}
}

func TestOnboardingRemindsUnverifiedUser(t *testing.T) {
	c, s := newClient(t, 200*time.Millisecond)
	c.StartWorkflows()
	u := createUser(t, s, false)

	startOnboarding(t, s, u.ID)
	status, res := tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))
	if status.Status != dbos.WorkflowStatusSuccess || !res.Reminded {
		t.Fatalf("status %s, result %+v; want SUCCESS, reminded", status.Status, res)
	}

	c.DrainJobs()
	got := subjectsTo(c, u.Email)
	if want := []string{reminderSubject, verifySubject}; !slices.Equal(got, want) {
		t.Fatalf("subjects %q, want %q", got, want)
	}
}

func TestOnboardingSkipsVerifiedUser(t *testing.T) {
	c, s := newClient(t, 200*time.Millisecond)
	c.StartWorkflows()
	u := createUser(t, s, true)

	startOnboarding(t, s, u.ID)
	status, res := tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))
	if status.Status != dbos.WorkflowStatusSuccess || res.Reminded {
		t.Fatalf("status %s, result %+v; want SUCCESS, not reminded", status.Status, res)
	}

	c.DrainJobs()
	if n := len(c.Mail().Sent()); n != 0 {
		t.Fatalf("sent %d messages to a verified user", n)
	}
}

func TestOnboardingDeletedUser(t *testing.T) {
	c, s := newClient(t, time.Second)
	c.StartWorkflows()
	u := createUser(t, s, false)

	startOnboarding(t, s, u.ID)
	waitFor(t, "the verification job", func() bool {
		first, _ := verificationJobs(t, s, u.ID)
		return first > 0
	})
	if _, err := s.DB.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}

	status, res := tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))
	if status.Status != dbos.WorkflowStatusSuccess || res.Reminded {
		t.Fatalf("status %s, result %+v; want SUCCESS, not reminded", status.Status, res)
	}
}

func TestStartOnboardingIsIdempotent(t *testing.T) {
	c, s := newClient(t, 200*time.Millisecond)
	c.StartWorkflows()
	u := createUser(t, s, false)

	startOnboarding(t, s, u.ID)
	startOnboarding(t, s, u.ID)
	var n int
	if err := s.DB.QueryRow(context.Background(),
		`SELECT count(*) FROM dbos.workflow_status WHERE workflow_uuid = $1`, workflows.OnboardingID(u.ID)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d workflow rows, want 1", n)
	}

	status, _ := tests.WaitWorkflow[workflows.OnboardingResult](t, workflows.OnboardingID(u.ID))
	if status.Status != dbos.WorkflowStatusSuccess {
		t.Fatalf("status %s, want SUCCESS", status.Status)
	}
	c.DrainJobs()
	got := subjectsTo(c, u.Email)
	if want := []string{reminderSubject, verifySubject}; !slices.Equal(got, want) {
		t.Fatalf("subjects %q, want %q", got, want)
	}
}

// A sleeping workflow holds its queue slot for the whole sleep, so a worker
// concurrency limit on the queue would leave every onboarding past the limit
// ENQUEUED, without its first mail, until an earlier one finished sleeping.
func TestOnboardingSleepersDoNotBlockNewOnes(t *testing.T) {
	const users = 12 // more than any small per-worker limit
	c, s := newClient(t, time.Hour)
	c.StartWorkflows()
	ids := make([]int64, users)
	for i := range ids {
		ids[i] = createUser(t, s, false).ID
		startOnboarding(t, s, ids[i])
	}

	deadline := time.Now().Add(15 * time.Second)
	for _, id := range ids {
		for {
			if first, _ := verificationJobs(t, s, id); first > 0 {
				break
			}
			if time.Now().After(deadline) {
				var waiting int
				for _, id := range ids {
					if first, _ := verificationJobs(t, s, id); first == 0 {
						waiting++
					}
				}
				t.Fatalf("%d of %d users have no verification job after 15s", waiting, users)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// A workflow interrupted mid-sleep is recovered by the next worker with the
// same executor ID and version, and resumes after its last recorded step.
// It runs workers A and B by hand rather than through c.StartWorkflows, so
// no third worker could pick the workflow up. Cancelling A's context before
// Shutdown must not cancel the workflow either.
func TestOnboardingSurvivesWorkerRestart(t *testing.T) {
	_, s := newClient(t, 2*time.Second)
	u := createUser(t, s, false)
	id := workflows.OnboardingID(u.ID)

	// A runs under a cancellable context, as queue:work's signal context is.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := launchWorker(t, ctx, s)
	startOnboarding(t, s, u.ID)
	waitFor(t, "the verification job", func() bool {
		first, _ := verificationJobs(t, s, u.ID)
		return first > 0
	})
	// The job row commits before DBOS records the step; wait until the step
	// and the sleep's checkpoint are recorded, so the workflow is sleeping.
	waitFor(t, "send_verification and DBOS.sleep to be recorded", func() bool {
		steps, err := dbos.GetWorkflowSteps(s.Workflows, id)
		if err != nil {
			t.Fatalf("GetWorkflowSteps: %v", err)
		}
		names := make([]string, len(steps))
		for i, st := range steps {
			names[i] = st.StepName
		}
		return slices.Contains(names, "send_verification") && slices.Contains(names, "DBOS.sleep")
	})

	cancel()
	if err := dbos.Shutdown(a, 5*time.Second); err != nil {
		t.Fatalf("shutdown A: %v", err)
	}
	h, err := dbos.RetrieveWorkflow[workflows.OnboardingResult](s.Workflows, id)
	if err != nil {
		t.Fatal(err)
	}
	st, err := h.GetStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.Status != dbos.WorkflowStatusPending {
		t.Fatalf("status after shutdown %s, want PENDING", st.Status)
	}

	launchWorker(t, context.Background(), s)
	status, res := tests.WaitWorkflow[workflows.OnboardingResult](t, id)
	if status.Status != dbos.WorkflowStatusSuccess || !res.Reminded {
		t.Fatalf("status %s, result %+v; want SUCCESS, reminded", status.Status, res)
	}
	if first, reminders := verificationJobs(t, s, u.ID); first != 1 || reminders != 1 {
		t.Fatalf("verification jobs: %d first, %d reminders; want 1 and 1", first, reminders)
	}
}

// launchWorker builds and launches a worker on s, shut down when the test ends.
func launchWorker(t *testing.T, ctx context.Context, s *services.Services) dbos.Context {
	t.Helper()
	w, err := workflows.NewWorker(ctx, s)
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	if err := dbos.Launch(w); err != nil {
		_ = dbos.Shutdown(w, 5*time.Second)
		t.Fatalf("Launch: %v", err)
	}
	t.Cleanup(func() {
		if err := dbos.Shutdown(w, 5*time.Second); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return w
}
