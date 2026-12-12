// Package inertiaflash keeps Inertia's flash data in the session until the
// next request: validation errors, flash messages and the clear-history flag.
// Provider implements gonertia's FlashProvider. It lives outside internal/web
// because services builds it and internal/web imports services.
package inertiaflash

import (
	"context"
	"encoding/json"
	"maps"

	"github.com/alexedwards/scs/v2"
	"github.com/romsar/gonertia/v3"
)

// Session keys. Values are JSON strings, which scs stores without gob
// registration.
const (
	errorsKey       = "inertia.errors"
	flashKey        = "inertia.flash"
	clearHistoryKey = "inertia.clear_history"
	// webFlashKey is where web.Flash (internal/web/flash.go) stores its
	// message, as []string{kind, msg}. GetFlash pops it too, so a web.Flash
	// shows as page.flash.<kind>. It is repeated here because this package
	// cannot import internal/web.
	webFlashKey = "flash"
)

// Provider stores Inertia flash data in an scs session. Every getter pops
// what it returns, and none of them touches the session when its key is
// absent, so a guest's page view does not create a session.
type Provider struct {
	sm *scs.SessionManager
}

var _ gonertia.FlashProvider = (*Provider)(nil)

// New returns a provider storing into sm's sessions.
func New(sm *scs.SessionManager) *Provider { return &Provider{sm: sm} }

// FlashErrors stores validation errors for the next request.
func (p *Provider) FlashErrors(ctx context.Context, errs gonertia.ValidationErrors) error {
	return p.put(ctx, errorsKey, errs)
}

// GetErrors pops the stored validation errors.
func (p *Provider) GetErrors(ctx context.Context) (gonertia.ValidationErrors, error) {
	var errs gonertia.ValidationErrors
	err := p.pop(ctx, errorsKey, &errs)
	return errs, err
}

// Flash stores flash data for the next request, merged over any already
// stored for it.
func (p *Provider) Flash(ctx context.Context, flash gonertia.Flash) error {
	merged := gonertia.Flash{}
	if s := p.sm.GetString(ctx, flashKey); s != "" {
		if err := json.Unmarshal([]byte(s), &merged); err != nil {
			return err
		}
	}
	maps.Copy(merged, flash)
	return p.put(ctx, flashKey, merged)
}

// GetFlash pops the stored flash data and the pending web.Flash message,
// which wins over a key of the same kind.
func (p *Provider) GetFlash(ctx context.Context) (gonertia.Flash, error) {
	var flash gonertia.Flash
	if err := p.pop(ctx, flashKey, &flash); err != nil {
		return nil, err
	}
	if m, _ := p.sm.Pop(ctx, webFlashKey).([]string); len(m) == 2 {
		if flash == nil {
			flash = gonertia.Flash{}
		}
		flash[m[0]] = m[1]
	}
	return flash, nil
}

// ShouldClearHistory pops the clear-history flag.
func (p *Provider) ShouldClearHistory(ctx context.Context) (bool, error) {
	var v bool
	err := p.pop(ctx, clearHistoryKey, &v)
	return v, err
}

// FlashClearHistory sets the clear-history flag for the next request.
func (p *Provider) FlashClearHistory(ctx context.Context) error {
	return p.put(ctx, clearHistoryKey, true)
}

func (p *Provider) put(ctx context.Context, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	p.sm.Put(ctx, key, string(b))
	return nil
}

// pop removes key and decodes its JSON into dst. A missing key leaves dst and
// the session untouched.
func (p *Provider) pop(ctx context.Context, key string, dst any) error {
	s := p.sm.PopString(ctx, key)
	if s == "" {
		return nil
	}
	return json.Unmarshal([]byte(s), dst)
}
