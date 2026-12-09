package broadcast

import (
	"context"
	"fmt"
	"strings"

	"app/models"
)

// Params holds the values bound by {name} segments of a matched pattern.
type Params map[string]string

// PrivateFunc decides whether u may subscribe to a private channel. It is
// never called with a nil user.
type PrivateFunc func(ctx context.Context, u *models.User, p Params) bool

type channelRule struct {
	segs   []string // a "{name}" segment is a placeholder
	shape  string   // pattern with placeholder names erased, for duplicates
	public bool
	fn     PrivateFunc
}

// Channels is the list of channel patterns and who may subscribe to them.
// Register everything at boot (routes.Channels); Authorize is then safe for
// concurrent use, as nothing mutates the list afterwards.
type Channels struct {
	rules []channelRule
}

// NewChannels returns an empty Channels. It does not touch the database.
func NewChannels() *Channels { return &Channels{} }

// Public registers a pattern anyone, guest or user, may subscribe to. It
// panics on a duplicate or invalid pattern.
func (c *Channels) Public(pattern string) { c.add(pattern, true, nil) }

// Private registers a pattern only a signed-in user for whom fn returns true
// may subscribe to. It panics on a duplicate or invalid pattern.
func (c *Channels) Private(pattern string, fn PrivateFunc) {
	if fn == nil {
		panic(fmt.Sprintf("broadcast: nil func for channel pattern %q", pattern))
	}
	c.add(pattern, false, fn)
}

func (c *Channels) add(pattern string, public bool, fn PrivateFunc) {
	segs := strings.Split(pattern, ".")
	shape := make([]string, len(segs))
	names := map[string]bool{}
	for i, s := range segs {
		if name, ok := placeholder(s); ok {
			if !ValidName(name) || strings.Contains(name, ".") || names[name] {
				panic(fmt.Sprintf("broadcast: invalid channel pattern %q", pattern))
			}
			names[name] = true
			shape[i] = "{}"
			continue
		}
		if !ValidName(s) {
			panic(fmt.Sprintf("broadcast: invalid channel pattern %q", pattern))
		}
		shape[i] = s
	}
	sh := strings.Join(shape, ".")
	for _, r := range c.rules {
		if r.shape == sh {
			panic(fmt.Sprintf("broadcast: duplicate channel pattern %q", pattern))
		}
	}
	c.rules = append(c.rules, channelRule{segs: segs, shape: sh, public: public, fn: fn})
}

// placeholder reports whether seg is "{name}" and returns name.
func placeholder(seg string) (string, bool) {
	if len(seg) >= 2 && seg[0] == '{' && seg[len(seg)-1] == '}' {
		return seg[1 : len(seg)-1], true
	}
	return "", false
}

// Authorize reports whether u (nil for a guest) may subscribe to channel.
// The first registered pattern that matches decides; no match, or an invalid
// channel name, is false.
func (c *Channels) Authorize(ctx context.Context, u *models.User, channel string) bool {
	if !ValidName(channel) {
		return false
	}
	parts := strings.Split(channel, ".")
	for _, r := range c.rules {
		p, ok := r.match(parts)
		if !ok {
			continue
		}
		if r.public {
			return true
		}
		if u == nil {
			return false
		}
		return r.fn(ctx, u, p)
	}
	return false
}

func (r channelRule) match(parts []string) (Params, bool) {
	if len(parts) != len(r.segs) {
		return nil, false
	}
	var p Params
	for i, s := range r.segs {
		if name, ok := placeholder(s); ok {
			if p == nil {
				p = Params{}
			}
			p[name] = parts[i]
		} else if s != parts[i] {
			return nil, false
		}
	}
	if p == nil {
		p = Params{}
	}
	return p, true
}
