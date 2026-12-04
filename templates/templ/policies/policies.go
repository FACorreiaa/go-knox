// Package policies decides who may act on which record. A policy returns nil
// or ErrForbidden, which web.ErrorHandler renders as a 403, so a handler can
// return it as is:
//
//	if err := policies.UpdateUser(ctx, actor, target); err != nil {
//		return err
//	}
package policies

import (
	"context"
	"errors"

	"app/models"
)

// ErrForbidden means the actor may not perform the action.
var ErrForbidden = errors.New("forbidden")

// UpdateUser allows users to update only themselves.
func UpdateUser(_ context.Context, actor, target *models.User) error {
	if actor == nil || target == nil || actor.ID != target.ID {
		return ErrForbidden
	}
	return nil
}
