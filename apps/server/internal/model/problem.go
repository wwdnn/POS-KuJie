package model

import (
	"fmt"
	"strings"
)

// FieldError is one entry of the optional errors[] list of a problem body.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Problem is the error use cases return; the Fiber error handler renders it
// as application/problem+json (tech-spec 7.1). Body shape matches the old API.
type Problem struct {
	Status int
	Code   string
	Title  string
	Detail string
	Errors []FieldError
}

func (p *Problem) Error() string { return fmt.Sprintf("%s: %s", p.Code, p.Detail) }

func NewProblem(status int, code, title, detail string) *Problem {
	return &Problem{Status: status, Code: code, Title: title, Detail: detail}
}

// Body is the JSON written to the client.
func (p *Problem) Body() map[string]any {
	body := map[string]any{
		"type":   "https://thekujie.local/problems/" + strings.ToLower(p.Code),
		"title":  p.Title,
		"status": p.Status,
		"detail": p.Detail,
		"code":   p.Code,
	}
	if p.Errors != nil {
		body["errors"] = p.Errors
	}
	return body
}
