// Tests of the Templ UI's dashboard page markup. Another UI deletes this file.
package feature_test

import (
	"fmt"
	"testing"

	"app/tests"
)

func TestDashboardStreamURLCarriesCursor(t *testing.T) {
	c, s := streamClient(t, 0)
	u := createUser(t, verified)
	send(t, s, "announcements", "notice", "one")
	last := send(t, s, "announcements", "notice", "two")
	tests.LoginAs(c, u, false)
	c.Get("/dashboard").
		AssertOK().
		AssertSee(`x-data="notifications"`).
		AssertSee(fmt.Sprintf(`data-stream="/broadcast?channels=user.%d&amp;last_event_id=%d"`, u.ID, last))
}
