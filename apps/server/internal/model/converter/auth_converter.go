package converter

import (
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

func StaffUserToResponse(u *entity.StaffUser) *model.StaffUserResponse {
	return &model.StaffUserResponse{ID: u.ID, Username: u.Username, Name: u.Name, Role: u.Role, Active: u.Active}
}
