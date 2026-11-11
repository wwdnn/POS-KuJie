package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrInvalidAction  = errors.New("invalid action")
	ErrActionIDReused = errors.New("action id reused with different request")
)

type ProcessedAction struct {
	ScopeType      string
	ScopeID        string
	ID             string
	RequestHash    string
	ActorID        string
	Outcome        string
	Response       json.RawMessage
	ChangePosition int64
	CreatedAt      time.Time
}

// Change is one change_log row as clients read it: type is the operation
// name and data its payload, so a client can ignore types it does not know.
type Change struct {
	Position   int64           `json:"position"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Operation  string          `json:"type"`
	Payload    json.RawMessage `json:"data"`
}

type AuditEvent struct {
	ActorID    string
	ActorRole  string
	Action     string
	EntityType string
	EntityID   string
	Metadata   json.RawMessage
}

type ActionCommand struct {
	ScopeType  string
	ScopeID    string
	ActionID   string
	Type       string
	ActorID    string
	ActorRole  string
	Request    json.RawMessage
	EntityType string
	EntityID   string
	// Redact strips secrets (QR tokens) from what is persisted: change_log payload,
	// audit request and processed_actions.response. The live reply keeps them.
	Redact func(json.RawMessage) json.RawMessage
}

type ActionResult struct {
	Outcome        string
	Response       json.RawMessage
	ChangePosition int64
}

type ActionRepository interface {
	LockPublication(context.Context) error
	FindAction(context.Context, string, string, string) (*ProcessedAction, error)
	SaveAction(context.Context, ProcessedAction) error
	SaveChange(context.Context, Change) (int64, error)
	SaveAudit(context.Context, AuditEvent) error
}

type ActionService struct {
	transactions TransactionRunner
	repository   ActionRepository
}

func NewActionService(transactions TransactionRunner, repository ActionRepository) *ActionService {
	return &ActionService{transactions: transactions, repository: repository}
}

func (s *ActionService) Execute(ctx context.Context, command ActionCommand, apply func(context.Context) (json.RawMessage, error)) (result ActionResult, err error) {
	requestHash, canonical, err := canonicalJSONHash(command.Request)
	if err != nil || command.ScopeType == "" || command.ScopeID == "" || command.ActionID == "" || command.Type == "" || command.ActorID == "" || command.EntityType == "" || command.EntityID == "" || apply == nil {
		return result, ErrInvalidAction
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.LockPublication(ctx); err != nil {
			return err
		}
		stored, err := s.repository.FindAction(ctx, command.ScopeType, command.ScopeID, command.ActionID)
		if err != nil {
			return err
		}
		if stored != nil {
			if stored.RequestHash != requestHash {
				return ErrActionIDReused
			}
			result = ActionResult{Outcome: "duplicate", Response: stored.Response, ChangePosition: stored.ChangePosition}
			return nil
		}
		response, err := apply(ctx)
		if err != nil {
			return err
		}
		if !json.Valid(response) {
			return ErrInvalidAction
		}
		persisted, auditRequest := response, json.RawMessage(canonical)
		if command.Redact != nil {
			persisted, auditRequest = command.Redact(response), command.Redact(auditRequest)
		}
		position, err := s.repository.SaveChange(ctx, Change{EntityType: command.EntityType, EntityID: command.EntityID, Operation: command.Type, Payload: persisted})
		if err != nil {
			return err
		}
		metadata, _ := json.Marshal(map[string]any{"request": auditRequest, "change_position": position})
		if err := s.repository.SaveAudit(ctx, AuditEvent{ActorID: command.ActorID, ActorRole: command.ActorRole, Action: command.Type, EntityType: command.EntityType, EntityID: command.EntityID, Metadata: metadata}); err != nil {
			return err
		}
		action := ProcessedAction{ScopeType: command.ScopeType, ScopeID: command.ScopeID, ID: command.ActionID, RequestHash: requestHash, ActorID: command.ActorID, Outcome: "accepted", Response: persisted, ChangePosition: position, CreatedAt: time.Now().UTC()}
		if err := s.repository.SaveAction(ctx, action); err != nil {
			return err
		}
		result = ActionResult{Outcome: action.Outcome, Response: response, ChangePosition: position}
		return nil
	})
	return result, err
}

func canonicalJSONHash(raw json.RawMessage) (string, []byte, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", nil, err
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", nil, err
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:]), canonical, nil
}
