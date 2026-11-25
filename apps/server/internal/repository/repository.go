package repository

import "gorm.io/gorm"

// Repository is the generic base embedded by every feature repository.
// Callers pass the transaction (*gorm.DB) opened by the use case.
type Repository[T any] struct {
	DB *gorm.DB
}

func (r *Repository[T]) Create(db *gorm.DB, entity *T) error {
	return db.Create(entity).Error
}
