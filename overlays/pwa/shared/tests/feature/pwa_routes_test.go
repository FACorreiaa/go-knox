package feature_test

import (
	"encoding/json"
	"testing"

	"app/tests"
)

func TestPWARoutes(t *testing.T) {
	c := tests.New(t)

	res := c.Get("/manifest.webmanifest").AssertOK()
	var m map[string]any
	if err := json.Unmarshal([]byte(res.Body), &m); err != nil {
		t.Fatal(err)
	}
	if m["name"] != tests.AppName {
		t.Errorf("manifest name %v, want %q", m["name"], tests.AppName)
	}

	c.Get("/sw.js").AssertOK().AssertSee("goknox-pwa-")
	c.Get("/pwa/offline.html").AssertOK().AssertSee("You're offline")
	c.Get("/pwa/icon-192.png").AssertOK()
}
