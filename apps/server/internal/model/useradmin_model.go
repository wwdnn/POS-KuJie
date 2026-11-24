package model

import "time"

// CreateUserRequest: ID comes from the caller so a resent request is recognised.
type CreateUserRequest struct {
	ID        string `json:"user_id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Password  string `json:"password"`
	ActorID   string `json:"-"`
	ActorRole string `json:"-"`
}

type UpdateUserRequest struct {
	ID        string    `json:"-"`
	Name      *string   `json:"name"`
	Role      *string   `json:"role"`
	Active    *bool     `json:"active"`
	ActorID   string    `json:"-"`
	ActorRole string    `json:"-"`
	At        time.Time `json:"-"`
}

type ResetPasswordRequest struct {
	ID        string    `json:"-"`
	Password  string    `json:"password"`
	ActorID   string    `json:"-"`
	ActorRole string    `json:"-"`
	At        time.Time `json:"-"`
}
