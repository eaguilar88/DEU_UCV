package group_requests

import "errors"

var ErrGroupRequestNotFound = errors.New("group request not found")

var ErrGroupRenewalNotFound = errors.New("group renewal not found")

var (
	// ErrGroupContactEmailMissing is returned when the group has no contact email to use as its login.
	ErrGroupContactEmailMissing = errors.New("group has no contact email")
	// ErrGroupContactEmailInUse is returned when the group's contact email already belongs to a user,
	// so it cannot be used as the group's login.
	ErrGroupContactEmailInUse = errors.New("group contact email already belongs to a user")
)
