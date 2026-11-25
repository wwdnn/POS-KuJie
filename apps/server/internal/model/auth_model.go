package model

import "time"

type StaffUserResponse struct {
	ID       string `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Active   bool   `json:"active"`
}

type Auth = StaffUserResponse

// DeviceID and At are filled by the controller, not the client.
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
