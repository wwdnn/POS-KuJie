package model

import (
	"fmt"
	"strings"
)

type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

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
