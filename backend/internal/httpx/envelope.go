package httpx

import (
	"context"
	"encoding/json"
	"net/http"
)

// Business error codes from SPEC Section 2.1.
const (
	CodeOK                  = 0
	CodeBadRequest          = 40001
	CodeHighRiskSecret      = 40002
	CodeUnauthorized        = 40101
	CodeInsufficientCredits = 40201
	CodeModerationRejected  = 40301
	CodeNotFound            = 40401
	CodeRateLimited         = 42901
	CodeInternal            = 50000
)

type Envelope struct {
	Code      int    `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Data      any    `json:"data"`
}

var messages = map[int]string{
	CodeOK:                  "ok",
	CodeBadRequest:          "invalid request parameters",
	CodeHighRiskSecret:      "high-risk secret detected",
	CodeUnauthorized:        "unauthorized",
	CodeInsufficientCredits: "insufficient credit balance",
	CodeModerationRejected:  "content rejected by moderation",
	CodeNotFound:            "not found",
	CodeRateLimited:         "too many concurrent requests",
	CodeInternal:            "internal server error",
}

var statuses = map[int]int{
	CodeOK:                  http.StatusOK,
	CodeBadRequest:          http.StatusBadRequest,
	CodeHighRiskSecret:      http.StatusBadRequest,
	CodeUnauthorized:        http.StatusUnauthorized,
	CodeInsufficientCredits: http.StatusPaymentRequired,
	CodeModerationRejected:  http.StatusForbidden,
	CodeNotFound:            http.StatusNotFound,
	CodeRateLimited:         http.StatusTooManyRequests,
	CodeInternal:            http.StatusInternalServerError,
}

func MessageForCode(code int) string {
	if msg, ok := messages[code]; ok {
		return msg
	}
	return "request failed"
}

func StatusForCode(code int) int {
	if status, ok := statuses[code]; ok {
		return status
	}
	return http.StatusBadRequest
}

func WriteJSON(w http.ResponseWriter, status int, requestID string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Envelope{
		Code:      CodeOK,
		Message:   MessageForCode(CodeOK),
		RequestID: requestID,
		Data:      data,
	})
}

// WriteError emits a uniform error envelope with a fixed server-side message.
// Callers must never pass user-supplied or secret text into error messages.
func WriteError(w http.ResponseWriter, status int, code int, requestID string) {
	writeEnvelope(w, status, Envelope{
		Code:      code,
		Message:   MessageForCode(code),
		RequestID: requestID,
		Data:      nil,
	})
}

// WriteErrorWithMessage is reserved for fixed, server-authored validation messages.
// It must never echo request bodies, headers, or secrets.
func WriteErrorWithMessage(w http.ResponseWriter, status int, code int, requestID string, message string) {
	writeEnvelope(w, status, Envelope{
		Code:      code,
		Message:   message,
		RequestID: requestID,
		Data:      nil,
	})
}

// WriteErrorWithData emits an error envelope carrying structured validation data.
// Data must never contain user-supplied raw content or secrets.
func WriteErrorWithData(w http.ResponseWriter, status int, code int, requestID string, message string, data any) {
	if message == "" {
		message = MessageForCode(code)
	}
	writeEnvelope(w, status, Envelope{
		Code:      code,
		Message:   message,
		RequestID: requestID,
		Data:      data,
	})
}

func writeEnvelope(w http.ResponseWriter, status int, env Envelope) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}

type contextKey string

const requestIDKey contextKey = "request_id"

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}
