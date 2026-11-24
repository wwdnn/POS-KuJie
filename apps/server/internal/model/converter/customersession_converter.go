package converter

import (
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

func CustomerSessionToResponse(s *entity.CustomerSession) *model.CustomerSessionResponse {
	r := &model.CustomerSessionResponse{ID: s.ID}
	if s.TableID != nil {
		r.TableID = *s.TableID
	}
	return r
}
