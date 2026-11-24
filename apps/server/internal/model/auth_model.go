package model

import "time"

// StaffUserResponse is the public shape of a staff account (never the hash).
type StaffUserResponse struct {
	ID       string `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Active   bool   `json:"active"`
}

// Auth is the authenticated staff actor the auth middleware puts in Locals.
type Auth = StaffUserResponse

// LoginRequest: only username/password come from the client; DeviceID and At
// are filled by the controller (X-Device-Id header, clock).
type LoginRequest struct {
	Username string    `json:"username" validate:"required"`
	Password string    `json:"password" validate:"required"`
	DeviceID string    `json:"-"`
	At       time.Time `json:"-"`
}

type LoginResponse struct {
	Token string             `json:"token"`
	User  *StaffUserResponse `json:"user"`
}
