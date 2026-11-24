package converter

import (
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

func OutboxJobToModel(e entity.OutboxJob) model.OutboxJob {
	return model.OutboxJob{ID: e.ID, Kind: e.Kind, Payload: e.Payload, Attempts: e.Attempts}
}
