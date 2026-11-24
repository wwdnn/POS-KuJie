package entity

import "time"

// MediaObject maps media_objects.
type MediaObject struct {
	ID         string     `gorm:"column:id;primaryKey"`
	Mime       string     `gorm:"column:mime"`
	Bytes      int        `gorm:"column:bytes"`
	Width      int        `gorm:"column:width"`
	Height     int        `gorm:"column:height"`
	Status     string     `gorm:"column:status"`
	OrphanedAt *time.Time `gorm:"column:orphaned_at"`
	CreatedAt  time.Time  `gorm:"column:created_at"`
}

func (MediaObject) TableName() string { return "media_objects" }
