package store

import "context"

// Store is the persistence boundary for application services.
type Store interface {
	Ping(context.Context) error
	Close() error
}
