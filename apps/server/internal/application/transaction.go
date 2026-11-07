package application

import "context"

// TransactionRunner executes one application use case atomically.
type TransactionRunner interface {
	WithinTransaction(context.Context, func(context.Context) error) error
}
